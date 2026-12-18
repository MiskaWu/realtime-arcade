package gm_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// pinnedLedger 是分位子的遊戲帳本的替身（ADR-0005 決策 3、ADR-0006 決策 7）：Pin 回 next（現在讀得到的那個位子），
// Post 只在交易帶的標記等於 live（實際收寫入的那個位子與開機編號）時才記帳，否則回換了位子。
type pinnedLedger struct {
	*memstore.Ledger

	mu       sync.Mutex
	next     string // Pin 回的標記
	live     string // 收寫入的位子；交易的標記和它不同回 ErrLedgerTargetChanged
	pinErr   error
	postErr  error // 不是 nil 時 Post 不記帳、回它（一直回，直到改掉）
	lost     bool  // 照樣記帳，但回 errDisk：帳記上了、回應在路上丟了
	pinCalls int
	posts    []gm.Tx
}

func (l *pinnedLedger) Pin(context.Context) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pinCalls++
	return l.next, l.pinErr
}

func (l *pinnedLedger) Post(ctx context.Context, tx gm.Tx) error {
	l.mu.Lock()
	l.posts = append(l.posts, tx)
	live, postErr, lost := l.live, l.postErr, l.lost
	l.mu.Unlock()
	switch {
	case tx.Pin != live:
		return gm.ErrLedgerTargetChanged
	case postErr != nil:
		return postErr
	}
	if err := l.Ledger.Post(ctx, tx); err != nil {
		return err
	}
	if lost {
		return errDisk
	}
	return nil
}

func (l *pinnedLedger) set(f func(*pinnedLedger)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f(l)
}

func (l *pinnedLedger) snapshot() (calls int, posts []gm.Tx) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pinCalls, append([]gm.Tx(nil), l.posts...)
}

// newPinnedEnv 把百家樂（game）的帳換成分位子的替身，位子標記一開始是 a/boot-1。
func newPinnedEnv(t *testing.T) (*env, *pinnedLedger) {
	t.Helper()
	e := newEnv(t)
	pl := &pinnedLedger{Ledger: e.ledger, next: "a/boot-1", live: "a/boot-1"}
	ledgers := e.deps()
	ledgers[game] = pl
	svc, err := gm.New(policy(), gm.Deps{Ledgers: ledgers, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatalf("建服務：%v", err)
	}
	e.svc = svc
	return e, pl
}

// intentOf 是指令 id 的意圖紀錄（OutcomeApplying 的那一筆）。
func intentOf(t *testing.T, e *env, id gm.CommandID) gm.Record {
	t.Helper()
	for _, r := range e.records(t) {
		if r.Command == id && r.Outcome == gm.OutcomeApplying {
			return r
		}
	}
	t.Fatalf("指令 %s 沒有意圖紀錄", id)
	return gm.Record{}
}

func verifyChain(t *testing.T, e *env) {
	t.Helper()
	if err := gm.VerifyChain(e.records(t)); err != nil {
		t.Fatalf("稽核紀錄的鏈驗不過：%v", err)
	}
}

// 驗收 GL1：直接生效的調整，意圖帶寫入前取得的標記，交給帳本的交易帶同一個。
func TestIntentCarriesPin(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	if r := e.mustDo(t, operator, adjust("c1", "p1", 300)); r.Outcome != gm.OutcomeDone {
		t.Fatalf("調整的結果 %+v，要直接生效", r)
	}
	if got := intentOf(t, e, "c1").Pin; got != "a/boot-1" {
		t.Errorf("意圖的標記 %q，要 a/boot-1", got)
	}
	calls, posts := pl.snapshot()
	if calls != 1 || len(posts) != 1 || posts[0].Pin != "a/boot-1" {
		t.Errorf("取標記 %d 次、交易 %+v，要取一次、交易帶 a/boot-1", calls, posts)
	}
	for _, r := range e.records(t) {
		if r.Outcome != gm.OutcomeApplying && r.Pin != "" {
			t.Errorf("只有意圖帶標記，結果紀錄 %+v 也帶了", r)
		}
	}
	if got := e.balance(t, wallet("p1")); got != 1_300 {
		t.Errorf("餘額 %d，要 1300", got)
	}
	verifyChain(t, e)
}

// 驗收 GL1：核准的申請一樣：提出申請不取標記（沒有副作用），核准的意圖才帶。
func TestApprovalIntentCarriesPin(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 10_000)
	if r := e.mustDo(t, operator, adjust("c1", "p1", threshold+1)); r.Outcome != gm.OutcomePending {
		t.Fatalf("超過門檻的調整 %+v，要成為申請", r)
	}
	if calls, _ := pl.snapshot(); calls != 0 {
		t.Errorf("提出申請取了 %d 次標記，不該取", calls)
	}
	pl.set(func(l *pinnedLedger) { l.next, l.live = "b/boot-7", "b/boot-7" })
	if r := e.mustDo(t, approver, gm.Approve{ID: "a1", Request: "c1"}); r.Outcome != gm.OutcomeDone {
		t.Fatalf("核准 %+v，要生效", r)
	}
	if got := intentOf(t, e, "a1").Pin; got != "b/boot-7" {
		t.Errorf("核准的意圖標記 %q，要 b/boot-7", got)
	}
	if _, posts := pl.snapshot(); len(posts) != 1 || posts[0].Pin != "b/boot-7" || posts[0].Key != "gm/c1" {
		t.Errorf("交易 %+v，要一筆 gm/c1、帶 b/boot-7", posts)
	}
	verifyChain(t, e)
}

