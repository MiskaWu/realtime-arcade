// Package ledger 是百家樂對帳本的需求（連接埠）與第一版的記憶體實作。規格：games/baccarat/docs/spec/game-rules.md §6。
//
// 待遷移：platform/ledger 還不存在。換成真帳本時只換 Ledger 的實作，契約測試 ledgertest.Run 兩邊跑同一套。
package ledger

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// NewPlayerGrant 是新玩家第一次進來時發的積分。
const NewPlayerGrant = 10_000

// GM 調整的上限（game-rules §6「GM 調整」）。
const (
	// MaxAdjustAmount 是一筆 GM 調整金額的絕對值上限，和 platform/ledger 的單筆上限相同。超過是內容不合規定。
	MaxAdjustAmount = 1<<53 - 1
	// MaxAdjustedBalance 是 GM 調整之後 W[p] 的上限，超過回 ErrLimit。比 2^53 小很多：結算不能拒絕，
	// 之後再怎麼贏（一局最多淨贏 16,000、一局至少約 19 秒）也要幾十萬年才到得了前端能精確表示的 2^53−1。
	MaxAdjustedBalance = 1_000_000_000_000
	// MaxNoteBytes 是 GM 調整附註的上限（位元組），和 platform/ledger、GM 的原因上限相同。
	MaxNoteBytes = 500
	// MaxAdjustKeyBytes 是 GM 的編號長度上限，格式和 GM 的編號相同：[A-Za-z0-9._:-]{1,128}。
	MaxAdjustKeyBytes = 128
)

// 帳本的拒絕。除了 ErrInvalid、ErrUnknownBet、ErrFull 與 ErrBusy，都是這個交易鍵的確定結果：同樣的內容重送，回同一個結果。
var (
	ErrInsufficient = errors.New("餘額不足")
	ErrEscrowClosed = errors.New("這局的託管已關閉")
	ErrKeyConflict  = errors.New("同一個交易鍵已經有內容不同的交易")
	ErrNoAccount    = errors.New("沒有這位玩家的帳戶")   // GM 調整：不替沒來過或已被移出帳本的玩家開戶
	ErrLimit        = errors.New("調整後的餘額超過上限")  // GM 調整：見 MaxAdjustedBalance
	ErrCap          = errors.New("超過 GM 調整的上限") // GM 調整：見 AdjustBudget
	ErrUnknownBet   = errors.New("沒有這筆已生效的注")   // 沒有記錄：注之後生效了，可以用同一個鍵再送
	ErrInvalid      = errors.New("交易的內容不合規定")   // 沒有記錄：呼叫端寫錯
	ErrFull         = errors.New("帳本已滿")        // 沒有記錄：記憶體帳本到了上界，稍後可以用同一個鍵再送
	ErrBusy         = errors.New("GM 調整太頻繁")    // 沒有記錄：這段時間記下的新 GM 鍵到了上限（AdjustBudget.TakeKey），稍後可以用同一個鍵再送
)

// PlayerID 是玩家。三種識別字都不得是空字串或含「/」（交易鍵用「/」分段）。
type PlayerID string

// RoundID 是局號。
type RoundID string

// BetID 是注單編號：由用戶端產生，以玩家為命名空間。
type BetID string

// Ref 指一注；交易鍵 bet/<p>/<bet_id> 與 close/<p>/<bet_id> 由它組成。
type Ref struct {
	Player PlayerID
	Bet    BetID
}

// Bet 是一筆扣款：W[p] → E[r]。區是不可改的附註。
type Bet struct {
	Ref   Ref
	Round RoundID
	Area  rules.Area
	Stake int64
}

// Close 是一注的了結：結算（sim.Settle）或作廢退款（sim.Refund）。兩者共用同一個交易鍵，所以只會有一個生效。
type Close struct {
	Ref        Ref
	Round      RoundID
	Settlement sim.Settlement
}

// Total 是某一種交易的合計：筆數、本金、贏得的積分（不含本金，只有派彩不是 0）。
type Total struct {
	Count, Stake, Win int64
}

// Totals 是依種類的合計，以 sim.Kind 為索引。
type Totals [sim.NumKinds + 1]Total

