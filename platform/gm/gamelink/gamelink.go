// Package gamelink 把 GM 的帳本連接埠接到遊戲 GM 監聽上的兩個端點，經 platform/svclink 呼叫（ADR-0006 決策 2、7，ADR-0005 決策 3、4）：
// POST <路徑根>/adjust（寫入）與 GET <路徑根>/balance（讀取）。只有一本帳的遊戲（百家樂）路徑根是 /gm/v1；有款式的遊戲（老虎機）
// 每一款各一本帳、在 GM 是一個遊戲項目，路徑根是 /gm/v1/titles/<款式>。格式由兩邊共用的樣例定，platform/gm/testdata/gamelink_examples.json；
// 遊戲的端點測試與這裡的測試讀同一份，路徑根不影響本文與回應。
//
// 遊戲有兩個位子、各一本記憶體帳本，所以寫入不跨位子：Pin 取得目前回應的位子與開機編號（標記寫成「位子/開機編號」），
// GM 把標記和意圖一起留下；Post 只打標記的那個位子，帶同一個冪等鍵。對不上（換了位子、重開過）回 gm.ErrLedgerTargetChanged，
// 不改送別的位子。只收 GM 調整：GM 調整帳戶對一位玩家，兩筆、合計為零；冪等鍵是交易鍵去掉 gm/ 的指令或申請編號。
// 只有樣例裡的確定結果對到帳本的哨兵錯誤，其他一律是結果不明（ErrUnknown），GM 留著意圖、之後用同一個鍵重送。
package gamelink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// Base 是遊戲 GM 監聽上一本帳的路徑根（svclink 的控制範圍）：調整在 <根>/adjust、查餘額在 <根>/balance。零值就是 Root。
type Base struct{ path string }

// Root 是只有一本帳的遊戲的路徑根 /gm/v1。
var Root = Base{}

const rootPath = "/gm/v1"

// titleID 是款式 id 的格式：小寫英數，以單一連字號分段，最長 64 個字元（放進路徑不用跳脫，也拼不出別的路徑）。
var titleID = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Title 是有款式的遊戲裡一款的路徑根 /gm/v1/titles/<款式>。款式不合格式時回錯。
func Title(id string) (Base, error) {
	if len(id) > 64 || !titleID.MatchString(id) {
		return Base{}, fmt.Errorf("款式 %q 要是小寫英數與單一連字號、最長 64 個字元：%w", id, ErrTitle)
	}
	return Base{path: rootPath + "/titles/" + id}, nil
}

func (b Base) root() string {
	if b.path == "" {
		return rootPath
	}
	return b.path
}

// Adjust 是調整的路徑。
func (b Base) Adjust() string { return b.root() + "/adjust" }

// Balance 是查餘額的路徑（不含查詢字串）。
func (b Base) Balance() string { return b.root() + "/balance" }

const (
	maxReply   = 4 << 10 // 回應本文的上限；樣例的回應都在一百位元組以內
	maxTargets = 64      // 這個行程記得的位子數；每次部署多一個開機編號，超過就全部忘掉（之後重查）
	keyPrefix  = "gm/"
)

// ErrTitle 是款式不合格式，建不出路徑根。
var ErrTitle = errors.New("款式不合格式")

// ErrUnknown 是沒有拿到確定的結果：連不上、逾時、遊戲的帳本滿了、回應看不懂或不在樣例的表上。
var ErrUnknown = errors.New("遊戲沒有給確定的結果")

// Client 是轉接器用到的 svclink 呼叫端方法（*svclink.Client）。呼叫端要設好 GM 的用戶端憑據、遊戲的固定身分與位子別名。
type Client interface {
	Do(ctx context.Context, req svclink.Request) (*svclink.Response, error)
	Target(ctx context.Context) (svclink.Target, error)
	Write(ctx context.Context, t svclink.Target, req svclink.Request) (*svclink.Response, error)
}

// Ledger 是一本遊戲帳經 GM 監聽提供的帳本；實作 gm.Ledger 與 gm.Pinner。可以同時使用。
type Ledger struct {
	client Client
	base   Base

	mu      sync.Mutex
	targets map[string]svclink.Target // 標記 → 取得時連到的那個位址（svclink.Target 帶著位址，只在這個行程裡有效）
}

// New 建一個只有一本帳的遊戲的轉接器（路徑根 Root）。
func New(c Client) *Ledger { return NewAt(c, Root) }

// NewAt 建一個路徑根是 b 的轉接器。同一個遊戲的幾款可以共用一個呼叫端，各自一個轉接器（位子標記各記各的）。
func NewAt(c Client, b Base) *Ledger {
	return &Ledger{client: c, base: b, targets: map[string]svclink.Target{}}
}

