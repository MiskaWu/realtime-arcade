package gm_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// nobody 是沒有任何角色的帳號：角色設定合法，但權限表什麼都不允許。
var nobody = gm.Actor{ID: "nobody-1"}

func query(p gm.PlayerID) gm.PlayerQuery {
	return gm.PlayerQuery{Game: game, Player: p, Limit: gm.MaxPage}
}

func (e *env) view(t *testing.T, a gm.Actor, q gm.PlayerQuery) (gm.PlayerView, error) {
	t.Helper()
	return e.svc.ViewPlayer(t.Context(), a, q)
}

func roundAt(id string, minute int, verify string) gm.Round {
	return gm.Round{
		ID: id, At: time.Date(2026, 12, 9, 14, minute, 0, 0, time.UTC), Version: "v1",
		Bet: 10, Win: 20, Balance: 510, Verify: verify,
	}
}

// 有權限的角色看得到玩家在這一款遊戲的餘額、帳本明細（含 GM 調整的原因）與最近的局；別款遊戲的不在裡面。
func TestViewPlayerShowsLedgerAndRounds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 500)
	e.mustDo(t, operator, adjust("a1", "p1", 200))
	e.rounds[game].Add("p1", roundAt("r1", 1, "/verify/r1"))
	e.rounds[game].Add("p1", roundAt("r2", 2, ""))
	e.rounds["slots"].Add("p1", roundAt("s1", 3, "/verify/s1"))
	v, err := e.view(t, support, query("p1"))
	if err != nil {
		t.Fatal(err)
	}
	if v.Balance != 700 {
		t.Errorf("餘額 %d，要 700", v.Balance)
	}
	if len(v.Lines) != 2 {
		t.Fatalf("明細 %+v，要 2 列（發積分、GM 調整）", v.Lines)
	}
	if l := v.Lines[0]; l.Amount != 500 || l.Balance != 500 {
		t.Errorf("第 1 列 %+v，要發 500、餘額 500", l)
	}
	if l := v.Lines[1]; l.Key != "gm/a1" || l.Amount != 200 || l.Balance != 700 || l.Note != "活動補償" {
		t.Errorf("第 2 列 %+v，要 gm/a1、200、餘額 700、附註是調整原因", l)
	}
	ids := make([]string, 0, len(v.Rounds))
	for _, r := range v.Rounds {
		ids = append(ids, r.ID)
	}
	if !slices.Equal(ids, []string{"r2", "r1"}) {
		t.Fatalf("最近的局 %v，要 [r2 r1]（新的在前、只有百家樂的）", ids)
	}
	if v.Rounds[1].Verify != "/verify/r1" || v.Rounds[0].Verify != "" {
		t.Errorf("驗算連結 %q、%q，要原樣", v.Rounds[0].Verify, v.Rounds[1].Verify)
	}
	if v.Seq == 0 {
		t.Error("沒有回這次查詢的稽核紀錄序號")
	}
}

// 帳本明細分頁：序號大於 After、最多 Limit 筆。
func TestViewPlayerPagesLedger(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for range 5 {
		e.grant(t, "p1", 10)
	}
	q := query("p1")
	q.Limit = 2
	seen := make([]int64, 0, 5)
	for range 4 {
		v, err := e.view(t, viewer, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Lines) > 2 {
			t.Fatalf("一頁 %d 列，要最多 2 列", len(v.Lines))
		}
		for _, l := range v.Lines {
			seen = append(seen, l.Balance)
		}
		if len(v.Lines) > 0 {
			q.After = v.Lines[len(v.Lines)-1].Seq
		}
	}
	if !slices.Equal(seen, []int64{10, 20, 30, 40, 50}) {
		t.Fatalf("翻完的餘額 %v，要 [10 20 30 40 50]", seen)
	}
}

