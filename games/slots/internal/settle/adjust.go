package settle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// GM 調整的限制（game-rules §6「GM 調整」、§16）。
const (
	// MaxAdjustAmount 是一筆 GM 調整金額的絕對值上限，和 platform/ledger 的單筆上限相同。超過是內容不合規定。
	MaxAdjustAmount = 1<<53 - 1
	// MaxAdjustedBalance 是 GM 補發之後玩家餘額的上限，超過回 ErrLimit；扣回不看它。和 GM 共用樣例的 limit 相同（10^12）。
	// 比前端能精確表示的 2^53−1 小很多：結算不能拒絕，之後靠贏要很久才到得了（app 的 TestAdjustCapLeavesRoomForWins）。
	MaxAdjustedBalance = 1_000_000_000_000
	// MaxNoteBytes 是 GM 調整附註的上限（位元組），和 platform/ledger、GM 的原因上限相同。
	MaxNoteBytes = 500
	// MaxAdjustKeyBytes 是 GM 的編號長度上限，格式和 GM 的編號相同：[A-Za-z0-9._:-]{1,128}。
	MaxAdjustKeyBytes = 128
	// MaxAdjustKeys 是記住結果的 GM 鍵數上限（每個約 1 KB，合計約 10 MB）。鍵不隨玩家被移出儲存而忘掉。
	MaxAdjustKeys = 10_000
)

// GMAccount 是 GM 調整的系統帳戶（GM 線的 sys/gm-adjust）：補發從它出、扣回進它，可以為負。
// 它的餘額是 GM 調整淨額的相反數；營運統計不認得它，GM 調整和開戶發放一樣不進統計（SPEC §6.3 的調整）。
const GMAccount = "gm-adjust"

// GM 調整的結果。ErrNoAccount、ErrCap、ErrInsufficient、ErrLimit 是這個鍵的確定結果（同內容重送回同一個）；
// 內容不同回 ErrKeyConflict。ErrAdjustInvalid、ErrFull、ErrBusy 不留紀錄，同一個鍵之後照常可用。
var (
	ErrAdjustInvalid = errors.New("GM 調整的內容不合規定")
	ErrKeyConflict   = errors.New("同一個 GM 鍵已經有內容不同的調整")
	ErrCap           = errors.New("超過 GM 調整的上限")
	ErrInsufficient  = errors.New("扣回超過玩家的餘額")
	ErrLimit         = errors.New("補發之後的餘額超過上限")
	ErrFull          = errors.New("GM 鍵的紀錄已滿")
	ErrBusy          = errors.New("GM 調整太頻繁")
)

// Adjustment 是一筆 GM 調整：GM 調整帳戶與一位玩家在一款的錢包之間，交易鍵 gm/<Key>。內容是 Title、Player、Amount、Note。
type Adjustment struct {
	Key    string // GM 的指令或申請編號，不含 gm/ 前綴
	Title  string // 款式 id：老虎機的餘額每（玩家、款式）一份
	Player string
	Amount int64  // 正數補發、負數扣回；不為 0，絕對值不超過 MaxAdjustAmount
	Note   string // 原因，不可改；合法的 UTF-8，最多 MaxNoteBytes 位元組，只有空白不算
}

// valid 回報內容合不合 game-rules §6「GM 調整」。
func (a Adjustment) valid() bool {
	return ValidGMID(a.Key) && ValidGMID(a.Title) && ValidGMID(a.Player) &&
		a.Amount != 0 && a.Amount >= -MaxAdjustAmount && a.Amount <= MaxAdjustAmount &&
		strings.TrimSpace(a.Note) != "" && len(a.Note) <= MaxNoteBytes && utf8.ValidString(a.Note)
}