// Pin 取得目前回應的位子與開機編號，記住它連到的位址，回「位子/開機編號」。
func (l *Ledger) Pin(ctx context.Context) (string, error) {
	t, err := l.client.Target(ctx)
	if err != nil {
		return "", fmt.Errorf("查遊戲的位子：%w", err)
	}
	pin, ok := pinOf(t)
	if !ok {
		return "", fmt.Errorf("遊戲回的位子 %q、開機編號 %q 不合格式：%w", shown(t.Slot), shown(t.Boot), ErrUnknown)
	}
	l.remember(pin, t)
	return pin, nil
}

// Post 記一筆 GM 調整，只寫到 tx.Pin 的那個位子。
func (l *Ledger) Post(ctx context.Context, tx gm.Tx) error {
	key, body, err := adjustOf(tx)
	if err != nil {
		return err
	}
	t, err := l.target(ctx, tx.Pin)
	if err != nil {
		return err
	}
	res, err := l.client.Write(ctx, t, svclink.Request{
		Method: http.MethodPost, Path: l.base.Adjust(), Body: body,
		Header: http.Header{svclink.HeaderIdempotencyKey: {key}, "Content-Type": {"application/json"}},
	})
	switch {
	case errors.Is(err, svclink.ErrTargetChanged):
		l.forget(tx.Pin)
		return fmt.Errorf("交易 %s：%w：%w", tx.Key, gm.ErrLedgerTargetChanged, err)
	case errors.Is(err, svclink.ErrNotDelivered):
		// 一定沒送出去：記住的位址可能已經不在了（遊戲重開到別的位址），重查一次位子，開機編號變了就交給人。
		if _, terr := l.recheck(ctx, tx.Pin); terr != nil {
			return fmt.Errorf("交易 %s：%w", tx.Key, terr)
		}
		return fmt.Errorf("交易 %s：%w：%w", tx.Key, ErrUnknown, err)
	case err != nil:
		return fmt.Errorf("交易 %s：%w：%w", tx.Key, ErrUnknown, err)
	}
	rep, err := decode(res)
	if err != nil {
		return fmt.Errorf("交易 %s：%w", tx.Key, err)
	}
	for _, o := range outcomes {
		if o.status == res.Status && o.result == rep.Result && (o.err != nil) == (rep.Balance == nil) {
			if o.err != nil {
				return fmt.Errorf("交易 %s：%w", tx.Key, o.err)
			}
			return nil
		}
	}
	return fmt.Errorf("交易 %s：遊戲回 %d %q：%w", tx.Key, res.Status, shown(rep.Result), ErrUnknown)
}

// Balance 查玩家錢包的餘額；遊戲對沒見過的玩家回 0。只查得到玩家帳戶。讀取不綁位子：svclink 依序試每個位址。
func (l *Ledger) Balance(ctx context.Context, a gm.Account) (int64, error) {
	p, ok := a.Player()
	if !ok {
		return 0, fmt.Errorf("帳戶 %q 不是玩家：%w", a, gm.ErrLedgerInvalid)
	}
	res, err := l.client.Do(ctx, svclink.Request{Method: http.MethodGet, Path: l.base.Balance() + "?" + url.Values{"player": {string(p)}}.Encode()})
	if err != nil {
		return 0, fmt.Errorf("查玩家 %q：%w：%w", p, ErrUnknown, err)
	}
	rep, err := decode(res)
	switch {
	case err != nil:
		return 0, fmt.Errorf("查玩家 %q：%w", p, err)
	case res.Status == http.StatusOK && rep.Result == "" && rep.Balance != nil:
		return *rep.Balance, nil
	case res.Status == http.StatusBadRequest && rep.Result == "invalid" && rep.Balance == nil:
		return 0, fmt.Errorf("查玩家 %q：%w", p, gm.ErrLedgerInvalid)
	default:
		return 0, fmt.Errorf("查玩家 %q：遊戲回 %d %q：%w", p, res.Status, shown(rep.Result), ErrUnknown)
	}
}

// maxShown 是遊戲給的字串放進錯誤訊息的上限（字元）。錯誤會進 WARN 日誌；認得的代碼都比它短，原樣放。
const maxShown = 32

// shown 是遊戲給的字串（結果代碼、位子、開機編號）在錯誤訊息裡的樣子：超過 maxShown 個字元截掉、加「…」，
// 不讓遊戲回什麼就把日誌撐多大。控制字元由 %q 轉義。
func shown(s string) string {
	if r := []rune(s); len(r) > maxShown {
		return string(r[:maxShown]) + "…"
	}
	return s
}

// outcomes 是調整的確定結果（樣例）；不在表上的狀態碼與代碼組合都是結果不明。生效的一定帶餘額，其他一定不帶。
var outcomes = [...]struct {
	status int
	result string
	err    error
}{
	{http.StatusOK, "applied", nil},
	{http.StatusConflict, "insufficient", gm.ErrLedgerInsufficient},
	{http.StatusConflict, "key_conflict", gm.ErrLedgerKeyConflict},
	{http.StatusConflict, "no_account", gm.ErrLedgerNoAccount},
	{http.StatusConflict, "limit", gm.ErrLedgerLimit},
	{http.StatusConflict, "cap", gm.ErrLedgerCap},
	{http.StatusBadRequest, "invalid", gm.ErrLedgerInvalid},
}

