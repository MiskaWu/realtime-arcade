package gm_test

import (
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 登入寫一筆稽核紀錄，回這個帳號自己最近一次登入的時間；別人的登入、自己的調整都不算。
func TestSignInIsAudited(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := func(a gm.Actor) time.Time {
		t.Helper()
		last, err := e.svc.SignIn(t.Context(), a)
		if err != nil {
			t.Fatal(err)
		}
		return last
	}
	first := e.clock.Now()
	if last := in(operator); !last.IsZero() {
		t.Errorf("第一次登入，上一次是 %v，要沒有", last)
	}
	e.clock.advance(time.Hour)
	in(approver)
	e.mustDo(t, operator, adjust("c", "p1", 10))
	e.clock.advance(time.Hour)
	second := e.clock.Now()
	if last := in(operator); !last.Equal(first) {
		t.Errorf("第二次登入，上一次是 %v，要 %v", last, first)
	}
	e.clock.advance(time.Hour)
	if last := in(operator); !last.Equal(second) {
		t.Errorf("第三次登入，上一次是 %v，要第二次的 %v", last, second)
	}
	var got []gm.OperatorID
	for _, r := range e.records(t) {
		if r.Action == gm.ActionSignIn {
			got = append(got, r.Actor)
			if r.Outcome != gm.OutcomeDone || r.Demo || len(r.Roles) == 0 || r.Input != (gm.Input{}) {
				t.Errorf("登入的紀錄 %+v", r)
			}
		}
	}
	if len(got) != 4 || got[0] != operator.ID || got[1] != approver.ID || got[2] != operator.ID || got[3] != operator.ID {
		t.Errorf("登入的紀錄是 %v，要營運、核准、營運、營運", got)
	}
	if err := gm.VerifyChain(e.records(t)); err != nil {
		t.Error(err)
	}
}

// 示範身分人人可登，不記；登入不在權限表上，沒有哪個角色「能做」它。
func TestSignInIsForRealAccountsOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, err := e.svc.SignIn(t.Context(), demoSupport); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("示範身分：%v，要 ErrInvalid", err)
	}
	if n := len(e.records(t)) + len(e.demoRecords(t)); n != 0 {
		t.Errorf("留下 %d 筆紀錄，要 0", n)
	}
	if gm.Allowed(gm.Roles(), gm.ActionSignIn) {
		t.Error("登入出現在權限表上")
	}
}

// 稽核紀錄寫不進去時回錯，但上一次登入的時間照樣回：登入那一層放行時仍能顯示。
func TestSignInReportsWriteFailure(t *testing.T) {
	t.Parallel()
	f := &flakyAudit{}
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { f.Audit = a; return f })
	first := e.clock.Now()
	if _, err := e.svc.SignIn(t.Context(), operator); err != nil {
		t.Fatal(err)
	}
	f.set(0, 1)
	if last, err := e.svc.SignIn(t.Context(), operator); !errors.Is(err, errDisk) || !last.Equal(first) {
		t.Errorf("寫不進去：%v、%v，要儲存的錯、上一次 %v", last, err, first)
	}
}
