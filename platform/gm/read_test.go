package gm_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 查玩家：餘額讀帳本，明細只列生效了的 GM 調整（直接生效的與核准套用的），新的在前；
// 還在等的申請、被拒的、別的玩家與別款遊戲的都不列。
func TestPlayerShowsEffectiveAdjustments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 200)
	e.mustDo(t, support, adjust("c1", "p1", 300))
	e.clock.advance(time.Second)
	e.mustDo(t, support, adjust("big", "p1", 2*threshold))   // 成為申請
	e.mustDo(t, operator, adjust("wait", "p1", 3*threshold)) // 成為申請，一直沒人決定
	e.wantErr(t, operator, adjust("over", "p1", -900), gm.ErrInsufficient)
	e.mustDo(t, support, adjust("other", "p2", 50))                                                    // 別的玩家
	e.mustDo(t, support, gm.Adjust{ID: "slots", Game: "slots", Player: "p1", Amount: 70, Reason: "x"}) // 別款遊戲
	e.clock.advance(time.Second)
	e.mustDo(t, approver, gm.Approve{ID: "ok", Request: "big", Note: "看過工單"})

	v, err := e.svc.Player(t.Context(), viewer, game, "p1")
	if err != nil {
		t.Fatalf("查玩家：%v", err)
	}
	if v.Game != game || v.Player != "p1" || v.Balance != 200+300+2*threshold {
		t.Errorf("查玩家 %+v，餘額要 %d", v, 200+300+2*threshold)
	}
	want := []gm.Adjustment{
		{Command: "ok", Request: "big", Amount: 2 * threshold, Reason: "活動補償", By: support.ID, ApprovedBy: approver.ID},
		{Command: "c1", Amount: 300, Reason: "活動補償", By: support.ID},
	}
	got := slices.Clone(v.Adjustments)
	for i := range got {
		if got[i].At.IsZero() {
			t.Errorf("第 %d 筆沒有時間", i)
		}
		got[i].At = want[0].At
	}
	if !slices.Equal(got, want) {
		t.Errorf("明細\n got %+v\nwant %+v", got, want)
	}
	if len(v.Adjustments) == 2 && !v.Adjustments[0].At.After(v.Adjustments[1].At) {
		t.Errorf("明細要新的在前：%+v", v.Adjustments)
	}
}

func TestPlayerRejectsBadInput(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, c := range []struct {
		name   string
		a      gm.Actor
		g      gm.GameID
		p      gm.PlayerID
		target error
	}{
		{"不認得的遊戲", viewer, "nope", "p1", gm.ErrInvalid},
		{"玩家識別碼不合格式", viewer, game, "p/1", gm.ErrInvalid},
		{"角色設定衝突", dual, game, "p1", gm.ErrInvalid},
		{"帳號格式不對", gm.Actor{ID: "a b", Roles: []gm.Role{gm.RoleViewer}}, game, "p1", gm.ErrInvalid},
	} {
		if _, err := e.svc.Player(t.Context(), c.a, c.g, c.p); !errors.Is(err, c.target) {
			t.Errorf("%s：%v，要 %v", c.name, err, c.target)
		}
	}
}

// 讀取也照權限表：每個角色對每個讀取方法，允許與拒絕都要對（驗收 G1）。
func TestReadsFollowTheMatrix(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	reads := []struct {
		action gm.Action
		call   func(ctx context.Context, a gm.Actor) error
	}{
		{gm.ActionViewPlayer, func(ctx context.Context, a gm.Actor) error { _, err := e.svc.Player(ctx, a, game, "p1"); return err }},
		{gm.ActionViewRequests, func(ctx context.Context, a gm.Actor) error { _, err := e.svc.Requests(ctx, a); return err }},
		{gm.ActionViewAudit, func(ctx context.Context, a gm.Actor) error { _, err := e.svc.AuditLog(ctx, a, 0, 0); return err }},
		{gm.ActionViewAudit, func(ctx context.Context, a gm.Actor) error { _, err := e.svc.Dangling(ctx, a); return err }},
	}
	for _, r := range reads {
		for _, role := range gm.Roles() {
			a := gm.Actor{ID: "x-" + gm.OperatorID(role), Roles: []gm.Role{role}}
			err := r.call(t.Context(), a)
			if allowed := gm.Allowed(a.Roles, r.action); allowed != (err == nil) || (!allowed && !errors.Is(err, gm.ErrForbidden)) {
				t.Errorf("%s 讀 %s：%v，權限表說 %v", role, r.action, err, allowed)
			}
		}
	}
}

// 帳本說沒有這位玩家：調整是確定的拒絕（寫結果、用掉編號、重送回同一個錯），查玩家回 ErrNoPlayer。
func TestLedgerWithoutThePlayer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	books := e.deps()
	books[game] = noAccounts{}
	svc := e.sameAsWith(t, policy(), books)
	cmd := adjust("c", "ghost", 10)
	if _, err := svc.Do(t.Context(), support, cmd); !errors.Is(err, gm.ErrNoPlayer) {
		t.Fatalf("調整不存在的玩家：%v，要 ErrNoPlayer", err)
	}
	rs := e.records(t)
	if last := rs[len(rs)-1]; last.Outcome != gm.OutcomeRefused || last.Code != "no_player" || len(dangling(rs)) != 0 {
		t.Errorf("最後一筆 %+v，要確定的拒絕 no_player、沒有懸著的意圖", last)
	}
	if r, err := svc.Do(t.Context(), support, cmd); !errors.Is(err, gm.ErrNoPlayer) || !r.Replay {
		t.Errorf("重送 %+v、%v，要回同一個錯", r, err)
	}
	if _, err := svc.Player(t.Context(), viewer, game, "ghost"); !errors.Is(err, gm.ErrNoPlayer) {
		t.Errorf("查不存在的玩家：%v，要 ErrNoPlayer", err)
	}
	consistentWith(t, e, books[game])
}