type adjustBody struct {
	Player gm.PlayerID `json:"player"`
	Amount int64       `json:"amount"`
	Note   string      `json:"note"`
}

type reply struct {
	Result  string `json:"result"`
	Balance *int64 `json:"balance"`
}

// adjustOf 把交易換成冪等鍵與調整的本文；不是 GM 調整的交易回 gm.ErrLedgerInvalid、不送出。
func adjustOf(tx gm.Tx) (string, []byte, error) {
	key, ok := strings.CutPrefix(tx.Key, keyPrefix)
	var player gm.PlayerID
	var toPlayer, fromAdjust int64
	var players, adjusts int
	for _, e := range tx.Entries {
		if p, isPlayer := e.Account.Player(); isPlayer {
			player, toPlayer = p, e.Amount
			players++
		} else if e.Account == gm.AdjustAccount {
			fromAdjust = e.Amount
			adjusts++
		}
	}
	if !ok || !gm.ValidID(key) || len(tx.Entries) != 2 || players != 1 || adjusts != 1 || toPlayer != -fromAdjust {
		return "", nil, fmt.Errorf("交易 %q 不是 GM 調整帳戶對一位玩家的兩筆分錄：%w", tx.Key, gm.ErrLedgerInvalid)
	}
	b, err := json.Marshal(adjustBody{Player: player, Amount: toPlayer, Note: tx.Note})
	if err != nil {
		return "", nil, fmt.Errorf("編碼交易 %q：%w：%w", tx.Key, gm.ErrLedgerInvalid, err)
	}
	return key, b, nil
}

// decode 讀回應：最多 4 KiB、只能有表上的欄位、恰好一段 JSON，否則是結果不明。
func decode(res *svclink.Response) (reply, error) {
	if len(res.Body) > maxReply {
		return reply{}, fmt.Errorf("回應 %d 位元組，超過上限：%w", len(res.Body), ErrUnknown)
	}
	var rep reply
	dec := json.NewDecoder(bytes.NewReader(res.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rep); err != nil || dec.More() {
		return reply{}, fmt.Errorf("回 %d，本文看不懂：%w", res.Status, ErrUnknown)
	}
	return rep, nil
}

// target 是標記的那個位子：這個行程取過的直接用；沒取過（GM 重開過）就重查一次，位子與開機編號都相同才用。
func (l *Ledger) target(ctx context.Context, pin string) (svclink.Target, error) {
	l.mu.Lock()
	t, ok := l.targets[pin]
	l.mu.Unlock()
	if ok {
		return t, nil
	}
	return l.recheck(ctx, pin)
}

// recheck 重查目前回應的位子：和標記相同就記住、回它；不同回 gm.ErrLedgerTargetChanged（請求沒送出去）。
// 沒有標記或標記不是這個轉接器的格式，也當成換了位子：不知道第一次寫到哪裡，交給人。
func (l *Ledger) recheck(ctx context.Context, pin string) (svclink.Target, error) {
	if _, _, ok := strings.Cut(pin, "/"); !ok {
		return svclink.Target{}, fmt.Errorf("位子標記 %q 不是這個轉接器給的：%w", pin, gm.ErrLedgerTargetChanged)
	}
	t, err := l.client.Target(ctx)
	if err != nil {
		return svclink.Target{}, fmt.Errorf("重查遊戲的位子：%w：%w", ErrUnknown, err)
	}
	if now, ok := pinOf(t); !ok || now != pin {
		l.forget(pin)
		return svclink.Target{}, fmt.Errorf("標記是 %q，遊戲現在是 %q/%q：%w", pin, shown(t.Slot), shown(t.Boot), gm.ErrLedgerTargetChanged)
	}
	l.remember(pin, t)
	return t, nil
}

func (l *Ledger) remember(pin string, t svclink.Target) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.targets) >= maxTargets {
		clear(l.targets)
	}
	l.targets[pin] = t
}

func (l *Ledger) forget(pin string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.targets, pin)
}

// pinOf 是位子與開機編號的標記「位子/開機編號」：兩段都是可見的 ASCII、不含「/」，合起來不超過 gm.MaxPinBytes。
func pinOf(t svclink.Target) (string, bool) {
	ok := func(s string) bool {
		if s == "" || strings.Contains(s, "/") {
			return false
		}
		for i := range len(s) {
			if s[i] < 0x21 || s[i] > 0x7e {
				return false
			}
		}
		return true
	}
	pin := t.Slot + "/" + t.Boot
	return pin, ok(t.Slot) && ok(t.Boot) && len(pin) <= gm.MaxPinBytes
}
