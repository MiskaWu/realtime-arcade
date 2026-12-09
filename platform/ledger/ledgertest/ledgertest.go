// Package ledgertest 是帳本連接埠的契約測試：複式記帳、只增不改、同一個交易鍵只有一個結果、玩家帳戶餘額不為負。
// 每個轉接器（記憶體、之後的 PostgreSQL）與使用者自己的介面替身都跑同一套 Run。
package ledgertest

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/ledger"
)

// Run 對 open 開出來的帳本跑整套契約；每一項各開一本空的帳。
func Run(t *testing.T, open func(t *testing.T) ledger.Ledger) {
	t.Helper()
	for _, c := range []struct {
		name string
		run  func(e *env)
	}{
		{"複式記帳：每筆分錄合計為零，全部帳戶合計恆為零", doubleEntry},
		{"不合規定的交易整筆拒絕、不留紀錄", invalid},
		{"同一個交易鍵只生效一次", idempotent},
		{"同一個鍵、內容不同一律拒絕", keyConflict},
		{"玩家帳戶餘額不為負，系統帳戶可以", nonNegative},
		{"被拒的交易沒有任何效果，且是這個鍵的確定結果", rejectionIsFinal},
		{"帳戶餘額與分錄有上限", limits},
		{"只增不改：讀回的交易與明細不會變", appendOnly},
		{"明細分頁", history},
		{"同時送：扣款不會超過餘額", concurrentDebits},
		{"同時送同一個鍵：只生效一次", concurrentSameKey},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(&env{T: t, l: open(t)})
		})
	}
}

var (
	issuance = ledger.System("issuance")
	house    = ledger.System("house")
	t0       = time.Unix(1_800_000_000, 0).UTC()
)

type env struct {
	*testing.T
	l ledger.Ledger
}

func (e *env) post(tx ledger.Tx) error {
	if err := e.l.Post(e.Context(), tx); err != nil {
		return fmt.Errorf("記帳 %q: %w", tx.Key, err)
	}
	return nil
}

func (e *env) ok(what string, err error) {
	e.Helper()
	if err != nil {
		e.Fatalf("%s：%v", what, err)
	}
}

func (e *env) want(what string, got, want error) {
	e.Helper()
	if !errors.Is(got, want) {
		e.Fatalf("%s：得到 %v，應為 %v", what, got, want)
	}
}

func (e *env) balance(a ledger.Account) int64 {
	e.Helper()
	b, err := e.l.Balance(e.Context(), a)
	e.ok("讀餘額", err)
	return b
}

func (e *env) lines(a ledger.Account) []ledger.Line {
	e.Helper()
	var all []ledger.Line
	var after int64
	for {
		page, err := e.l.History(e.Context(), a, after, ledger.MaxPage)
		e.ok("讀明細", err)
		if len(page) == 0 {
			return all
		}
		all = append(all, page...)
		after = page[len(page)-1].Seq
	}
}

// state 是帳本對外看得到的全部狀態，用來斷言「沒有任何效果」。
func (e *env) state(accounts ...ledger.Account) string {
	e.Helper()
	var s strings.Builder
	for _, a := range accounts {
		fmt.Fprintf(&s, "%s=%d %v\n", a, e.balance(a), e.lines(a))
	}
	return s.String()
}

// invariants 斷言：全部帳戶合計為零；玩家帳戶不為負；每個帳戶的明細逐列加起來等於餘額、序號遞增。
func (e *env) invariants(accounts ...ledger.Account) {
	e.Helper()
	var total int64
	for _, a := range accounts {
		b := e.balance(a)
		total += b
		if b < 0 && !a.IsSystem() {
			e.Fatalf("帳戶 %s 的餘額 %d 是負的", a, b)
		}
		var run, seq int64
		for _, l := range e.lines(a) {
			run += l.Amount
			if l.Balance != run || l.Seq <= seq {
				e.Fatalf("帳戶 %s 的明細對不上：%+v（累計 %d、前一個序號 %d）", a, l, run, seq)
			}
			seq = l.Seq
		}
		if run != b {
			e.Fatalf("帳戶 %s 的明細合計 %d ≠ 餘額 %d", a, run, b)
		}
	}
	if total != 0 {
		e.Fatalf("不守恆：%v 合計 %d", accounts, total)
	}
}