// ValidGMID 回報 s 是不是 GM 的編號格式 [A-Za-z0-9._:-]{1,MaxAdjustKeyBytes}。
func ValidGMID(s string) bool {
	if s == "" || len(s) > MaxAdjustKeyBytes {
		return false
	}
	for i := range len(s) {
		switch c := s[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '.', c == '_', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}

// AdjustBudget 是 GM 調整的上限（ADR-0006 決策 6）：單筆與一段時間內生效的絕對值合計，以及這段時間記下的新鍵數。
// 由 GM 監聽給，每個行程一份、不分款式。Adjuster 在同一筆寫入裡呼叫：判斷與記帳之間不會插進別的調整。
type AdjustBudget interface {
	// Allow 回報絕對值 abs 的一筆調整放不放行（單筆上限，以及這段時間的合計加上它）。
	Allow(abs int64) bool
	// Spend 記下一筆生效的調整（絕對值 abs）。被拒的、重送的不記。記憶體儲存在同一個原子操作裡呼叫；
	// 換成資料庫之類寫入可能失敗的儲存時，要在寫入確定成功之後才呼叫，否則寫入失敗的調整會佔掉這段時間的額度。
	Spend(abs int64)
	// TakeKey 記一把新的 GM 鍵：這段時間記下的新鍵到了上限就回 false。在留下紀錄之前呼叫，重送已有的鍵不呼叫；
	// 被拒的鍵也留紀錄，所以也算。拿不到就不留紀錄、回 ErrBusy。
	TakeKey() bool
}

// AdjustStats 是因為鍵的紀錄滿了、太頻繁而拒絕的次數（GM 都收到結果不明）。
type AdjustStats struct {
	FullKeys int64
	BusyKeys int64
}

// Adjuster 是一款老虎機（全部款式）的 GM 調整：GM 鍵整款遊戲一份、不分款式，也不跟著玩家被移出儲存而忘掉；
// 每一款的錢包在那一款的 Store 裡，調整經 Store.Update 寫入，和轉輪的結算互斥。
// 一把鎖讓 GM 調整一筆一筆來：鍵的判斷、上限與記帳之間不會插進別的 GM 調整（GM 調整很少，不需要並行）。
type Adjuster struct {
	stores map[string]Store // 款式 id → 儲存
	limit  int
	now    func() time.Time

	mu    sync.Mutex
	keys  map[string]*adjustRecord
	stats AdjustStats
}

// adjustRecord 是一個 GM 鍵第一次的確定結果。
type adjustRecord struct {
	adj     Adjustment
	balance int64 // 生效時調整後的餘額
	err     error // nil 是生效；否則是 ErrNoAccount、ErrCap、ErrInsufficient 或 ErrLimit
}

// GM 調整的淨額不會溢位：生效的補發每筆不超過 MaxAdjustedBalance，鍵數乘上它放不進 int64 時這行編譯不過。
const _ int64 = MaxAdjustKeys * MaxAdjustedBalance

// NewAdjuster 建 GM 調整；stores 是款式 id 到它的儲存，maxKeys 是記住結果的鍵數上限（至少 1；正式是 MaxAdjustKeys）。
func NewAdjuster(stores map[string]Store, maxKeys int, now func() time.Time) *Adjuster {
	return &Adjuster{stores: stores, limit: max(maxKeys, 1), now: now, keys: map[string]*adjustRecord{}}
}

// errDecided 包住寫入函式自己判定的拒絕，和儲存本身的錯誤（結果不明）分開。
type errDecided struct{ err error }

func (e errDecided) Error() string { return e.err.Error() }

// Adjust 記一筆 GM 調整，回傳生效之後玩家在這一款的餘額（重送回同一個值）。caps 是上限，nil 表示不看。
// 判斷順序：ErrAdjustInvalid（含款式不存在）、同鍵重送或 ErrKeyConflict、ErrFull、ErrBusy、ErrNoAccount、ErrCap、ErrInsufficient、ErrLimit。
// 其他錯誤代表結果不明（不留紀錄），以同一個鍵重送。
func (a *Adjuster) Adjust(ctx context.Context, adj Adjustment, caps AdjustBudget) (int64, error) {
	if !adj.valid() || a.stores[adj.Title] == nil { // 款式不存在也是內容不合規定（GM 線的約定，game-rules §18）
		return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, ErrAdjustInvalid)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rec, seen := a.keys[adj.Key]
	if !seen {
		if len(a.keys) >= a.limit {
			a.stats.FullKeys++
			return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, ErrFull)
		}
		if caps != nil && !caps.TakeKey() {
			a.stats.BusyKeys++
			return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, ErrBusy)
		}
		var err error
		if rec, err = a.decide(ctx, adj, caps); err != nil {
			return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, err)
		}
		a.keys[adj.Key] = rec
	}
	switch {
	case rec.adj != adj:
		return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, ErrKeyConflict)
	case rec.err != nil:
		return 0, fmt.Errorf("GM 調整 %q：%w", adj.Key, rec.err)
	default:
		return rec.balance, nil
	}
}

// decide 在那一款的儲存裡判斷並記帳，回傳要記住的結果；儲存本身出錯（結果不明）時回錯誤、不留紀錄。
func (a *Adjuster) decide(ctx context.Context, adj Adjustment, caps AdjustBudget) (*adjustRecord, error) {
	rec := &adjustRecord{adj: adj}
	abs := max(adj.Amount, -adj.Amount) // 合法的金額在 ±MaxAdjustAmount 內，取負數不會溢位
	err := a.stores[adj.Title].Update(ctx, adj.Player, "", func(snap Snapshot) (Change, error) {
		switch acc := snap.Account; {
		case acc == nil: // GM 不替沒來過、或已被移出儲存的玩家開戶：開戶發放只在進場時給
			return Change{}, errDecided{ErrNoAccount}
		case caps != nil && !caps.Allow(abs): // 上限是這個鍵的確定結果，放寬之後重送也不生效
			return Change{}, errDecided{ErrCap}
		case acc.Balance+adj.Amount < 0:
			return Change{}, errDecided{ErrInsufficient}
		case adj.Amount > 0 && acc.Balance+adj.Amount > MaxAdjustedBalance:
			return Change{}, errDecided{ErrLimit}
		default:
			next := *acc
			next.Balance += adj.Amount
			rec.balance = next.Balance
			e := Entry{From: GMAccount, To: playerAccount(adj.Player), Amount: adj.Amount, At: a.now()}
			if adj.Amount < 0 {
				e.From, e.To, e.Amount = playerAccount(adj.Player), GMAccount, -adj.Amount
			}
			if caps != nil {
				caps.Spend(abs)
			}
			return Change{Account: &next, Entries: []Entry{e}}, nil
		}
	})
	var d errDecided
	switch {
	case errors.As(err, &d):
		rec.err = d.err
	case err != nil:
		return nil, fmt.Errorf("寫入: %w", err)
	}
	return rec, nil
}

// Balance 是玩家在 title 這一款的餘額；沒有帳戶是 0，款式不存在回 ErrAdjustInvalid。
func (a *Adjuster) Balance(ctx context.Context, title, player string) (int64, error) {
	store := a.stores[title]
	if store == nil {
		return 0, fmt.Errorf("查餘額 %q：%w", title, ErrAdjustInvalid)
	}
	var bal int64
	err := store.Update(ctx, player, "", func(snap Snapshot) (Change, error) {
		if snap.Account != nil {
			bal = snap.Account.Balance
		}
		return Change{}, nil // 只讀，不寫
	})
	if err != nil {
		return 0, fmt.Errorf("讀餘額: %w", err)
	}
	return bal, nil
}

// Stats 回傳因為鍵的紀錄滿了、太頻繁而拒絕的次數。
func (a *Adjuster) Stats() AdjustStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}
