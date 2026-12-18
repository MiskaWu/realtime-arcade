package gm_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// snapshot 是一次重送前後要一樣的東西：玩家與 GM 調整帳戶的餘額、稽核紀錄。
type snapshot struct {
	player, adjust int64
	records        []gm.Record
}

func (e *env) snapshot(t *testing.T) snapshot {
	t.Helper()
	return snapshot{e.balance(t, wallet("p1")), e.balance(t, gm.AdjustAccount), e.records(t)}
}

// 驗收 G4：每一種指令、每一種結果，用同一個編號再送都回第一次的結果，帳與紀錄都不再變。
func TestEveryCommandIsIdempotent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T, e *env)
		who   gm.Actor
		cmd   gm.Command
	}{
		{"直接生效的調整", nil, support, adjust("c", "p1", 10)},
		{"成為申請的調整", nil, operator, adjust("c", "p1", 2*threshold)},
		{"餘額不足被拒的調整", nil, support, adjust("c", "p1", -10)},
		{"權限不足被拒的調整", nil, viewer, adjust("c", "p1", 10)},
		{"核准", func(t *testing.T, e *env) { t.Helper(); e.mustDo(t, operator, adjust("r", "p1", 2*threshold)) }, approver, gm.Approve{ID: "c", Request: "r"}},
		{"自己核准被拒", func(t *testing.T, e *env) { t.Helper(); e.mustDo(t, operator, adjust("r", "p1", 2*threshold)) }, promoted, gm.Approve{ID: "c", Request: "r"}},
		{"套用失敗的核准", func(t *testing.T, e *env) { t.Helper(); e.mustDo(t, operator, adjust("r", "p1", -2*threshold)) }, approver, gm.Approve{ID: "c", Request: "r"}},
		{"駁回", func(t *testing.T, e *env) { t.Helper(); e.mustDo(t, operator, adjust("r", "p1", 2*threshold)) }, approver, gm.Reject{ID: "c", Request: "r", Note: "不行"}},
		{"沒有這筆申請", nil, approver, gm.Approve{ID: "c", Request: "r"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			if c.setup != nil {
				c.setup(t, e)
			}
			first, firstErr := e.do(t, c.who, c.cmd)
			before := e.snapshot(t)
			e.clock.advance(ttl * 2) // 重送時已經是另一個時間，結果也不能變
			for range 3 {
				again, err := e.do(t, c.who, c.cmd)
				if !sameErr(err, firstErr) {
					t.Fatalf("重送的錯誤 %v，第一次是 %v", err, firstErr)
				}
				if !again.Replay {
					t.Errorf("重送的結果沒有標成重送：%+v", again)
				}
				again.Replay = false
				if again != first {
					t.Errorf("重送的結果 %+v，第一次是 %+v", again, first)
				}
			}
			if after := e.snapshot(t); !reflect.DeepEqual(after, before) {
				t.Errorf("重送之後變了：前 %+v，後 %+v", before, after)
			}
		})
	}
}

func sameErr(a, b error) bool {
	if a == nil || b == nil {
		return (a == nil) == (b == nil)
	}
	return a.Error() == b.Error()
}

// 同一個編號、內容或送的人不同：回 ErrKeyConflict，什麼都不做。
func TestSameIDDifferentCommandConflicts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, support, adjust("c", "p1", 10))
	before := e.snapshot(t)
	others := []struct {
		who gm.Actor
		cmd gm.Command
	}{
		{support, adjust("c", "p1", 11)},
		{support, adjust("c", "p2", 10)},
		{support, gm.Adjust{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "別的原因"}},
		{support, gm.Adjust{ID: "c", Game: "slots", Player: "p1", Amount: 10, Reason: "活動補償"}},
		{operator, adjust("c", "p1", 10)},
		{approver, gm.Approve{ID: "c", Request: "c"}},
	}
	for _, o := range others {
		e.wantErr(t, o.who, o.cmd, gm.ErrKeyConflict)
	}
	if after := e.snapshot(t); !reflect.DeepEqual(after, before) {
		t.Errorf("衝突的指令改了東西：前 %+v，後 %+v", before, after)
	}
}

// 同一道指令同時送很多次：只生效一次、只有一筆紀錄，每一次拿到的結果都一樣。
func TestConcurrentDuplicatesApplyOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var wg sync.WaitGroup
	results := make([]gm.Result, 16)
	for i := range results {
		wg.Go(func() {
			r, err := e.svc.Do(t.Context(), support, adjust("c", "p1", 10))
			if err != nil {
				t.Errorf("第 %d 次：%v", i, err)
			}
			r.Replay = false
			results[i] = r
		})
	}
	wg.Wait()
	for _, r := range results[1:] {
		if r != results[0] {
			t.Errorf("同時送的結果不一樣：%+v、%+v", r, results[0])
		}
	}
	if got := e.balance(t, wallet("p1")); got != 10 {
		t.Errorf("玩家 %d，要 10", got)
	}
	if rs := e.records(t); len(rs) != 2 || rs[0].Outcome != gm.OutcomeApplying || rs[1].Outcome != gm.OutcomeDone {
		t.Errorf("稽核紀錄 %+v，要意圖與結果各一筆", rs)
	}
}

