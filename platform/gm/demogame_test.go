package gm_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/auditlog"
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
// 調整記成被拒（demo_game）；正式帳號的申請示範身分看不到，核准、駁回都當成沒有這筆（no_request）；帳不動、申請照舊等著；
// 正式帳號照常；替身帳本的遊戲示範身分照常。
func TestDemoCannotTouchLiveGames(t *testing.T) {
	t.Parallel()
	e := newLiveEnv(t)
	e.grant(t, "p1", 500)
	wallet, _ := gm.PlayerAccount("p1")

	e.wantErr(t, demoSupport, adjust("d1", "p1", 100), gm.ErrDemoGame)
	e.mustDo(t, operator, adjust("big", "p1", 2*threshold)) // 正式帳號提出申請
	e.wantErr(t, demoApprover, gm.Approve{ID: "a1", Request: "big", Note: "示範核准"}, gm.ErrNoRequest)
	e.wantErr(t, demoApprover, gm.Reject{ID: "r1", Request: "big", Note: "示範駁回"}, gm.ErrNoRequest)
	if got := e.balance(t, wallet); got != 500 {
		t.Fatalf("示範身分被拒之後餘額 %d，要 500", got)
	}
	if st := e.request(t, "big").State; st != gm.StatePending {
		t.Fatalf("示範身分被拒之後申請是 %v，要還在等", st)
	}
	want := map[gm.CommandID]gm.Code{"d1": "demo_game", "a1": "no_request", "r1": "no_request"}
	rs := e.demoRecords(t)
	if len(rs) != len(want) {
		t.Errorf("示範身分有 %d 筆紀錄，要 %d 筆", len(rs), len(want))
	}
	for _, r := range rs {
		if r.Outcome != gm.OutcomeRefused || r.Code != want[r.Command] {
			t.Errorf("示範身分的紀錄 %+v 要是被拒、代碼 %s", r, want[r.Command])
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

// 示範與正式的稽核紀錄是兩份（ADR-0005 決策 9）。示範身分只讀得到示範那一份：稽核紀錄、懸著的意圖、申請、玩家的調整明細
// 都沒有正式帳號的，訪客看不到正式帳號做過什麼、對哪些玩家。正式帳號的稽核紀錄只有正式的；申請與調整明細兩邊都看得到。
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
	all, err := e.svc.AuditLog(t.Context(), operator, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || slices.ContainsFunc(all, func(r gm.Record) bool { return r.Demo }) { // real-1 的意圖與結果、real-big 成為申請
		t.Errorf("正式帳號讀到 %+v，要 3 筆正式的", all)
	}
	for name, rs := range map[string][]gm.Record{"正式": e.records(t), "示範": e.demoRecords(t)} {
		if err := gm.VerifyChain(rs); err != nil || len(rs) != 3 {
			t.Errorf("%s那一份 %d 筆、%v，要 3 筆、各自串得起來", name, len(rs), err)
		}
	}
	if v, _ := e.svc.Player(t.Context(), support, "slots", "p1"); len(v.Adjustments) != 2 {
		t.Errorf("正式帳號讀到的調整明細 %+v，要兩邊各一筆", v.Adjustments)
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
		Audit:   memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: &fakeClock{now: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)},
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
		Audit:   memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: &fakeClock{},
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

// 示範身分不能決定正式帳號的申請（任何遊戲，含替身帳本）：示範登入人人拿得到，核准人的示範身分不能替正式申請放行或駁回。
// 回應和稽核紀錄都和「沒有這筆申請」一樣，訪客從被拒的樣子猜不出正式帳號有哪些申請。示範身分自己的申請照常決定。
func TestDemoCannotDecideRealRequests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 500)
	e.mustDo(t, operator, adjust("real-big", "p1", 2*threshold))
	e.mustDo(t, demoOperator, adjust("demo-big", "p1", 3*threshold))

	e.wantErr(t, demoApprover, gm.Approve{ID: "a-real", Request: "real-big", Note: "示範核准"}, gm.ErrNoRequest)
	e.wantErr(t, demoApprover, gm.Reject{ID: "r-real", Request: "real-big", Note: "示範駁回"}, gm.ErrNoRequest)
	e.wantErr(t, demoApprover, gm.Approve{ID: "a-none", Request: "no-such", Note: "示範核准"}, gm.ErrNoRequest)
	e.wantErr(t, demoApprover, gm.Reject{ID: "r-none", Request: "no-such", Note: "示範駁回"}, gm.ErrNoRequest)
	if st := e.request(t, "real-big").State; st != gm.StatePending {
		t.Fatalf("示範身分被拒之後正式申請是 %v，要還在等", st)
	}

	// 被拒的紀錄：拿掉編號與時間之後，決定正式申請和決定不存在的申請一模一樣。
	byCmd := map[gm.CommandID]gm.Record{}
	for _, r := range e.demoRecords(t) {
		byCmd[r.Command] = r
	}
	shape := func(r gm.Record) gm.Record {
		r.Seq, r.At, r.Command, r.Input.Request, r.Request, r.Prev, r.Hash = 0, time.Time{}, "", "", "", "", ""
		return r
	}
	for _, pair := range [][2]gm.CommandID{{"a-real", "a-none"}, {"r-real", "r-none"}} {
		got, none := byCmd[pair[0]], byCmd[pair[1]]
		if got.Code != "no_request" || fmt.Sprint(shape(got)) != fmt.Sprint(shape(none)) {
			t.Errorf("決定正式申請的紀錄 %+v\n和決定不存在的申請 %+v 不一樣", got, none)
		}
	}

	e.mustDo(t, demoApprover, gm.Approve{ID: "a-demo", Request: "demo-big", Note: "示範核准"})
	e.mustDo(t, approver, gm.Approve{ID: "a-ok", Request: "real-big", Note: "看過工單"})
}

// 正式帳號不決定示範身分提出的申請（demo_request），任何遊戲都一樣：示範登入人人可用，正式核准人一旦能核准示範的申請，
// 一個人就能用「人人可登的示範提出者＋自己的正式核准帳號」湊出雙人核准；接上真帳本之前提出的示範申請，換上持久儲存後
// 會留到接上之後，被正式核准就進了真帳本。正式帳號照樣看得到它（申請清單不藏），被拒寫進紀錄、申請照舊等著，示範核准人照常決定。
// 示範身分提出、已經過期的申請：正式帳號來決定照樣是 demo_request，不替它記過期。過期的事件寫在決定的人名下，
// 寫成正式帳號的紀錄，示範身分就看到申請過期、卻找不到是誰記的（示範與正式的紀錄互不相見）。列出時一樣顯示過期；
// 示範身分來決定時才記下過期。
func TestRealDoesNotExpireDemoRequests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 500)
	e.mustDo(t, demoOperator, adjust("demo-big", "p1", 2*threshold))
	e.clock.advance(ttl)
	e.wantErr(t, approver, gm.Approve{ID: "a-real", Request: "demo-big", Note: "正式核准"}, gm.ErrDemoRequest)
	if st := e.request(t, "demo-big").State; st != gm.StateExpired {
		t.Fatalf("過期的示範申請列出時是 %v，要過期", st)
	}
	expired := func() (n int) {
		for _, r := range slices.Concat(e.records(t), e.demoRecords(t)) {
			if r.Request == "demo-big" && r.Event == gm.EventExpired {
				n++
			}
		}
		return n
	}
	if n := expired(); n != 0 {
		t.Fatalf("正式帳號被拒之後有 %d 筆過期紀錄，要 0 筆", n)
	}
	e.wantErr(t, demoApprover, gm.Approve{ID: "a-demo", Request: "demo-big", Note: "示範核准"}, gm.ErrExpired)
	if n := expired(); n != 1 {
		t.Errorf("示範核准人來決定之後有 %d 筆過期紀錄，要 1 筆", n)
	}
}

