package gm_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 要記帳的指令先寫意圖紀錄、再記帳、再寫結果，所以寫紀錄失敗有兩個位置：第 1 次（意圖，帳還沒動）與第 2 次（結果，帳已經記了）。
var crashPoints = []struct {
	name string
	skip int // 先成功幾次
}{{"寫意圖時中斷", 0}, {"記完帳、寫結果時中斷", 1}}

func crashEnv(t *testing.T, skip int) *env {
	t.Helper()
	flaky := &flakyAudit{}
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
	flaky.set(skip, 1)
	return e
}

// sameAs 是共用同一份帳本、稽核紀錄與時鐘、換了規定的服務（例如重啟成另一份設定）。
func (e *env) sameAs(t *testing.T, p gm.Policy) *gm.Service {
	t.Helper()
	svc, err := gm.New(p, gm.Deps{Ledgers: e.deps(), Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// consistent 斷言帳本與稽核紀錄對得上、沒有留下沒有結果的意圖、直接生效的決定沒有超過門檻、雜湊串得起來。
func consistent(t *testing.T, e *env) {
	t.Helper()
	recs := e.records(t)
	if got, want := e.balance(t, gm.AdjustAccount), -effective(t, e, recs); got != want {
		t.Errorf("GM 調整帳戶 %d，稽核紀錄說 %d", got, want)
	}
	if d := dangling(recs); len(d) > 0 {
		t.Errorf("重送之後還有沒有結果的意圖：%+v", d)
	}
	for _, r := range recs {
		if used := directQuota(recs, r); used > threshold {
			t.Errorf("%s 直接生效的合計 %d，超過門檻 %d", r.Actor, used, threshold)
		}
	}
	if err := gm.VerifyChain(recs); err != nil {
		t.Error(err)
	}
}

// 中斷之後、重送之前，同一個帳號又做了一筆調整：重送照第一次的決定做，不用當下的額度重判（審查 R1）。
// 寫意圖時中斷：什麼都沒發生，重送是新的決定。記完帳時中斷：意圖已經算進額度，後來那一筆成為申請；重送補寫「生效」。
func TestRetryFollowsTheFirstDecision(t *testing.T) {
	t.Parallel()
	want := map[int]struct {
		player   int64
		retry, d gm.Outcome
	}{0: {threshold, gm.OutcomePending, gm.OutcomeDone}, 1: {10, gm.OutcomeDone, gm.OutcomePending}}
	for _, cp := range crashPoints {
		t.Run(cp.name, func(t *testing.T) {
			t.Parallel()
			e := crashEnv(t, cp.skip)
			if _, err := e.do(t, support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
				t.Fatalf("寫紀錄失敗時回 %v", err)
			}
			d := e.mustDo(t, support, adjust("d", "p1", threshold))
			retry := e.mustDo(t, support, adjust("c", "p1", 10))
			w := want[cp.skip]
			if d.Outcome != w.d || retry.Outcome != w.retry {
				t.Errorf("後來那一筆 %s、重送 %s，要 %s、%s", d.Outcome, retry.Outcome, w.d, w.retry)
			}
			for _, id := range []gm.RequestID{"c", "d"} {
				if r, err := e.svc.Requests(t.Context(), approver); err == nil {
					for _, req := range r {
						if req.ID == id && req.State == gm.StatePending {
							e.mustDo(t, approver, gm.Reject{ID: gm.CommandID("rj-" + string(id)), Request: id, Note: "不行"})
						}
					}
				}
			}
			if got := e.balance(t, wallet("p1")); got != w.player {
				t.Errorf("玩家 %d，要 %d", got, w.player)
			}
			consistent(t, e)
		})
	}
}

// 重送時帳號換了角色（例如降成檢視）：已經寫了意圖的照意圖完成，不重查權限；沒寫意圖的是新的決定，照現在的權限被拒（審查 R2）。
// 寫入開關不在此列：寫入關閉時懸著的意圖也不完成（TestWritesDisabledHoldsDanglingIntent）。
func TestRetryIgnoresCurrentRole(t *testing.T) {
	t.Parallel()
	downgraded := gm.Actor{ID: support.ID, Roles: []gm.Role{gm.RoleViewer}}
	for _, cp := range crashPoints {
		t.Run(cp.name, func(t *testing.T) {
			t.Parallel()
			e := crashEnv(t, cp.skip)
			if _, err := e.do(t, support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
				t.Fatalf("寫紀錄失敗時回 %v", err)
			}
			r, err := e.svc.Do(t.Context(), downgraded, adjust("c", "p1", 10))
			switch cp.skip {
			case 0: // 沒有意圖：照現在的權限，被拒
				if !errors.Is(err, gm.ErrForbidden) || r.Outcome != gm.OutcomeRefused {
					t.Errorf("沒寫過意圖，重送 %+v、%v，要被拒（forbidden）", r, err)
				}
			default: // 有意圖：照意圖完成
				if err != nil || r.Outcome != gm.OutcomeDone {
					t.Errorf("寫過意圖，重送 %+v、%v，要生效", r, err)
				}
			}
			consistent(t, e)
		})
	}
}

// flakyLedger 讓帳本回不明的錯（例如逾時）；applied 為 true 時，回錯之前帳其實已經記上。
type flakyLedger struct {
	gm.Ledger
	mu            sync.Mutex
	fail, applied bool
}

func (l *flakyLedger) set(fail, applied bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail, l.applied = fail, applied
}

func (l *flakyLedger) Post(ctx context.Context, tx gm.Tx) error {
	l.mu.Lock()
	fail, applied := l.fail, l.applied
	l.mu.Unlock()
	if !fail {
		return l.Ledger.Post(ctx, tx)
	}
	if applied {
		_ = l.Ledger.Post(ctx, tx)
	}
	return errDisk
}

// 寫入關閉時，懸著的意圖不完成（驗收 G5「寫入關閉時帳不動」）：回 ErrWritesDisabled、不寫結果、帳本不動、意圖留著，
// 帳號換了角色也一樣；寫入打開後用同一個編號重送才完成。懸著的意圖有幾種來歷，都要成立：
// 記完帳寫結果時中斷（帳已經記了）、帳本回不明的錯而且沒記上（審查 N4：之前寫入關閉時會把它記上）、帳本回不明的錯但其實記上了；核准也一樣。
func TestWritesDisabledHoldsDanglingIntent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		auditSkip     int  // 0 以上：先成功 auditSkip 次、下一次寫紀錄失敗；-1：寫紀錄不失敗
		ledgerFail    bool // 帳本回不明的錯
		ledgerApplied bool // 回錯之前帳其實記上了
		approve       bool // 懸著的是核准（否則是直接生效的調整）
	}{
		{"調整：記完帳、寫結果時中斷", 1, false, false, false},
		{"調整：帳本回不明的錯、沒記上（審查 N4）", -1, true, false, false},
		{"調整：帳本回不明的錯、其實記上了", -1, true, true, false},
		{"核准：記完帳、寫結果時中斷", 1, false, false, true},
		{"核准：帳本回不明的錯、沒記上", -1, true, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			flaky := &flakyAudit{}
			e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
			ledger := &flakyLedger{Ledger: e.ledger}
			books := e.deps()
			books[game] = ledger
			on, err := gm.New(policy(), gm.Deps{Ledgers: books, Audit: flaky, DemoAudit: e.demo, Clock: e.clock})
			if err != nil {
				t.Fatal(err)
			}
			p := policy()
			p.Writes = false
			off, err := gm.New(p, gm.Deps{Ledgers: books, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
			if err != nil {
				t.Fatal(err)
			}
			who, cmd, want := support, gm.Command(adjust("c", "p1", 10)), int64(10)
			if c.approve {
				e.mustDo(t, operator, adjust("big", "p1", 2*threshold))
				who, cmd, want = approver, gm.Approve{ID: "a", Request: "big"}, 2*threshold
			}
			if c.auditSkip >= 0 {
				flaky.set(c.auditSkip, 1)
			}
			ledger.set(c.ledgerFail, c.ledgerApplied)
			if _, err := on.Do(t.Context(), who, cmd); !errors.Is(err, errDisk) {
				t.Fatalf("中斷時回 %v", err)
			}
			flaky.set(0, 0)
			ledger.set(false, false)
			before, n := e.balance(t, wallet("p1")), len(e.records(t))
			for _, a := range []gm.Actor{who, {ID: who.ID, Roles: []gm.Role{gm.RoleViewer}}} {
				if r, err := off.Do(t.Context(), a, cmd); !errors.Is(err, gm.ErrWritesDisabled) || !errors.Is(err, gm.ErrIntentHeld) || r.Outcome != "" {
					t.Errorf("寫入關閉時 %v 重送 %+v、%v，要回 ErrWritesDisabled 並標成懸著的意圖（審查 G-2）、沒有結果", a.Roles, r, err)
				}
			}
			if got := e.balance(t, wallet("p1")); got != before {
				t.Errorf("寫入關閉時重送，玩家 %d → %d，帳要不動", before, got)
			}
			if rs := e.records(t); len(rs) != n || len(dangling(rs)) != 1 {
				t.Errorf("寫入關閉時重送，紀錄 %d → %d 筆、沒有結果的意圖 %d 筆；要不寫紀錄、意圖留著", n, len(rs), len(dangling(rs)))
			}
			if r := e.mustDo(t, who, cmd); r.Outcome != gm.OutcomeDone || r.Replay {
				t.Errorf("寫入打開後重送 %+v，要完成", r)
			}
			if got := e.balance(t, wallet("p1")); got != want {
				t.Errorf("完成之後玩家 %d，要 %d", got, want)
			}
			consistent(t, e)
		})
	}
}

// postLog 記下每一筆交給帳本的交易。
type postLog struct {
	gm.Ledger
	mu  sync.Mutex
	txs []gm.Tx
}

func (l *postLog) Post(ctx context.Context, tx gm.Tx) error {
	l.mu.Lock()
	l.txs = append(l.txs, tx)
	l.mu.Unlock()
	return l.Ledger.Post(ctx, tx)
}

// 重送時交給帳本的交易和第一次一模一樣，時間也是意圖的時間，不是重送當下：帳本比對同一個交易鍵的內容時才不會當成衝突。
func TestRetryPostsTheSameTransaction(t *testing.T) {
	t.Parallel()
	flaky := &flakyAudit{}
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
	log := &postLog{Ledger: e.ledger}
	books := e.deps()
	books[game] = log
	svc, err := gm.New(policy(), gm.Deps{Ledgers: books, Audit: flaky, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	flaky.set(1, 1)
	if _, err := svc.Do(t.Context(), support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
		t.Fatalf("寫紀錄失敗時回 %v", err)
	}
	e.clock.advance(time.Minute)
	if r, err := svc.Do(t.Context(), support, adjust("c", "p1", 10)); err != nil || r.Outcome != gm.OutcomeDone {
		t.Fatalf("重送 %+v、%v", r, err)
	}
	intent := e.records(t)[0]
	if len(log.txs) != 2 || !reflect.DeepEqual(log.txs[0], log.txs[1]) || !log.txs[0].At.Equal(intent.At) {
		t.Errorf("交給帳本的交易 %+v，要兩次一模一樣、時間是意圖的 %s", log.txs, intent.At)
	}
}

// 核准記帳途中中斷：申請停在「套用中」，別人不能再核准或駁回，過了期限也不會變成過期；原本的核准人用同一個編號重送才完成，帳只記一次。
func TestApprovingRequestWaitsForTheSameCommand(t *testing.T) {
	t.Parallel()
	flaky := &flakyAudit{}
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
	e.mustDo(t, operator, adjust("big", "p1", 2*threshold))
	flaky.set(1, 1)
	if _, err := e.do(t, approver, gm.Approve{ID: "a", Request: "big"}); !errors.Is(err, errDisk) {
		t.Fatalf("寫紀錄失敗時回 %v", err)
	}
	if s := e.request(t, "big").State; s != gm.StateApproving {
		t.Fatalf("記帳途中中斷的申請 %s，要 %s", s, gm.StateApproving)
	}
	e.wantErr(t, approver2, gm.Approve{ID: "a2", Request: "big"}, gm.ErrNotPending)
	e.wantErr(t, approver2, gm.Reject{ID: "r2", Request: "big", Note: "不要了"}, gm.ErrNotPending)
	e.clock.advance(2 * ttl)
	if s := e.request(t, "big").State; s != gm.StateApproving {
		t.Fatalf("過了期限的套用中申請 %s，要還是 %s", s, gm.StateApproving)
	}
	if r := e.mustDo(t, approver, gm.Approve{ID: "a", Request: "big"}); r.Outcome != gm.OutcomeDone || r.Replay {
		t.Fatalf("原本的核准人重送 %+v，要生效", r)
	}
	if s := e.request(t, "big").State; s != gm.StateApproved {
		t.Fatalf("重送之後申請 %s，要 %s", s, gm.StateApproved)
	}
	if r := e.mustDo(t, approver, gm.Approve{ID: "a", Request: "big"}); !r.Replay {
		t.Fatalf("完成之後再送 %+v，要是重送", r)
	}
	if got := e.balance(t, wallet("p1")); got != 2*threshold {
		t.Errorf("玩家 %d，要 %d", got, 2*threshold)
	}
	consistent(t, e)
}

// 申請的遊戲後來從設定拿掉：核准被拒（遊戲不在設定裡）、寫紀錄、帳不動、不會當掉；申請照舊等人決定（審查 R4）。
func TestApproveAfterGameRemoved(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, gm.Adjust{ID: "big", Game: "slots", Player: "p1", Amount: 2 * threshold, Reason: "補償"})
	p := policy()
	p.Games = []gm.GameID{game}
	books := e.deps()
	delete(books, "slots")
	svc, err := gm.New(p, gm.Deps{Ledgers: books, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	var r gm.Result
	func() {
		defer func() {
			if v := recover(); v != nil {
				t.Fatalf("核准時當掉：%v", v)
			}
		}()
		r, err = svc.Do(t.Context(), approver, gm.Approve{ID: "ok", Request: "big"})
	}()
	if !errors.Is(err, gm.ErrGameUnavailable) || r.Outcome != gm.OutcomeRefused || r.Code != "game_unavailable" {
		t.Fatalf("核准不在設定裡的遊戲的申請：%+v、%v，要被拒、代碼 game_unavailable", r, err)
	}
	if got := e.ledgers["slots"].Applied("gm/big"); got {
		t.Error("遊戲不在設定裡，帳卻記了")
	}
	if s := e.request(t, "big").State; s != gm.StatePending {
		t.Errorf("申請 %s，要還在等", s)
	}
}

// 有效期限在提出時定下、寫進紀錄：之後把設定的期限調長，已經過期的申請不會又能核准（審查 R6）。
func TestLongerTTLDoesNotReviveExpired(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	created := e.clock.Now()
	e.mustDo(t, operator, adjust("r1", "p1", 2*threshold))
	e.clock.advance(ttl + time.Minute)
	p := policy()
	p.RequestTTL = 24 * ttl
	svc := e.sameAs(t, p)
	if _, err := svc.Do(t.Context(), approver, gm.Approve{ID: "late", Request: "r1"}); !errors.Is(err, gm.ErrExpired) {
		t.Fatalf("期限調長之後核准已過期的申請：%v，要 ErrExpired", err)
	}
	rs, err := svc.Requests(t.Context(), approver)
	if err != nil || len(rs) != 1 {
		t.Fatalf("列申請：%+v、%v", rs, err)
	}
	if rs[0].State != gm.StateExpired || !rs[0].ExpiresAt.Equal(created.Add(ttl)) {
		t.Errorf("申請 %s、期限 %s，要過期、期限是提出時加原本的 %s", rs[0].State, rs[0].ExpiresAt, ttl)
	}
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("玩家 %d，要 0", got)
	}
}

// 重送時設定改得更嚴（單筆上限調低）：已經寫了意圖的照意圖完成，不用現在的設定重驗內容；內容和第一次相同就是重送。
func TestRetryIgnoresStricterPolicy(t *testing.T) {
	t.Parallel()
	e := crashEnv(t, 1)
	if _, err := e.do(t, support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
		t.Fatalf("寫紀錄失敗時回 %v", err)
	}
	p := policy()
	p.AdjustThreshold, p.AdjustLimit = 5, 6
	if r, err := e.sameAs(t, p).Do(t.Context(), support, adjust("c", "p1", 10)); err != nil || r.Outcome != gm.OutcomeDone {
		t.Errorf("單筆上限調低之後重送 %+v、%v，要照意圖生效", r, err)
	}
	consistent(t, e)
}