func tx(key string, entries ...ledger.Entry) ledger.Tx {
	return ledger.Tx{Key: key, Entries: entries, Note: "契約測試", At: t0}
}

// move 是從 from 記到 to 的兩筆分錄。
func move(key string, from, to ledger.Account, n int64) ledger.Tx {
	return tx(key, ledger.Entry{Account: from, Amount: -n}, ledger.Entry{Account: to, Amount: n})
}

func (e *env) grant(key string, to ledger.Account, n int64) {
	e.Helper()
	e.ok("發積分", e.post(move(key, issuance, to, n)))
}

func doubleEntry(e *env) {
	e.grant("grant/a", "player/a", 1000)
	e.grant("grant/b", "player/b", 500)
	e.ok("三方分錄", e.post(tx("spin/a/1",
		ledger.Entry{Account: "player/a", Amount: -100},
		ledger.Entry{Account: house, Amount: 60},
		ledger.Entry{Account: "escrow/r1", Amount: 40},
	)))
	e.ok("結算", e.post(move("settle/r1", "escrow/r1", "player/b", 40)))
	if got := e.balance("player/a"); got != 900 {
		e.Fatalf("player/a 餘額 %d，應為 900", got)
	}
	if got := e.balance(issuance); got != -1500 {
		e.Fatalf("發行帳戶 %d，應為 -1500", got)
	}
	e.invariants("player/a", "player/b", house, issuance, "escrow/r1")
	if got := e.balance("沒用過"); got != 0 {
		e.Fatalf("沒用過的帳戶餘額 %d", got)
	}
}

func invalid(e *env) {
	ctx := e.Context()
	e.grant("grant/a", "player/a", 1000)
	before := e.state("player/a", issuance, house)
	long := strings.Repeat("k", ledger.MaxKeyBytes+1)
	many := make([]ledger.Entry, ledger.MaxEntries+1)
	for i := range many {
		many[i] = ledger.Entry{Account: ledger.Account(fmt.Sprintf("player/m%d", i)), Amount: 1}
	}
	many[0].Amount = -ledger.MaxEntries
	cases := []struct {
		name string
		tx   ledger.Tx
	}{
		{"沒有交易鍵", move("", "player/a", house, 1)},
		{"交易鍵太長", move(long, "player/a", house, 1)},
		{"交易鍵有控制字元", move("k\x00", "player/a", house, 1)},
		{"交易鍵不是 UTF-8", move("k\xff", "player/a", house, 1)},
		{"只有一筆分錄", tx("k", ledger.Entry{Account: "player/a", Amount: 0})},
		{"沒有分錄", tx("k")},
		{"分錄太多", tx("k", many...)},
		{"合計不為零", tx("k", ledger.Entry{Account: "player/a", Amount: -2}, ledger.Entry{Account: house, Amount: 1})},
		{"金額為零", tx("k", ledger.Entry{Account: "player/a", Amount: 0}, ledger.Entry{Account: house, Amount: 0})},
		{"同一個帳戶出現兩次", tx("k", ledger.Entry{Account: "player/a", Amount: -1}, ledger.Entry{Account: "player/a", Amount: 1})},
		{"沒有帳戶名稱", move("k", "", house, 1)},
		{"單筆超過上限", move("k", issuance, house, ledger.MaxAmount+1)},
		{"附註太長", ledger.Tx{Key: "k", Entries: move("k", "player/a", house, 1).Entries, Note: strings.Repeat("n", ledger.MaxNoteBytes+1)}},
	}
	for _, c := range cases {
		e.want(c.name, e.post(c.tx), ledger.ErrInvalid)
	}
	if after := e.state("player/a", issuance, house); after != before {
		e.Fatalf("不合規定的交易改了帳：\n前 %s\n後 %s", before, after)
	}
	// 不合規定的交易不留紀錄：同一個鍵改對了可以再送。
	e.ok("同一個鍵改對後再送", e.post(move("k", "player/a", house, 1)))
	for _, p := range []struct {
		after int64
		limit int
	}{{0, 0}, {0, ledger.MaxPage + 1}, {-1, 1}} {
		if _, err := e.l.History(ctx, "player/a", p.after, p.limit); !errors.Is(err, ledger.ErrInvalid) {
			e.Fatalf("History(after=%d, limit=%d) = %v，應為 ErrInvalid", p.after, p.limit, err)
		}
	}
}