// 驗收 GL1：不分位子的帳本（記憶體替身、單一資料庫）沒有標記。
func TestUnpinnedLedgerHasNoPin(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 1_000)
	e.mustDo(t, operator, adjust("c1", "p1", 300))
	if got := intentOf(t, e, "c1").Pin; got != "" {
		t.Errorf("不分位子的帳本，意圖帶了標記 %q", got)
	}
}

// 驗收 GL2：重送懸著的意圖帶意圖裡的標記，不重新取得；遊戲現在讀到別的位子也一樣。
func TestRetryKeepsFirstPin(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	timeout := errors.New("讀回應逾時")
	pl.set(func(l *pinnedLedger) { l.postErr = timeout })
	if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, timeout) {
		t.Fatalf("帳本逾時，錯誤 %v，要帶出逾時", err)
	}
	pl.set(func(l *pinnedLedger) { l.postErr, l.next = nil, "b/boot-9" })
	if r := e.mustDo(t, operator, adjust("c1", "p1", 300)); r.Outcome != gm.OutcomeDone {
		t.Fatalf("重送 %+v，要完成", r)
	}
	calls, posts := pl.snapshot()
	if calls != 1 {
		t.Errorf("取了 %d 次標記，重送不該再取", calls)
	}
	for _, tx := range posts {
		if tx.Pin != "a/boot-1" {
			t.Errorf("交易帶 %q，重送要帶第一次的 a/boot-1", tx.Pin)
		}
	}
	if got := e.balance(t, wallet("p1")); got != 1_300 {
		t.Errorf("餘額 %d，要 1300（只記一次）", got)
	}
	verifyChain(t, e)
}

// 驗收 GL3：取不到標記時什麼都不寫、編號沒用掉，之後同一個編號照常送。
func TestPinFailureWritesNothing(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	pl.set(func(l *pinnedLedger) { l.pinErr = errors.New("握手失敗") })
	if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, gm.ErrGameUnreachable) {
		t.Fatalf("取不到標記，錯誤 %v，要 ErrGameUnreachable", err)
	}
	if n := len(e.records(t)); n != 0 {
		t.Fatalf("取不到標記寫了 %d 筆紀錄，不該寫", n)
	}
	if _, posts := pl.snapshot(); len(posts) != 0 {
		t.Fatalf("取不到標記還送了交易 %+v", posts)
	}
	pl.set(func(l *pinnedLedger) { l.pinErr = nil })
	if r := e.mustDo(t, operator, adjust("c1", "p1", 300)); r.Outcome != gm.OutcomeDone || r.Replay {
		t.Fatalf("連得上之後 %+v，要第一次完成", r)
	}
}

// 驗收 GL4：遊戲換了位子或重開過：不寫結果、帳本不動、意圖留著；重送回同一個錯，一直帶第一次的標記。
func TestTargetChangedHoldsIntent(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	pl.set(func(l *pinnedLedger) { l.live = "a/boot-2" }) // 取完標記之後，那個位子重開了
	for range 2 {
		if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, gm.ErrTargetChanged) {
			t.Fatalf("換了位子，錯誤 %v，要 ErrTargetChanged", err)
		}
	}
	rs := e.records(t)
	if len(rs) != 1 || rs[0].Outcome != gm.OutcomeApplying || rs[0].Pin != "a/boot-1" {
		t.Fatalf("紀錄 %+v，要只剩一筆帶 a/boot-1 的意圖", rs)
	}
	if got := e.balance(t, wallet("p1")); got != 1_000 {
		t.Errorf("餘額 %d，帳本不該動", got)
	}
	pl.set(func(l *pinnedLedger) { l.next = "a/boot-2" }) // 現在讀得到的是新的開機編號，也不改送
	if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, gm.ErrTargetChanged) {
		t.Fatalf("重送，錯誤 %v，要照樣 ErrTargetChanged", err)
	}
	calls, posts := pl.snapshot()
	if calls != 1 {
		t.Errorf("取了 %d 次標記，只該取一次", calls)
	}
	for _, tx := range posts {
		if tx.Pin != "a/boot-1" {
			t.Errorf("交易帶 %q，不該改送", tx.Pin)
		}
	}
}

// 驗收 GL5：遊戲的確定拒絕寫成被拒的結果，重送回同一個錯。
func TestGameRefusalsAreFinal(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ledgerErr error
		want      error
		code      gm.Code
	}{
		"遊戲不認得玩家":   {gm.ErrLedgerNoAccount, gm.ErrNoPlayer, "no_player"},
		"超過遊戲的調整上限": {gm.ErrLedgerCap, gm.ErrGameCap, "game_cap"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, pl := newPinnedEnv(t)
			e.grant(t, "p1", 1_000)
			pl.set(func(l *pinnedLedger) { l.postErr = c.ledgerErr })
			r := e.wantErr(t, operator, adjust("c1", "p1", 300), c.want)
			if r.Outcome != gm.OutcomeRefused || r.Code != c.code {
				t.Errorf("結果 %+v，要被拒、代碼 %s", r, c.code)
			}
			pl.set(func(l *pinnedLedger) { l.postErr = nil })
			again := e.wantErr(t, operator, adjust("c1", "p1", 300), c.want)
			if !again.Replay || again.Code != c.code {
				t.Errorf("重送 %+v，要回第一次的結果", again)
			}
			if got := e.balance(t, wallet("p1")); got != 1_000 {
				t.Errorf("餘額 %d，帳本不該動", got)
			}
			verifyChain(t, e)
		})
	}
}