// 查玩家一律寫一筆稽核紀錄（動作 player.view，沒有指令編號）：權限表允許的記成生效，不允許的記成被拒並回 ErrForbidden。
func TestViewPlayerIsAudited(t *testing.T) {
	t.Parallel()
	for _, a := range []gm.Actor{viewer, support, operator, approver, nobody} {
		e := newEnv(t)
		v, err := e.view(t, a, query("p1"))
		allowed := gm.Allowed(a.Roles, gm.ActionViewPlayer)
		if allowed && err != nil {
			t.Fatalf("%s 查玩家：%v", a.ID, err)
		}
		if !allowed && !errors.Is(err, gm.ErrForbidden) {
			t.Fatalf("%s 查玩家：%v，要 ErrForbidden", a.ID, err)
		}
		rs := e.records(t)
		if len(rs) != 1 {
			t.Fatalf("%s 查一次，稽核紀錄 %d 筆，要 1 筆", a.ID, len(rs))
		}
		r := rs[0]
		want := gm.Record{
			Seq: 1, At: e.clock.Now(), Actor: a.ID, Roles: a.Roles, Action: gm.ActionViewPlayer,
			Input: gm.Input{Game: game, Player: "p1"}, Outcome: gm.OutcomeDone,
		}
		if !allowed {
			want.Outcome, want.Code = gm.OutcomeRefused, "forbidden"
		}
		if r.Seq != want.Seq || !r.At.Equal(want.At) || r.Actor != want.Actor || !slices.Equal(r.Roles, want.Roles) ||
			r.Command != "" || r.Action != want.Action || r.Input != want.Input || r.Outcome != want.Outcome || r.Code != want.Code ||
			r.Request != "" || r.Event != "" || r.EffectKey != "" {
			t.Errorf("%s 查玩家的紀錄 %+v，要 %+v", a.ID, r, want)
		}
		if allowed && v.Seq != r.Seq {
			t.Errorf("%s 拿到的序號 %d，紀錄是 %d", a.ID, v.Seq, r.Seq)
		}
		if !allowed && (v.Lines != nil || v.Rounds != nil || v.Balance != 0) {
			t.Errorf("%s 被拒還拿到資料：%+v", a.ID, v)
		}
	}
}

// 不合規定的查詢回 ErrInvalid，不寫紀錄、不讀資料。
func TestViewPlayerRejectsInvalidQueries(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	cases := map[string]struct {
		a gm.Actor
		q func(*gm.PlayerQuery)
	}{
		"不認得的遊戲":       {support, func(q *gm.PlayerQuery) { q.Game = "poker" }},
		"沒有玩家":         {support, func(q *gm.PlayerQuery) { q.Player = "" }},
		"玩家識別碼有空白":     {support, func(q *gm.PlayerQuery) { q.Player = "p 1" }},
		"玩家識別碼像系統帳戶":   {support, func(q *gm.PlayerQuery) { q.Player = "sys/gm-adjust" }},
		"After 是負的":    {support, func(q *gm.PlayerQuery) { q.After = -1 }},
		"Limit 是 0":    {support, func(q *gm.PlayerQuery) { q.Limit = 0 }},
		"Limit 超過一頁上限": {support, func(q *gm.PlayerQuery) { q.Limit = gm.MaxPage + 1 }},
		"沒有帳號":         {gm.Actor{Roles: []gm.Role{gm.RoleSupport}}, func(*gm.PlayerQuery) {}},
		"角色組合不合規定":     {dual, func(*gm.PlayerQuery) {}},
		"不認得的角色":       {gm.Actor{ID: "x-1", Roles: []gm.Role{"admin"}}, func(*gm.PlayerQuery) {}},
	}
	for name, c := range cases {
		q := query("p1")
		c.q(&q)
		if v, err := e.view(t, c.a, q); !errors.Is(err, gm.ErrInvalid) || v.Lines != nil || v.Rounds != nil {
			t.Errorf("%s：%+v、%v，要 ErrInvalid、沒有資料", name, v, err)
		}
	}
	if rs := e.records(t); len(rs) != 0 {
		t.Fatalf("不合規定的查詢寫了 %d 筆紀錄", len(rs))
	}
}

// 正式環境關閉寫入時照樣能查（查詢不是寫入），照樣寫紀錄。
func TestViewPlayerWorksWhenWritesDisabled(t *testing.T) {
	t.Parallel()
	p := policy()
	p.Writes = false
	e := newEnvWith(t, p, nil)
	e.grant(t, "p1", 50)
	v, err := e.view(t, viewer, query("p1"))
	if err != nil || v.Balance != 50 {
		t.Fatalf("關閉寫入時查玩家：%+v、%v，要餘額 50", v, err)
	}
	if rs := e.records(t); len(rs) != 1 || rs[0].Outcome != gm.OutcomeDone {
		t.Fatalf("關閉寫入時查玩家的紀錄 %+v，要 1 筆生效", rs)
	}
}