func idempotent(e *env) {
	e.grant("grant/a", "player/a", 1000)
	t := move("bet/a/1", "player/a", house, 100)
	e.ok("扣款", e.post(t))
	once := e.state("player/a", house, issuance)
	e.ok("重送", e.post(t))
	reordered := t
	reordered.Entries = []ledger.Entry{t.Entries[1], t.Entries[0]}
	reordered.At = t0.Add(time.Hour)
	e.ok("分錄換順序、時間不同，仍算同一筆", e.post(reordered))
	if got := e.state("player/a", house, issuance); got != once {
		e.Fatalf("重送改了帳：\n前 %s\n後 %s", once, got)
	}
	got, err := e.l.Get(e.Context(), "bet/a/1")
	e.ok("讀回交易", err)
	if !got.At.Equal(t0) || got.Note != t.Note || len(got.Entries) != 2 {
		e.Fatalf("讀回 %+v，應保留第一次的內容與時間", got)
	}
	e.invariants("player/a", house, issuance)
}

func keyConflict(e *env) {
	e.grant("grant/a", "player/a", 1000)
	t := move("bet/a/1", "player/a", house, 100)
	e.ok("扣款", e.post(t))
	once := e.state("player/a", house, issuance)
	other := t
	other.Note = "別的原因"
	for name, c := range map[string]ledger.Tx{
		"金額不同":  move("bet/a/1", "player/a", house, 120),
		"帳戶不同":  move("bet/a/1", "player/a", issuance, 100),
		"附註不同":  other,
		"方向相反":  move("bet/a/1", house, "player/a", 100),
		"多一筆分錄": tx("bet/a/1", ledger.Entry{Account: "player/a", Amount: -100}, ledger.Entry{Account: house, Amount: 99}, ledger.Entry{Account: issuance, Amount: 1}),
	} {
		e.want(name, e.post(c), ledger.ErrKeyConflict)
	}
	if got := e.state("player/a", house, issuance); got != once {
		e.Fatalf("同鍵不同內容改了帳：\n前 %s\n後 %s", once, got)
	}
}

func nonNegative(e *env) {
	e.grant("grant/a", "player/a", 100)
	e.want("玩家扣到負", e.post(move("bet/a/1", "player/a", house, 101)), ledger.ErrInsufficient)
	e.ok("剛好扣完", e.post(move("bet/a/2", "player/a", house, 100)))
	e.want("託管這類非系統帳戶也不得為負", e.post(move("settle/x", "escrow/x", "player/a", 1)), ledger.ErrInsufficient)
	e.ok("系統帳戶可以為負", e.post(move("payout/a/1", house, "player/a", 500)))
	if got := e.balance(house); got != -400 {
		e.Fatalf("莊家 %d，應為 -400", got)
	}
	e.invariants("player/a", house, issuance, "escrow/x")
}