// Entry 是一筆生效的交易，給營運統計當帳本分錄（platform/opsmetrics/SPEC.md §6.3 的分錄種類表）。
// Amount：押注是本金；輸是 0（押注從託管轉給莊家，不是玩家帳戶的入帳）；和局退注、派彩是入帳總額（含本金）；純退款是本金。
type Entry struct {
	Ref    Ref
	Round  RoundID
	Area   rules.Area
	Kind   sim.Kind
	Amount int64
}

// Journal 收下每一筆生效的交易；帳本在交易生效的同一個操作內呼叫，不能回呼帳本。
// 新玩家的起始積分是調整，不經過這裡（SPEC §6.3：不進任何帳本值）。
type Journal interface {
	Posted(e Entry)
}

// Ledger 是牌桌要的帳本。每一個寫入都是原子的、同一個交易鍵只生效一次；可以同時從多個 goroutine 呼叫。
// 回 nil 或上面的拒絕是確定結果；其他錯誤（例如逾時）代表結果不明，以同一個鍵重送。
type Ledger interface {
	// Grant 發新玩家的積分（交易鍵 grant/<p>）：第一次發 NewPlayerGrant，之後不再發。可能的拒絕：ErrInvalid、ErrFull。
	Grant(ctx context.Context, p PlayerID) error
	// Seat 是玩家坐上牌桌：沒有帳戶就照 Grant 發積分，並標記為在座，直到 Unseat。可能的拒絕：同 Grant。
	// 會移除帳戶的實作（第一版的記憶體替身）不移除在座的玩家，也不移除餘額比 NewPlayerGrant 多的；不移除帳戶的實作，Seat 就是 Grant、Unseat 不做事。
	Seat(ctx context.Context, p PlayerID) error
	// Unseat 是玩家離開牌桌，取消在座的標記；餘額不變。可能的拒絕：ErrInvalid。
	Unseat(ctx context.Context, p PlayerID) error
	// Balance 是玩家的餘額；沒見過的玩家是 0。
	Balance(ctx context.Context, p PlayerID) (int64, error)

	// PlaceBet 扣款。可能的拒絕：ErrInsufficient、ErrEscrowClosed、ErrKeyConflict、ErrInvalid、ErrFull。
	// 前提：牌桌只送正在收注的那一局（table 的 TestLedgerOnlySeesOpenRound 釘住）。第一版的記憶體帳本只認得最近
	// MaxForgotten 個已忘的局號，更舊的局號送進來會被當成新的一局；交易鍵的去重也只在保留的局數內成立。
	PlaceBet(ctx context.Context, b Bet) error
	// CloseBet 了結一注。可能的拒絕：ErrUnknownBet、ErrKeyConflict、ErrInvalid（本金或局號和那一注不符也算）。
	CloseBet(ctx context.Context, c Close) error

	// CloseEscrow 關閉一局的託管，可以重複呼叫：回來之後這局的新扣款一律 ErrEscrowClosed；已生效的注照樣可以了結。
	CloseEscrow(ctx context.Context, r RoundID) error
	// OpenBets 列出這局託管中（還沒了結）的注，照生效的順序。
	OpenBets(ctx context.Context, r RoundID) ([]Bet, error)
	// RoundBets 列出這局全部已生效的注，含已了結的，不含被拒的。
	RoundBets(ctx context.Context, r RoundID) ([]Bet, error)
}

// Adjustment 是一筆 GM 調整：GM 調整帳戶 A 與玩家錢包 W[p] 之間，交易鍵 gm/<Key>。內容是 Player、Amount、Note。
type Adjustment struct {
	Key    string // GM 的指令或申請編號，不含 gm/ 前綴
	Player PlayerID
	Amount int64  // 正數補發、負數扣回；不為 0，絕對值不超過 MaxAdjustAmount
	Note   string // 原因，不可改；合法的 UTF-8，最多 MaxNoteBytes 位元組
}