// noAccounts 是一本沒有任何玩家的帳（例如遊戲那一側不認得這位玩家）。
type noAccounts struct{}

func (noAccounts) Post(context.Context, gm.Tx) error { return gm.ErrLedgerNoAccount }
func (noAccounts) Balance(_ context.Context, a gm.Account) (int64, error) {
	if a.IsSystem() {
		return 0, nil
	}
	return 0, gm.ErrLedgerNoAccount
}

// 稽核紀錄可以從某一筆之後分頁讀。
func TestAuditLogPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, id := range []string{"a", "b", "c"} {
		e.mustDo(t, support, adjust(id, "p1", 10))
	}
	all := e.records(t)
	got, err := e.svc.AuditLog(t.Context(), operator, all[1].Seq, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Seq != all[2].Seq || got[1].Seq != all[3].Seq {
		t.Errorf("第 %d 筆之後兩筆：%+v", all[1].Seq, got)
	}
	if _, err := e.svc.AuditLog(t.Context(), operator, 0, -1); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("筆數是負的：%v，要 ErrInvalid", err)
	}
}

// 懸著的意圖查得到（審查 S-2：之前只有測試找得到），完成之後就不再列。
func TestDanglingIntentsAreListed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ledger := &flakyLedger{Ledger: e.ledger}
	books := e.deps()
	books[game] = ledger
	svc := e.sameAsWith(t, policy(), books)
	ledger.set(true, false)
	if _, err := svc.Do(t.Context(), support, adjust("c", "p1", 10)); !errors.Is(err, errDisk) {
		t.Fatalf("帳本出錯時回 %v", err)
	}
	ds, err := svc.Dangling(t.Context(), operator)
	if err != nil {
		t.Fatal(err)
	}
	if want := dangling(e.records(t)); len(ds) != 1 || !slices.EqualFunc(ds, want, func(a, b gm.Record) bool { return a.Seq == b.Seq }) {
		t.Errorf("懸著的意圖 %+v，要 %+v", ds, want)
	}
	ledger.set(false, false)
	e.mustDo(t, support, adjust("c", "p1", 10))
	if ds, err = svc.Dangling(t.Context(), operator); err != nil || len(ds) != 0 {
		t.Errorf("完成之後還列出 %+v、%v", ds, err)
	}
}

// 示範身分做的事在稽核紀錄裡標成示範，標記算進雜湊；同一個編號換成非示範的身分重送算衝突。
func TestDemoActorsAreMarked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	demo := gm.Actor{ID: "demo-zhe", Roles: []gm.Role{gm.RoleSupport}, Demo: true}
	e.mustDo(t, demo, adjust("d", "p1", 10))
	e.mustDo(t, support, adjust("r", "p1", 10))
	rs := e.demoRecords(t)
	for name, c := range map[string]struct {
		rs   []gm.Record
		cmd  gm.CommandID
		demo bool
	}{"示範": {rs, "d", true}, "正式": {e.records(t), "r", false}} {
		if len(c.rs) != 2 || slices.ContainsFunc(c.rs, func(r gm.Record) bool { return r.Command != c.cmd || r.Demo != c.demo }) {
			t.Errorf("%s的那一份 %+v，要只有 %s 的意圖與結果、標記 %v", name, c.rs, c.cmd, c.demo)
		}
	}
	if err := gm.VerifyChain(rs); err != nil {
		t.Fatal(err)
	}
	forged := slices.Clone(rs)
	forged[0].Demo = !forged[0].Demo
	if err := gm.VerifyChain(forged); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("改掉示範標記沒被驗出來：%v", err)
	}
	e.wantErr(t, gm.Actor{ID: demo.ID, Roles: demo.Roles}, adjust("d", "p1", 10), gm.ErrKeyConflict)
	v, err := e.svc.Player(t.Context(), viewer, game, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Adjustments) != 2 || !v.Adjustments[1].Demo || v.Adjustments[0].Demo {
		t.Errorf("明細的示範標記 %+v", v.Adjustments)
	}
}

// 寫入關閉時，新的指令被拒（寫紀錄、用掉編號），重送也沒用；只有懸著的意圖會標出「寫入打開後用同一個編號重送」（審查 G-2）。
func TestWritesDisabledMarksOnlyHeldIntents(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p := policy()
	p.Writes = false
	off := e.sameAs(t, p)
	_, err := off.Do(t.Context(), support, adjust("new", "p1", 10))
	if !errors.Is(err, gm.ErrWritesDisabled) || errors.Is(err, gm.ErrIntentHeld) {
		t.Errorf("寫入關閉時新的指令：%v，要 ErrWritesDisabled、不標成懸著的意圖", err)
	}
}

// sameAsWith 和 sameAs 相同，另外換掉各款遊戲的帳。
func (e *env) sameAsWith(t *testing.T, p gm.Policy, books map[gm.GameID]gm.Ledger) *gm.Service {
	t.Helper()
	svc, err := gm.New(p, gm.Deps{Ledgers: books, Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// consistentWith 只核對稽核紀錄本身：沒有懸著的意圖、雜湊串得起來（帳本是假的，不對帳）。
func consistentWith(t *testing.T, e *env, _ gm.Ledger) {
	t.Helper()
	rs := e.records(t)
	if d := dangling(rs); len(d) > 0 {
		t.Errorf("還有沒有結果的意圖：%+v", d)
	}
	if err := gm.VerifyChain(rs); err != nil {
		t.Error(err)
	}
}