func rejectionIsFinal(e *env) {
	e.grant("grant/a", "player/a", 100)
	e.grant("grant/b", "player/b", 100)
	before := e.state("player/a", "player/b", house, issuance)
	// 三方分錄裡只有一個帳戶不夠：整筆不生效，另外兩個帳戶也不動。
	partial := tx("multi/1",
		ledger.Entry{Account: "player/a", Amount: -50},
		ledger.Entry{Account: "player/b", Amount: -150},
		ledger.Entry{Account: house, Amount: 200},
	)
	e.want("其中一個帳戶不夠", e.post(partial), ledger.ErrInsufficient)
	if after := e.state("player/a", "player/b", house, issuance); after != before {
		e.Fatalf("被拒的交易改了帳：\n前 %s\n後 %s", before, after)
	}
	if _, err := e.l.Get(e.Context(), "multi/1"); !errors.Is(err, ledger.ErrNotFound) {
		e.Fatalf("被拒的交易讀得到：%v", err)
	}
	// 補足餘額後用同一個鍵、同樣的內容重送：仍是第一次的結果，不會晚一步生效。
	e.grant("grant/b2", "player/b", 100)
	e.want("補足後重送", e.post(partial), ledger.ErrInsufficient)
	other := partial
	other.Note = "改了內容"
	e.want("被拒的鍵換內容", e.post(other), ledger.ErrKeyConflict)
	e.invariants("player/a", "player/b", house, issuance)
}

// limits 逐一碰上下界。每一案的對方帳戶都在界內，被拒只能是因為被測的那一邊：
// 對方若已在界上，只檢查另一個界的轉接器也會回 ErrLimit，那一案就什麼都沒測到（#89 數學審查必須修 1）。
func limits(e *env) {
	upper, other := ledger.System("upper"), ledger.System("other")
	e.ok("發到上限", e.post(move("grant/a", issuance, "player/a", ledger.MaxAmount)))
	// 玩家的上界：從莊家（餘額 0，出帳後 -1）轉 1，只有 player/a 會越界。
	e.want("玩家餘額超過上限", e.post(move("win/a", house, "player/a", 1)), ledger.ErrLimit)
	// 系統帳戶的下界：issuance 已在 -MaxAmount，再發 1；player/b 收到 1 在界內。
	e.want("系統帳戶低於下限", e.post(move("grant/b", issuance, "player/b", 1)), ledger.ErrLimit)
	e.want("同樣內容重送是同一個結果", e.post(move("grant/b", issuance, "player/b", 1)), ledger.ErrLimit)
	// 系統帳戶的上界：把 upper 推到 MaxAmount（other 同時到 -MaxAmount，在界上不越界），再從界內的莊家轉 1。
	e.ok("系統帳戶推到上限", e.post(move("sys/up", other, upper, ledger.MaxAmount)))
	e.want("系統帳戶超過上限", e.post(move("sys/up2", house, upper, 1)), ledger.ErrLimit)
	for a, want := range map[ledger.Account]int64{"player/a": ledger.MaxAmount, "player/b": 0, house: 0, upper: ledger.MaxAmount} {
		if got := e.balance(a); got != want {
			e.Fatalf("被拒的交易讓 %s 變成 %d，要 %d", a, got, want)
		}
	}
	e.invariants("player/a", "player/b", house, issuance, upper, other)
}

func appendOnly(e *env) {
	ctx := e.Context()
	e.grant("grant/a", "player/a", 1000)
	e.ok("扣款", e.post(move("bet/a/1", "player/a", house, 100)))
	first, err := e.l.Get(ctx, "bet/a/1")
	e.ok("讀回交易", err)
	page, err := e.l.History(ctx, "player/a", 0, ledger.MaxPage)
	e.ok("讀明細", err)
	// 呼叫端改讀回來的切片，不得影響帳本。
	first.Entries[0].Amount = 999_999
	page[0].Amount = 999_999
	for i := range 20 {
		e.ok("之後的交易", e.post(move(fmt.Sprintf("bet/a/%d", i+2), "player/a", house, 1)))
	}
	again, err := e.l.Get(ctx, "bet/a/1")
	e.ok("再讀一次", err)
	want := move("bet/a/1", "player/a", house, 100)
	slices.SortFunc(want.Entries, func(a, b ledger.Entry) int { return strings.Compare(string(a.Account), string(b.Account)) })
	if !ledger.SameContent(again, want) || !again.At.Equal(t0) {
		e.Fatalf("交易被改了：%+v", again)
	}
	now := e.lines("player/a")
	if len(now) != 22 || now[0].Amount != 1000 || now[1].Amount != -100 || now[1].Balance != 900 {
		e.Fatalf("先前的明細被改了：%+v", now[:2])
	}
	e.invariants("player/a", house, issuance)
}