// valid 回報內容合不合 game-rules §6「GM 調整」：鍵與玩家是 GM 的編號格式、金額不為 0 且在單筆上限內、附註必填（只有空白不算）且是合法的 UTF-8。
func (a Adjustment) valid() bool {
	return ValidGMID(a.Key) && ValidGMID(string(a.Player)) &&
		a.Amount != 0 && a.Amount >= -MaxAdjustAmount && a.Amount <= MaxAdjustAmount &&
		strings.TrimSpace(a.Note) != "" && len(a.Note) <= MaxNoteBytes && utf8.ValidString(a.Note)
}

// ValidGMID 回報 s 是不是 GM 的編號格式 [A-Za-z0-9._:-]{1,MaxAdjustKeyBytes}：GM 調整的鍵與玩家都用它
// （和 GM 那一側的編號同一個格式；百家樂的玩家編號是 UUID，合這個格式）。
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

// AdjustBudget 是 GM 調整的上限（ADR-0006 決策 6）：單筆與一段時間內生效的絕對值合計，由 GM 監聽給，每個行程一份。
// 帳本在同一筆交易裡呼叫：判斷與記帳之間不會插進別的調整。
type AdjustBudget interface {
	// Allow 回報絕對值 abs 的一筆調整放不放行（單筆上限，以及這段時間的合計加上它）。
	Allow(abs int64) bool
	// Spend 記下一筆生效的調整（絕對值 abs）。被拒的、重送的不記。
	Spend(abs int64)
	// TakeKey 記一把新的 GM 鍵：這段時間記下的新鍵到了上限就回 false。帳本在留下紀錄之前呼叫，重送已有的鍵不呼叫；
	// 被拒的鍵（沒有帳戶、超過上限…）也留紀錄，所以也算。拿不到就不留紀錄、回 ErrBusy。
	TakeKey() bool
}

// Adjuster 是 GM 調整的寫入（game-rules §6「GM 調整」），牌桌不需要。
type Adjuster interface {
	// Adjust 記一筆 GM 調整，回傳這筆生效之後的 W[p]（重送回同一個值）。caps 是上限，nil 表示不看。
	// 判斷順序：ErrInvalid、同鍵重送或 ErrKeyConflict、ErrNoAccount、ErrCap、ErrInsufficient、ErrLimit。
	// 確定的拒絕（同內容重送回同一個）：ErrNoAccount、ErrCap、ErrInsufficient、ErrLimit；內容不同回 ErrKeyConflict。
	// 不留紀錄：ErrInvalid、ErrFull、ErrBusy（新鍵在 ErrFull 之後、其他判斷之前拿名額）。其他錯誤代表結果不明，以同一個鍵重送。
	Adjust(ctx context.Context, a Adjustment, caps AdjustBudget) (int64, error)
}

// Auditor 是對帳用的讀取，牌桌不需要。
type Auditor interface {
	// Adjusted 是 GM 調整的淨額：生效的補發為正、扣回為負。Σ W[p] + Σ E[r] + H + Retired 恆等於 Granted + Adjusted。
	Adjusted(ctx context.Context) (int64, error)
	// RoundTotals 是這局依種類的合計。
	RoundTotals(ctx context.Context, r RoundID) (Totals, error)
	// Escrow 是 E[r]。
	Escrow(ctx context.Context, r RoundID) (int64, error)
	// House 是 H：莊家的損益，可以為負。
	House(ctx context.Context) (int64, error)
	// Granted 是發過的積分總和；Σ W[p] + Σ E[r] + H + Retired 恆等於它。
	Granted(ctx context.Context) (int64, error)
	// Retired 是被移出帳本的玩家帶走的餘額（記憶體帳本到了玩家數上界時移除不在座、沒有託管中注、餘額不比 NewPlayerGrant 多的玩家）；
	// 不移除玩家的帳本恆為 0。
	Retired(ctx context.Context) (int64, error)
	// Forgotten 是已經忘掉的局依種類的合計（記憶體帳本只留最近的局；忘掉的局每一注都已了結、託管為 0）。
	// 不忘局的帳本恆為零。莊家損益與玩家合計照依種類的合計重算時，要連它一起算。
	Forgotten(ctx context.Context) (Totals, error)
}