func TestRealCannotDecideDemoRequests(t *testing.T) {
	t.Parallel()
	for name, noDemo := range map[string]bool{"替身帳本": false, "接上真帳本之後": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.grant(t, "p1", 500)
			e.mustDo(t, demoOperator, adjust("demo-big", "p1", 2*threshold))
			live := e.svc
			if noDemo {
				p := policy()
				p.NoDemo = []gm.GameID{game}
				live = e.sameAs(t, p)
			}
			for _, c := range []gm.Command{
				gm.Approve{ID: "a-real", Request: "demo-big", Note: "正式核准"},
				gm.Reject{ID: "r-real", Request: "demo-big", Note: "正式駁回"},
			} {
				if _, err := live.Do(t.Context(), approver, c); !errors.Is(err, gm.ErrDemoRequest) {
					t.Errorf("%+v：%v，要 ErrDemoRequest", c, err)
				}
			}
			// e.request 是用正式核准人列申請：找得到就表示清單沒藏
			if st := e.request(t, "demo-big").State; st != gm.StatePending {
				t.Fatalf("正式帳號被拒之後示範申請是 %v，要還在等", st)
			}
			codes := map[gm.CommandID]gm.Code{}
			for _, r := range e.records(t) {
				codes[r.Command] = r.Code
			}
			for _, id := range []gm.CommandID{"a-real", "r-real"} {
				if codes[id] != "demo_request" {
					t.Errorf("%s 的紀錄代碼是 %q，要 demo_request", id, codes[id])
				}
			}
			if !noDemo {
				e.mustDo(t, demoApprover, gm.Approve{ID: "a-demo", Request: "demo-big", Note: "示範核准"})
			}
		})
	}
}

// 示範身分在遊戲接上真帳本之前提出的申請，接上之後示範身分也不能核准、駁回（demo_game）：設定改了、紀錄還留著
// （換上持久儲存之後會發生；記憶體版本重新部署就清空）。申請照舊等著。
func TestDemoCannotDecideAfterGameConnected(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 500)
	e.mustDo(t, demoOperator, adjust("demo-big", "p1", 2*threshold))
	p := policy()
	p.NoDemo = []gm.GameID{game}
	live := e.sameAs(t, p)
	for _, c := range []gm.Command{
		gm.Approve{ID: "a1", Request: "demo-big", Note: "示範核准"},
		gm.Reject{ID: "r1", Request: "demo-big", Note: "示範駁回"},
	} {
		if _, err := live.Do(t.Context(), demoApprover, c); !errors.Is(err, gm.ErrDemoGame) {
			t.Errorf("%+v：%v，要 ErrDemoGame", c, err)
		}
	}
	if st := e.request(t, "demo-big").State; st != gm.StatePending {
		t.Errorf("被拒之後申請是 %v，要還在等", st)
	}
}

// 訪客把示範那一份稽核紀錄寫滿，只擋示範身分自己：正式帳號照常（以前共用一份，會一起被擋）。
func TestDemoFullDoesNotBlockReal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i := range auditlog.MaxRecords {
		r := gm.Record{Actor: demoSupport.ID, Demo: true, Command: gm.CommandID(fmt.Sprintf("fill-%d", i)), Action: gm.ActionAdjust, Outcome: gm.OutcomeRefused}
		if _, err := e.demo.Append(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	e.wantErr(t, demoSupport, adjust("d", "p1", 10), gm.ErrStoreFull)
	e.mustDo(t, support, adjust("r", "p1", 10))
	if got := e.balance(t, wallet("p1")); got != 10 {
		t.Errorf("正式帳號調整之後餘額 %d，要 10", got)
	}
}