func history(e *env) {
	ctx := e.Context()
	for i := range 7 {
		e.grant(fmt.Sprintf("grant/%d", i), "player/a", int64(i+1))
		e.grant(fmt.Sprintf("other/%d", i), "player/b", 1) // 交錯別的帳戶，序號跳號
	}
	all := e.lines("player/a")
	if len(all) != 7 {
		e.Fatalf("明細 %d 列，應為 7", len(all))
	}
	page, err := e.l.History(ctx, "player/a", 0, 3)
	e.ok("第一頁", err)
	if len(page) != 3 || page[0] != all[0] || page[2] != all[2] {
		e.Fatalf("第一頁 %+v", page)
	}
	page, err = e.l.History(ctx, "player/a", page[2].Seq, 3)
	e.ok("第二頁", err)
	if len(page) != 3 || page[0] != all[3] {
		e.Fatalf("第二頁 %+v", page)
	}
	page, err = e.l.History(ctx, "player/a", all[6].Seq, 3)
	e.ok("最後之後", err)
	if len(page) != 0 {
		e.Fatalf("最後一列之後還有 %+v", page)
	}
	for i, l := range all {
		if l.Key != fmt.Sprintf("grant/%d", i) || l.Amount != int64(i+1) || l.Note != "契約測試" || !l.At.Equal(t0) {
			e.Fatalf("第 %d 列 %+v", i, l)
		}
	}
	if got, err := e.l.History(ctx, "沒用過", 0, 10); err != nil || len(got) != 0 {
		e.Fatalf("沒用過的帳戶明細 %v、%v", got, err)
	}
	e.invariants("player/a", "player/b", issuance)
}

func concurrentDebits(e *env) {
	const n, stake, start = 64, 10, 205
	e.grant("grant/a", "player/a", start)
	var wg sync.WaitGroup
	var okCount atomic.Int64
	for i := range n {
		wg.Go(func() {
			err := e.post(move(fmt.Sprintf("bet/a/%d", i), "player/a", house, stake))
			switch {
			case err == nil:
				okCount.Add(1)
			case !errors.Is(err, ledger.ErrInsufficient):
				e.Errorf("同時扣款：%v", err)
			}
		})
	}
	wg.Wait()
	if got := okCount.Load(); got != start/stake {
		e.Fatalf("成功 %d 筆，應為 %d", got, start/stake)
	}
	if got := e.balance("player/a"); got != start%stake {
		e.Fatalf("餘額 %d，應為 %d", got, start%stake)
	}
	e.invariants("player/a", house, issuance)
}

func concurrentSameKey(e *env) {
	e.grant("grant/a", "player/a", 1000)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if err := e.post(move("adjust/1", "player/a", ledger.System("gm-adjust"), 7)); err != nil {
				e.Errorf("同鍵同內容同時送：%v", err)
			}
		})
	}
	wg.Wait()
	if got := e.balance("player/a"); got != 993 {
		e.Fatalf("餘額 %d，應為 993（只扣一次）", got)
	}
	if got := len(e.lines("player/a")); got != 2 {
		e.Fatalf("明細 %d 列，應為 2", got)
	}
	e.invariants("player/a", ledger.System("gm-adjust"), issuance)
}