// flakyAudit 先讓 skip 次 Append 成功，再讓 fails 次失敗，模擬寫稽核紀錄時中斷。
type flakyAudit struct {
	gm.Audit
	mu    sync.Mutex
	skip  int
	fails int
}

func (f *flakyAudit) set(skip, fails int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skip, f.fails = skip, fails
}

var errDisk = errors.New("磁碟滿了")

func (f *flakyAudit) Append(ctx context.Context, r gm.Record) (gm.Record, error) {
	f.mu.Lock()
	fail := f.skip == 0 && f.fails > 0
	if f.skip > 0 {
		f.skip--
	} else if f.fails > 0 {
		f.fails--
	}
	f.mu.Unlock()
	if fail {
		return gm.Record{}, errDisk
	}
	return f.Audit.Append(ctx, r)
}

// 寫紀錄時中斷：回錯誤；用同一個編號重送，帳只記一次。中斷在寫意圖時什麼都沒發生，重送是新的決定；
// 中斷在記帳之後，帳已經記了，重送補寫結果。核准的套用也一樣。完成之後再送是重送（Replay）。
func TestRetryAfterCrashAppliesOnce(t *testing.T) {
	t.Parallel()
	for _, cp := range crashPoints {
		t.Run(cp.name, func(t *testing.T) {
			t.Parallel()
			flaky := &flakyAudit{}
			e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
			e.mustDo(t, operator, adjust("big", "p1", 2*threshold))
			steps := []struct {
				who   gm.Actor
				cmd   gm.Command
				after int64 // 中斷在記帳之後時，中斷當下玩家的積分
			}{{support, adjust("c", "p1", 10), 10}, {approver, gm.Approve{ID: "a", Request: "big"}, 10 + 2*threshold}}
			for _, s := range steps {
				before := e.balance(t, wallet("p1"))
				flaky.set(cp.skip, 1)
				if _, err := e.do(t, s.who, s.cmd); !errors.Is(err, errDisk) {
					t.Fatalf("%+v 寫紀錄失敗時回 %v", s.cmd, err)
				}
				want := before
				if cp.skip > 0 {
					want = s.after
				}
				if got := e.balance(t, wallet("p1")); got != want {
					t.Fatalf("%+v 中斷之後玩家 %d，要 %d", s.cmd, got, want)
				}
				for i := range 2 {
					if r := e.mustDo(t, s.who, s.cmd); r.Outcome != gm.OutcomeDone || r.Replay != (i == 1) {
						t.Errorf("%+v 第 %d 次重送 %+v", s.cmd, i+1, r)
					}
				}
			}
			if got := e.balance(t, wallet("p1")); got != 10+2*threshold {
				t.Errorf("玩家 %d，要 %d", got, 10+2*threshold)
			}
			consistent(t, e)
		})
	}
}

// brokenLedger 的 Post 一律回不明的錯（例如逾時）。
type brokenLedger struct{ gm.Ledger }

func (brokenLedger) Post(context.Context, gm.Tx) error { return errDisk }

// 帳本回不明的錯：意圖留著、不寫結果。帳可能已經記了，所以編號已經用掉：換了內容是衝突，同一個內容重送照意圖記帳。
func TestUnknownLedgerErrorLeavesTheIntent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	books := e.deps()
	books[game] = brokenLedger{e.ledger}
	svc, err := gm.New(policy(), gm.Deps{Ledgers: books, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Do(t.Context(), support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
		t.Fatalf("帳本出錯時回 %v", err)
	}
	if rs := e.records(t); len(dangling(rs)) != 1 || len(rs) != 1 {
		t.Fatalf("要只留一筆沒有結果的意圖，紀錄是 %+v", rs)
	}
	e.wantErr(t, support, adjust("c", "p1", 20), gm.ErrKeyConflict)
	if r := e.mustDo(t, support, adjust("c", "p1", 10)); r.Outcome != gm.OutcomeDone || r.Replay {
		t.Errorf("帳本好了之後重送 %+v", r)
	}
	if got := e.balance(t, wallet("p1")); got != 10 {
		t.Errorf("玩家 %d，要 10", got)
	}
	consistent(t, e)
}