// 驗算連結只留能安全放進 GM 頁面的：同站路徑或 https 網址；其他清成空的，該局其餘欄位照常。
func TestUnsafeVerifyLinksAreDropped(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	links := []string{"/verify/1", "javascript:alert(1)", "https://example.test/verify?r=1", "//evil.test/x"}
	for i, l := range links {
		e.rounds[game].Add("p1", roundAt(string(rune('a'+i)), i, l))
	}
	v, err := e.view(t, support, query("p1"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range v.Rounds {
		got[r.ID] = r.Verify
		if r.Bet != 10 || r.Win != 20 {
			t.Errorf("第 %s 局的其他欄位被改了：%+v", r.ID, r)
		}
	}
	want := map[string]string{"a": "/verify/1", "b": "", "c": "https://example.test/verify?r=1", "d": ""}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("第 %s 局的驗算連結 %q，要 %q", id, got[id], w)
		}
	}
}

func TestSafeLink(t *testing.T) {
	t.Parallel()
	safe := []string{"/verify/r1", "/slots/verify?round=r1&nonce=3", "https://example.test/verify", "HTTPS://example.test/v"}
	unsafe := []string{
		"", "javascript:alert(1)", "JavaScript:alert(1)", "data:text/html,x", "http://example.test/v", "//evil.test/v",
		"/\\evil.test/v", "\\\\evil.test", "verify/r1", "https://", "https://user@evil.test/v", "/verify\n/r1", "/ verify",
		"https://example.test/\u202e", "/" + strings.Repeat("a", 2048),
	}
	for _, s := range safe {
		if !gm.SafeLink(s) {
			t.Errorf("SafeLink(%q) = false，要 true", s)
		}
	}
	for _, s := range unsafe {
		if gm.SafeLink(s) {
			t.Errorf("SafeLink(%q) = true，要 false", s)
		}
	}
}

type failingAudit struct{ gm.Audit }

func (failingAudit) Append(context.Context, gm.Record) (gm.Record, error) {
	return gm.Record{}, errors.New("稽核紀錄寫不進去")
}

type failingRounds struct{}

func (failingRounds) Recent(context.Context, gm.PlayerID, int) ([]gm.Round, error) {
	return nil, errors.New("遊戲沒回應")
}

// 先寫紀錄再讀資料：紀錄寫不進去就不回任何資料；讀資料失敗時紀錄已經在（記的是「查了」）。
func TestViewPlayerRecordsBeforeReading(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { return failingAudit{a} })
	e.grant(t, "p1", 50)
	e.rounds[game].Add("p1", roundAt("r1", 1, ""))
	if v, err := e.view(t, support, query("p1")); err == nil || v.Lines != nil || v.Rounds != nil || v.Balance != 0 {
		t.Fatalf("紀錄寫不進去：%+v、%v，要錯誤而且沒有資料", v, err)
	}

	e = newEnv(t)
	deps := gm.Deps{Ledgers: e.deps(), Rounds: e.roundDeps(), Audit: e.audit, Clock: e.clock}
	deps.Rounds[game] = failingRounds{}
	svc, err := gm.New(policy(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ViewPlayer(t.Context(), support, query("p1")); err == nil {
		t.Fatal("局紀錄讀不到卻沒有錯誤")
	}
	if rs := e.records(t); len(rs) != 1 || rs[0].Action != gm.ActionViewPlayer {
		t.Fatalf("讀資料失敗時的紀錄 %+v，要已經有 1 筆查詢紀錄", rs)
	}
}

// 查詢紀錄不影響申請、累計門檻與指令的重送，稽核紀錄照樣串得起來。
func TestViewRecordsDontAffectCommands(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 5_000)
	view := func() {
		t.Helper()
		if _, err := e.view(t, operator, query("p1")); err != nil {
			t.Fatal(err)
		}
	}
	view()
	e.mustDo(t, operator, adjust("a1", "p1", threshold-1))
	view()
	if r := e.mustDo(t, operator, adjust("a2", "p1", 2)); r.Outcome != gm.OutcomePending {
		t.Fatalf("中間夾了查詢，累計超過門檻那一筆 %s，要成為申請", r.Outcome)
	}
	view()
	if r := e.mustDo(t, operator, adjust("a1", "p1", threshold-1)); !r.Replay {
		t.Fatal("中間夾了查詢，重送 a1 沒有被認出來")
	}
	rs, err := e.svc.Requests(t.Context(), approver)
	if err != nil || len(rs) != 1 || rs[0].ID != "a2" {
		t.Fatalf("申請 %+v、%v，要只有 a2", rs, err)
	}
	e.mustDo(t, approver, gm.Approve{ID: "ok", Request: "a2", Note: "核對過"})
	if err := gm.VerifyChain(e.records(t)); err != nil {
		t.Fatal(err)
	}
}
