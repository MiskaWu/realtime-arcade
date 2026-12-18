package gm_test

import (
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// stuck 留下一道懸著的意圖：帳已經記上，寫結果時中斷。之後的寫入都正常。
func stuck(t *testing.T, a gm.Actor, c gm.Command, before ...func(e *env)) *env {
	t.Helper()
	flaky := &flakyAudit{}
	e := newEnvWith(t, policy(), func(au gm.Audit) gm.Audit { flaky.Audit = au; return flaky })
	for _, f := range before {
		f(e)
	}
	flaky.set(1, 1)
	if _, err := e.do(t, a, c); !errors.Is(err, errDisk) {
		t.Fatalf("寫結果失敗時回 %v", err)
	}
	if d := dangling(e.records(t)); len(d) != 1 {
		t.Fatalf("懸著的意圖 %d 筆，要 1 筆", len(d))
	}
	return e
}

// 決策 10：停用的帳號留下的調整由核准人接手。帳只記一次，結果紀錄記接手的人；提出的人照舊是原本的帳號。
func TestTakeOverCompletesAdjust(t *testing.T) {
	t.Parallel()
	e := stuck(t, operator, adjust("c", "p1", 300))
	e.clock.advance(time.Minute)
	res, err := e.svc.TakeOver(t.Context(), approver, "c")
	if err != nil || res.Outcome != gm.OutcomeDone || res.Replay {
		t.Fatalf("接手 %+v、%v，要生效", res, err)
	}
	consistent(t, e)
	if got := e.balance(t, wallet("p1")); got != 300 {
		t.Errorf("玩家 %d，要 300：帳只記一次", got)
	}
	rs := e.records(t)
	last := rs[len(rs)-1]
	if last.Actor != approver.ID || last.Command != "c" || last.Action != gm.ActionAdjust || last.Input != rs[0].Input || last.EffectKey != rs[0].EffectKey {
		t.Errorf("結果紀錄 %+v，要記接手的人，編號、動作、內容照原本的", last)
	}
	v, err := e.svc.Player(t.Context(), support, game, "p1")
	if err != nil || len(v.Adjustments) != 1 {
		t.Fatalf("玩家頁 %+v、%v", v, err)
	}
	if adj := v.Adjustments[0]; adj.By != operator.ID || adj.TakenBy != approver.ID || adj.ApprovedBy != "" {
		t.Errorf("調整明細 %+v，要寫 %s 提出、%s 接手", adj, operator.ID, approver.ID)
	}
	// 原帳號之後恢復、重送：回同一個結果，不再記帳
	if r := e.mustDo(t, operator, adjust("c", "p1", 300)); !r.Replay || r.Outcome != gm.OutcomeDone {
		t.Errorf("原帳號重送 %+v，要回接手寫下的結果", r)
	}
	if r, err := e.svc.TakeOver(t.Context(), approver2, "c"); err != nil || !r.Replay {
		t.Errorf("再接手一次 %+v、%v，要回同一個結果", r, err)
	}
	if got := e.balance(t, wallet("p1")); got != 300 || len(e.records(t)) != len(rs) {
		t.Errorf("重送之後玩家 %d、紀錄 %d 筆，要 300、%d 筆", got, len(e.records(t)), len(rs))
	}
}

// 核准人寫了核准的意圖就離開：申請停在「套用中」，別人不能再決定、也不會過期。另一位核准人接手之後照原本的核准生效，
// 核准的人仍是原本那位。
func TestTakeOverCompletesApproval(t *testing.T) {
	t.Parallel()
	e := stuck(t, approver, gm.Approve{ID: "ok", Request: "r", Note: "已確認"}, func(e *env) {
		e.mustDo(t, support, adjust("r", "p1", 5000))
	})
	e.clock.advance(ttl * 2) // 過了有效期限也接得了：決定在期限內就寫下了
	if r := e.request(t, "r"); r.State != gm.StateApproving {
		t.Fatalf("申請 %s，要停在套用中", r.State)
	}
	e.wantErr(t, approver2, gm.Reject{ID: "no", Request: "r", Note: "不行"}, gm.ErrNotPending)
	if res, err := e.svc.TakeOver(t.Context(), approver2, "ok"); err != nil || res.Outcome != gm.OutcomeDone || res.Request != "r" {
		t.Fatalf("接手 %+v、%v，要生效", res, err)
	}
	consistent(t, e)
	r := e.request(t, "r")
	if r.State != gm.StateApproved || r.DecidedBy != approver.ID || r.TakenBy != approver2.ID || r.Note != "已確認" {
		t.Errorf("申請 %+v，要是 %s 核准、%s 接手", r, approver.ID, approver2.ID)
	}
	v, err := e.svc.Player(t.Context(), support, game, "p1")
	if err != nil || len(v.Adjustments) != 1 || v.Balance != 5000 {
		t.Fatalf("玩家頁 %+v、%v，要 5000、一筆調整", v, err)
	}
	if adj := v.Adjustments[0]; adj.By != support.ID || adj.ApprovedBy != approver.ID || adj.TakenBy != approver2.ID {
		t.Errorf("調整明細 %+v", adj)
	}
}

// 接手不重新判斷，但確定的拒絕照樣是結果：玩家的積分在這之間用掉了，申請結束成「套用時被拒」，不再懸著。
func TestTakeOverWritesRefusal(t *testing.T) {
	t.Parallel()
	ledger := &flakyLedger{}
	e := newEnv(t)
	e.grant(t, "p1", 500)
	ledger.Ledger = e.ledger
	svc, err := gm.New(policy(), gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{game: ledger, "slots": e.ledgers["slots"]}, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	ledger.set(true, false) // 沒送到遊戲，結果不明
	if _, err = svc.Do(t.Context(), operator, adjust("c", "p1", -400)); err == nil {
		t.Fatal("帳本逾時要回錯")
	}
	ledger.set(false, false)
	if err = e.ledger.Grant(t.Context(), "p1", -300); err != nil {
		t.Fatal(err)
	}
	res, err := svc.TakeOver(t.Context(), approver, "c")
	if !errors.Is(err, gm.ErrInsufficient) || res.Outcome != gm.OutcomeRefused {
		t.Fatalf("接手 %+v、%v，要是餘額不足的拒絕", res, err)
	}
	if d := dangling(e.records(t)); len(d) != 0 {
		t.Errorf("還有 %d 筆懸著", len(d))
	}
}

func TestTakeOverIsRefused(t *testing.T) {
	t.Parallel()
	demoApprover := gm.Actor{ID: "demo-zhou", Roles: []gm.Role{gm.RoleApprover}, Demo: true}
	for _, tc := range []struct {
		name string
		who  gm.Actor
		id   gm.CommandID
		want error
	}{
		{"營運不能接手", operator2, "c", gm.ErrForbidden},
		{"客服不能接手", support, "c", gm.ErrForbidden},
		{"檢視不能接手", viewer, "c", gm.ErrForbidden},
		{"角色衝突的帳號", dual, "c", gm.ErrInvalid},
		{"自己的意圖（後來改成核准）", promoted, "c", gm.ErrOwnIntent},
		{"示範身分接不了正式的", demoApprover, "c", gm.ErrNoIntent},
		{"沒有這個編號", approver, "nope", gm.ErrNoIntent},
		{"不用記帳的指令", approver, "big", gm.ErrNoIntent},
		{"編號格式不對", approver, "a b", gm.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := stuck(t, operator, adjust("c", "p1", 300), func(e *env) { e.mustDo(t, support, adjust("big", "p2", 5000)) })
			n := len(e.records(t))
			if res, err := e.svc.TakeOver(t.Context(), tc.who, tc.id); !errors.Is(err, tc.want) || res.Outcome != "" {
				t.Errorf("接手 %+v、%v，要 %v", res, err, tc.want)
			}
			if rs := e.records(t); len(rs) != n || len(dangling(rs)) != 1 {
				t.Errorf("紀錄 %d → %d 筆、懸著 %d 筆；被拒的接手什麼都不能留下", n, len(rs), len(dangling(rs)))
			}
		})
	}
}

// 寫入關閉時也不能接手：帳本不會有新的寫入，意圖留著，打開之後再接。
func TestTakeOverHeldWhenWritesDisabled(t *testing.T) {
	t.Parallel()
	e := stuck(t, operator, adjust("c", "p1", 300))
	p := policy()
	p.Writes = false
	closed := e.sameAs(t, p)
	if _, err := closed.TakeOver(t.Context(), approver, "c"); !errors.Is(err, gm.ErrIntentHeld) {
		t.Fatalf("寫入關閉時接手回 %v", err)
	}
	if len(dangling(e.records(t))) != 1 {
		t.Error("意圖要留著")
	}
	if res, err := e.svc.TakeOver(t.Context(), approver, "c"); err != nil || res.Outcome != gm.OutcomeDone {
		t.Errorf("打開之後接手 %+v、%v", res, err)
	}
	consistent(t, e)
}
