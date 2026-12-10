package gm_test

import (
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// 示範身分：預備環境的示範登入發的，任何訪客都拿得到。
var (
	demoSupport  = gm.Actor{ID: "demo-support", Roles: []gm.Role{gm.RoleSupport}, Demo: true}
	demoOperator = gm.Actor{ID: "demo-operator", Roles: []gm.Role{gm.RoleOperator}, Demo: true}
	demoApprover = gm.Actor{ID: "demo-approver", Roles: []gm.Role{gm.RoleApprover}, Demo: true}
)

// newLiveEnv：百家樂（game）接上遊戲的真帳本（Policy.NoDemo），老虎機是替身。
func newLiveEnv(t *testing.T) *env {
	t.Helper()
	p := policy()
	p.NoDemo = []gm.GameID{game}
	return newEnvWith(t, p, nil)
}

// 示範身分不能動接上真帳本的遊戲（ADR-0006 決策 6 的驗收；GM 經 /gm/ 對公網開、示範登入人人可用）：
// 調整、核准、駁回都記成被拒（demo_game），帳不動、申請照舊等著；正式帳號照常；替身帳本的遊戲示範身分照常。
func TestDemoCannotTouchLiveGames(t *testing.T) {
	t.Parallel()
	e := newLiveEnv(t)
	e.grant(t, "p1", 500)
	wallet, _ := gm.PlayerAccount("p1")

	e.wantErr(t, demoSupport, adjust("d1", "p1", 100), gm.ErrDemoGame)
	e.mustDo(t, operator, adjust("big", "p1", 2*threshold)) // 正式帳號提出申請
	e.wantErr(t, demoApprover, gm.Approve{ID: "a1", Request: "big", Note: "示範核准"}, gm.ErrDemoGame)
	e.wantErr(t, demoApprover, gm.Reject{ID: "r1", Request: "big", Note: "示範駁回"}, gm.ErrDemoGame)
	if got := e.balance(t, wallet); got != 500 {
		t.Fatalf("示範身分被拒之後餘額 %d，要 500", got)
	}
	if st := e.request(t, "big").State; st != gm.StatePending {
		t.Fatalf("示範身分被拒之後申請是 %v，要還在等", st)
	}
	for _, r := range e.records(t) {
		if r.Demo && (r.Outcome != gm.OutcomeRefused || r.Code != "demo_game") {
			t.Errorf("示範身分的紀錄 %+v 要是被拒、代碼 demo_game", r)
		}
	}
	e.mustDo(t, approver, gm.Approve{ID: "ok", Request: "big", Note: "看過工單"})
	if got := e.balance(t, wallet); got != 500+2*threshold {
		t.Errorf("正式帳號核准後餘額 %d，要 %d", got, 500+2*threshold)
	}
	e.mustDo(t, demoSupport, gm.Adjust{ID: "d2", Game: "slots", Player: "p1", Amount: 10, Reason: "示範補發"})
	if _, err := e.svc.Player(t.Context(), demoSupport, game, "p1"); !errors.Is(err, gm.ErrDemoGame) {
		t.Errorf("示範身分查接上的遊戲：%v，要 ErrDemoGame", err)
	}
}

// 示範身分只讀得到示範身分做的事：稽核紀錄、懸著的意圖、申請、玩家的調整明細都濾掉正式帳號的紀錄，
// 訪客看不到正式帳號做過什麼、對哪些玩家。正式帳號照樣看得到全部。
func TestDemoSeesOnlyDemoRecords(t *testing.T) {
	t.Parallel()
	e := newLiveEnv(t)
	slotsAdjust := func(id string, p gm.PlayerID, amount int64) gm.Adjust {
		return gm.Adjust{ID: gm.CommandID(id), Game: "slots", Player: p, Amount: amount, Reason: "活動補償"}
	}
	e.mustDo(t, support, slotsAdjust("real-1", "p1", 100))
	e.mustDo(t, operator, slotsAdjust("real-big", "p1", 2*threshold))
	e.mustDo(t, demoSupport, slotsAdjust("demo-1", "p1", 20))
	e.mustDo(t, demoOperator, slotsAdjust("demo-big", "p1", 3*threshold))

	rs, err := e.svc.AuditLog(t.Context(), demoOperator, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if !r.Demo {
			t.Errorf("示範身分讀到正式帳號的紀錄 %+v", r)
		}
	}
	if len(rs) != 3 { // demo-1 的意圖與結果、demo-big 成為申請
		t.Errorf("示範身分讀到 %d 筆，要 3 筆示範紀錄", len(rs))
	}
	if page, _ := e.svc.AuditLog(t.Context(), demoOperator, 0, 1); len(page) != 1 || !page[0].Demo {
		t.Errorf("示範身分分頁一筆：%+v，要一筆示範紀錄（先濾再取筆數）", page)
	}
	reqs, err := e.svc.Requests(t.Context(), demoApprover)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 || reqs[0].ID != "demo-big" {
		t.Errorf("示範身分讀到的申請 %+v，只要 demo-big", reqs)
	}
	v, err := e.svc.Player(t.Context(), demoSupport, "slots", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Adjustments) != 1 || v.Adjustments[0].Command != "demo-1" {
		t.Errorf("示範身分讀到的調整明細 %+v，只要 demo-1", v.Adjustments)
	}
	if all, _ := e.svc.AuditLog(t.Context(), operator, 0, 0); len(all) != 6 {
		t.Errorf("正式帳號讀到 %d 筆，要全部 6 筆", len(all))
	}
	if all, _ := e.svc.Requests(t.Context(), approver); len(all) != 2 {
		t.Errorf("正式帳號讀到 %d 筆申請，要 2 筆", len(all))
	}
}

// 示範身分的懸著意圖只看得到示範的。
func TestDemoDanglingIsFiltered(t *testing.T) {
	t.Parallel()
	p := policy()
	p.NoDemo = []gm.GameID{game}
	slots := &flakyLedger{Ledger: memstore.NewLedger()}
	svc, err := gm.New(p, gm.Deps{
		Ledgers: map[gm.GameID]gm.Ledger{game: memstore.NewLedger(), "slots": slots},
		Audit:   memstore.NewAudit(), Clock: &fakeClock{now: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatal(err)
	}
	slots.set(true, false)
	for _, a := range []gm.Actor{support, demoSupport} {
		if _, doErr := svc.Do(t.Context(), a, gm.Adjust{ID: gm.CommandID(a.ID), Game: "slots", Player: "p1", Amount: 10, Reason: "x"}); doErr == nil {
			t.Fatal("帳本逾時要回錯")
		}
	}
	got, err := svc.Dangling(t.Context(), demoOperator)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Demo {
		t.Errorf("示範身分看到的懸著意圖 %+v，只要示範的那一筆", got)
	}
	if all, _ := svc.Dangling(t.Context(), operator); len(all) != 2 {
		t.Errorf("正式帳號看到 %d 筆懸著的意圖，要 2", len(all))
	}
}

// 設定：NoDemo 只能列設定裡有的遊戲。
func TestNoDemoMustBeKnownGames(t *testing.T) {
	t.Parallel()
	deps := gm.Deps{
		Ledgers: map[gm.GameID]gm.Ledger{game: memstore.NewLedger(), "slots": memstore.NewLedger()},
		Audit:   memstore.NewAudit(), Clock: &fakeClock{},
	}
	p := policy()
	p.NoDemo = []gm.GameID{game}
	if _, err := gm.New(p, deps); err != nil {
		t.Fatalf("NoDemo 列設定裡有的遊戲：%v", err)
	}
	p.NoDemo = []gm.GameID{game, "poker"}
	if _, err := gm.New(p, deps); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("NoDemo 列了設定裡沒有的遊戲：%v，要 ErrInvalid", err)
	}
}
