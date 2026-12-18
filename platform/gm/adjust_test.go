package gm_test

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 門檻以內（含等於門檻）直接記帳：複式記帳，玩家帳戶與 GM 調整帳戶一進一出。
func TestAdjustWithinThresholdApplies(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	r := e.mustDo(t, support, adjust("c1", "p1", threshold))
	if r.Outcome != gm.OutcomeDone || r.EffectKey != "gm/c1" || r.Request != "" {
		t.Fatalf("結果 %+v，要直接生效、交易鍵 gm/c1", r)
	}
	if got := e.balance(t, wallet("p1")); got != threshold {
		t.Errorf("玩家 %d，要 %d", got, threshold)
	}
	if got := e.balance(t, gm.AdjustAccount); got != -threshold {
		t.Errorf("GM 調整帳戶 %d，要 %d", got, -threshold)
	}
	e.mustDo(t, operator, adjust("c2", "p1", -threshold)) // 扣回，也是門檻以內
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("扣回之後玩家 %d，要 0", got)
	}
}

// 驗收 G2：超過門檻成為申請；提出的人不能自己核准：沒有核准角色時被權限表擋，後來換成核准角色也被帳號比對擋；另一個核准人可以。
func TestAdjustOverThresholdNeedsSecondPerson(t *testing.T) {
	t.Parallel()
	for _, amount := range []int64{threshold + 1, -(threshold + 1), limit, -limit} {
		e := newEnv(t)
		e.grant(t, "p1", limit)
		r := e.mustDo(t, operator, adjust("big", "p1", amount))
		if r.Outcome != gm.OutcomePending || r.Request != "big" || r.EffectKey != "" {
			t.Fatalf("調整 %d：結果 %+v，要成為申請 big", amount, r)
		}
		if got := e.balance(t, wallet("p1")); got != limit {
			t.Fatalf("調整 %d 還沒核准就動了帳：%d", amount, got)
		}
		noRole := e.wantErr(t, operator, gm.Approve{ID: "self", Request: "big"}, gm.ErrForbidden)
		if noRole.Outcome != gm.OutcomeRefused || noRole.Code != "forbidden" {
			t.Errorf("沒有核准角色時自己核准的結果 %+v", noRole)
		}
		self := e.wantErr(t, promoted, gm.Approve{ID: "self2", Request: "big"}, gm.ErrSelfApproval)
		if self.Outcome != gm.OutcomeRefused || self.Code != "self_approval" {
			t.Errorf("換成核准角色之後自己核准的結果 %+v", self)
		}
		if got := e.balance(t, wallet("p1")); got != limit {
			t.Fatalf("自己核准之後動了帳：%d", got)
		}
		if st := e.request(t, "big").State; st != gm.StatePending {
			t.Fatalf("自己核准之後申請變成 %s，要還在等", st)
		}
		ok := e.mustDo(t, approver, gm.Approve{ID: "ok", Request: "big", Note: "已核對活動名單"})
		if ok.Outcome != gm.OutcomeDone || ok.EffectKey != "gm/big" {
			t.Fatalf("核准的結果 %+v", ok)
		}
		if got := e.balance(t, wallet("p1")); got != limit+amount {
			t.Errorf("核准之後玩家 %d，要 %d", got, limit+amount)
		}
		req := e.request(t, "big")
		if req.State != gm.StateApproved || req.Requester != operator.ID || req.DecidedBy != approver.ID {
			t.Errorf("申請 %+v", req)
		}
		e.wantErr(t, approver2, gm.Approve{ID: "again", Request: "big"}, gm.ErrNotPending)
		if got := e.balance(t, wallet("p1")); got != limit+amount {
			t.Errorf("再核准一次動了帳：%d", got)
		}
	}
}

// 原因必填；內容不合規定的指令不寫紀錄、不用掉編號。
func TestAdjustInputIsValidated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bad := []gm.Adjust{
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: ""},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: " \t "},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "補償\x00"},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "\xff"},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: strings.Repeat("a", gm.MaxText+1)},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: strings.Repeat("字", gm.MaxText/3+1)},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "補償\u202e"},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "補\u200b償"},
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "補償\u2028第二行"}, // 行分隔（Zl）：不是控制字元也不是格式字元，在 JSON 與日誌裡會換行
		{ID: "c", Game: game, Player: "p1", Amount: 10, Reason: "補償\u2029第二段"}, // 段落分隔（Zp）
		{ID: "c", Game: game, Player: "p1", Amount: 0, Reason: "補償"},
		{ID: "c", Game: game, Player: "p1", Amount: limit + 1, Reason: "補償"},
		{ID: "c", Game: game, Player: "p1", Amount: -limit - 1, Reason: "補償"},
		{ID: "c", Game: game, Player: "p1", Amount: math.MinInt64, Reason: "補償"},
		{ID: "c", Game: "poker", Player: "p1", Amount: 10, Reason: "補償"},
		{ID: "c", Game: game, Player: "p/1", Amount: 10, Reason: "補償"},
		{ID: "c", Game: game, Player: "", Amount: 10, Reason: "補償"},
		{ID: "", Game: game, Player: "p1", Amount: 10, Reason: "補償"},
		{ID: "c c", Game: game, Player: "p1", Amount: 10, Reason: "補償"},
	}
	for _, c := range bad {
		e.wantErr(t, support, c, gm.ErrInvalid)
	}
	e.wantErr(t, gm.Actor{ID: "", Roles: support.Roles}, adjust("c", "p1", 10), gm.ErrInvalid)
	if n := len(e.records(t)); n != 0 {
		t.Fatalf("不合規定的指令寫了 %d 筆紀錄", n)
	}
	e.mustDo(t, support, adjust("c", "p1", 10)) // 編號沒有被用掉
	e.mustDo(t, support, gm.Adjust{ID: "c2", Game: game, Player: "p1", Amount: 10, Reason: strings.Repeat("a", gm.MaxText)})
	e.mustDo(t, support, gm.Adjust{ID: "c3", Game: game, Player: "p1", Amount: 10, Reason: strings.Repeat("字", gm.MaxText/3)})
}

// 扣到變負被拒：寫意圖與被拒的結果，帳不動。
func TestAdjustCannotOverdraw(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 500)
	r := e.wantErr(t, support, adjust("c1", "p1", -501), gm.ErrInsufficient)
	if r.Outcome != gm.OutcomeRefused || r.Code != "insufficient" {
		t.Errorf("結果 %+v", r)
	}
	if got := e.balance(t, wallet("p1")); got != 500 {
		t.Errorf("玩家 %d，要 500", got)
	}
	if rs := e.records(t); len(rs) != 2 || rs[0].Outcome != gm.OutcomeApplying || rs[1].Code != "insufficient" {
		t.Errorf("稽核紀錄 %+v", rs)
	}
}

// 加到超過帳本上限被拒：寫意圖與被拒的結果，帳不動；同一個編號重送回同一個拒絕。
func TestAdjustCannotExceedLedgerLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	nearCap := int64(gm.MaxLedgerAmount - 5)
	e.grant(t, "p1", nearCap)
	for range 2 {
		r := e.wantErr(t, support, adjust("c1", "p1", 10), gm.ErrBalanceLimit)
		if r.Outcome != gm.OutcomeRefused || r.Code != "balance_limit" {
			t.Errorf("結果 %+v", r)
		}
	}
	if got := e.balance(t, wallet("p1")); got != nearCap {
		t.Errorf("玩家 %d，要 %d", got, nearCap)
	}
	if rs := e.records(t); len(rs) != 2 {
		t.Errorf("稽核紀錄 %d 筆，要意圖與結果 2 筆", len(rs))
	}
}

// 核准時玩家的積分已經不夠扣：申請結束成「套用失敗」，不能再核准。
func TestApprovalFailsWhenBalanceGone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.grant(t, "p1", 5_000)
	e.mustDo(t, operator, adjust("big", "p1", -5_000))
	e.mustDo(t, support, adjust("small", "p1", -threshold))
	e.wantErr(t, approver, gm.Approve{ID: "a1", Request: "big"}, gm.ErrInsufficient)
	if st := e.request(t, "big").State; st != gm.StateFailed {
		t.Fatalf("申請 %s，要套用失敗", st)
	}
	e.wantErr(t, approver2, gm.Approve{ID: "a2", Request: "big"}, gm.ErrNotPending)
	if got := e.balance(t, wallet("p1")); got != 5_000-threshold {
		t.Errorf("玩家 %d", got)
	}
}

// 駁回要寫備註；駁回之後不能核准；提出的人也不能駁回自己的申請（決定的人一律不能是提出的人）。
func TestReject(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, adjust("r1", "p1", 2*threshold))
	e.wantErr(t, approver, gm.Reject{ID: "x", Request: "r1", Note: " "}, gm.ErrInvalid)
	e.mustDo(t, approver, gm.Reject{ID: "x", Request: "r1", Note: "沒有對應的活動"})
	req := e.request(t, "r1")
	if req.State != gm.StateRejected || req.Note != "沒有對應的活動" || req.DecidedBy != approver.ID {
		t.Errorf("申請 %+v", req)
	}
	e.wantErr(t, approver2, gm.Approve{ID: "y", Request: "r1"}, gm.ErrNotPending)
	e.wantErr(t, approver, gm.Approve{ID: "z", Request: "nope"}, gm.ErrNoRequest)
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("駁回的申請動了帳：%d", got)
	}
	e.mustDo(t, operator, adjust("r2", "p1", 2*threshold))
	e.wantErr(t, promoted, gm.Reject{ID: "w", Request: "r2", Note: "填錯金額"}, gm.ErrSelfApproval)
	if st := e.request(t, "r2").State; st != gm.StatePending {
		t.Errorf("提出的人駁回自己的申請之後 %s，要還在等", st)
	}
}

// 申請過了有效期限：列出時顯示過期；之後才來核准被拒，並記下過期。
func TestRequestExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, adjust("r1", "p1", 2*threshold))
	e.clock.advance(ttl - 1)
	if st := e.request(t, "r1").State; st != gm.StatePending {
		t.Fatalf("期限前 %s", st)
	}
	e.clock.advance(1)
	if st := e.request(t, "r1").State; st != gm.StateExpired {
		t.Fatalf("到期時 %s，要過期", st)
	}
	e.wantErr(t, approver, gm.Approve{ID: "a1", Request: "r1"}, gm.ErrExpired)
	e.wantErr(t, approver, gm.Approve{ID: "a2", Request: "r1"}, gm.ErrNotPending)
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("過期的申請動了帳：%d", got)
	}
}

// 權限表不允許的寫入被拒，也寫紀錄；帳不動。
func TestForbiddenWritesAreRecorded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, adjust("r1", "p1", 2*threshold))
	cases := []struct {
		who gm.Actor
		cmd gm.Command
	}{
		{viewer, adjust("v1", "p1", 10)},
		{approver, adjust("v2", "p1", 10)},
		{support, gm.Approve{ID: "v3", Request: "r1"}},
		{operator2, gm.Approve{ID: "v4", Request: "r1"}},
		{support, gm.Reject{ID: "v5", Request: "r1", Note: "不行"}},
	}
	for _, c := range cases {
		r := e.wantErr(t, c.who, c.cmd, gm.ErrForbidden)
		if r.Outcome != gm.OutcomeRefused || r.Code != "forbidden" {
			t.Errorf("%s：結果 %+v", c.who.ID, r)
		}
	}
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("被拒的寫入動了帳：%d", got)
	}
	if st := e.request(t, "r1").State; st != gm.StatePending {
		t.Errorf("被拒的決定改了申請：%s", st)
	}
	if n := len(e.records(t)); n != 1+len(cases) {
		t.Errorf("稽核紀錄 %d 筆，要 %d 筆", n, 1+len(cases))
	}
}

// 關閉寫入時（正式環境），有權限的角色寫入也被拒，帳不動。
func TestWritesDisabled(t *testing.T) {
	t.Parallel()
	p := policy()
	p.Writes = false
	e := newEnvWith(t, p, nil)
	e.wantErr(t, support, adjust("c1", "p1", 10), gm.ErrWritesDisabled)
	e.wantErr(t, operator, adjust("c2", "p1", 2*threshold), gm.ErrWritesDisabled)
	e.wantErr(t, approver, gm.Approve{ID: "c3", Request: "c2"}, gm.ErrWritesDisabled)
	e.wantErr(t, approver, gm.Reject{ID: "c4", Request: "c2", Note: "不行"}, gm.ErrWritesDisabled)
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("關閉寫入時動了帳：%d", got)
	}
}

// 規定不合理、連接埠沒接齊時建不起來。先確認原樣建得起來，拒絕才不是因為別的原因。
func TestNewRejectsBadPolicy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	deps := func() gm.Deps { return gm.Deps{Ledgers: e.deps(), Audit: e.audit, DemoAudit: e.demo, Clock: e.clock} }
	if _, err := gm.New(policy(), deps()); err != nil {
		t.Fatalf("原樣的規定建不起來：%v", err)
	}
	badPolicy := []func(*gm.Policy){
		func(p *gm.Policy) { p.Games = []gm.GameID{"a/b"} },
		func(p *gm.Policy) { p.Games = append(p.Games, "poker") }, // 沒有接帳本的遊戲
		func(p *gm.Policy) { p.AdjustThreshold = -1 },
		func(p *gm.Policy) { p.AdjustLimit = p.AdjustThreshold },
		func(p *gm.Policy) { p.AdjustLimit = gm.MaxAdjustLimit + 1 },
		func(p *gm.Policy) { p.RequestTTL = 0 },
		func(p *gm.Policy) { p.AdjustWindow = 0 },
	}
	for i, mutate := range badPolicy {
		p := policy()
		mutate(&p)
		if _, err := gm.New(p, deps()); !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("第 %d 個不合理的規定：%v，要 ErrInvalid", i, err)
		}
	}
	badDeps := map[string]func(*gm.Deps){
		"少一款遊戲的帳": func(d *gm.Deps) { delete(d.Ledgers, "slots") },
		"帳是 nil":  func(d *gm.Deps) { d.Ledgers[game] = nil },
		"沒有稽核紀錄":  func(d *gm.Deps) { d.Audit = nil },
		"沒有時鐘":    func(d *gm.Deps) { d.Clock = nil },
	}
	for name, mutate := range badDeps {
		d := deps()
		mutate(&d)
		if _, err := gm.New(policy(), d); !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("%s：%v，要 ErrInvalid", name, err)
		}
	}
}

// 遊戲清單可以是空的（驗收 g-gm-split-modes SM4）：只正式的一份還沒接上任何遊戲時就是這樣（正式站在 ADR-0007 C2 之前）。
// 建得起來，問任何一款都當成不認得，不會落到別的帳本。
func TestNewWithNoGames(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p := policy()
	p.Games = nil
	s, err := gm.New(p, gm.Deps{Audit: e.audit, DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatalf("沒有遊戲的規定建不起來：%v", err)
	}
	if _, err := s.Player(t.Context(), operator, game, "p1"); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("沒有遊戲時查 %s：%v，要 ErrInvalid（不認得的遊戲）", game, err)
	}
	if _, err := gm.New(p, gm.Deps{Ledgers: e.deps(), Audit: e.audit, DemoAudit: e.demo, Clock: e.clock}); err != nil {
		t.Errorf("清單外多給的帳本照舊不用：%v", err)
	}
}

// 每款遊戲的調整記在自己的帳上。
func TestAdjustGoesToThatGamesLedger(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, support, gm.Adjust{ID: "s1", Game: "slots", Player: "p1", Amount: 30, Reason: "老虎機補償"})
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("老虎機的調整記到了百家樂的帳：%d", got)
	}
	got, err := e.ledgers["slots"].Balance(t.Context(), wallet("p1"))
	if err != nil || got != 30 {
		t.Errorf("老虎機的帳 = %d, %v，要 30", got, err)
	}
}

// 職責分離是角色設定的性質：同時能提出與能決定的角色組合，任何讀寫都當成內容不合規定，不寫紀錄、不用掉編號。
func TestConflictingRolesAreRejected(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, adjust("big", "p1", 2*threshold))
	for _, c := range []gm.Command{adjust("c", "p1", 10), gm.Approve{ID: "c", Request: "big"}} {
		e.wantErr(t, dual, c, gm.ErrInvalid)
	}
	if _, err := e.svc.Requests(t.Context(), dual); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("衝突的角色列申請：%v，要 ErrInvalid", err)
	}
	if n := len(e.records(t)); n != 1 {
		t.Errorf("稽核紀錄 %d 筆，要 1 筆（只有營運提出的那一筆）", n)
	}
	if st := e.request(t, "big").State; st != gm.StatePending {
		t.Errorf("申請 %s，要還在等", st)
	}
	e.mustDo(t, support, adjust("c", "p1", 10)) // 編號沒有被用掉
}

// 驗收 G2、G3：門檻是累計的，拆單繞不過。同一個 GM 帳號對同一位玩家、同一款遊戲，window 內直接生效的調整（取絕對值）合計
// 不能超過門檻，超過的那一筆成為申請。沒有生效的（被拒、還在等）與另一個人核准生效的不算進提出人的額度。
func TestThresholdIsCumulative(t *testing.T) {
	t.Parallel()
	t.Run("拆成 N 筆，合計超過門檻的第 N 筆成為申請", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		piece := threshold / 4
		n := int(threshold/piece) + 1
		for i := range n {
			r := e.mustDo(t, support, adjust(fmt.Sprintf("c%d", i), "p1", piece))
			want := gm.OutcomeDone
			if i == n-1 {
				want = gm.OutcomePending
			}
			if r.Outcome != want {
				t.Fatalf("第 %d 筆（累計 %d）：%s，要 %s", i+1, int64(i+1)*piece, r.Outcome, want)
			}
		}
		if got := e.balance(t, wallet("p1")); got != threshold {
			t.Errorf("玩家 %d，要 %d（第 %d 筆還在等核准）", got, threshold, n)
		}
	})
	t.Run("正負不能互抵", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.mustDo(t, support, adjust("plus", "p1", threshold*3/5))
		if r := e.mustDo(t, support, adjust("minus", "p1", -threshold*3/5)); r.Outcome != gm.OutcomePending {
			t.Errorf("加了又扣，累計 %d：%s，要成為申請", threshold*6/5, r.Outcome)
		}
	})
	t.Run("帳號、玩家、遊戲各自累計", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.mustDo(t, support, adjust("full", "p1", threshold))
		for name, c := range map[string]struct {
			who gm.Actor
			cmd gm.Adjust
		}{
			"另一位玩家": {support, adjust("p2", "p2", threshold)},
			"另一款遊戲": {support, gm.Adjust{ID: "slots", Game: "slots", Player: "p1", Amount: threshold, Reason: "補償"}},
			"另一個帳號": {operator, adjust("op", "p1", threshold)},
		} {
			if r := e.mustDo(t, c.who, c.cmd); r.Outcome != gm.OutcomeDone {
				t.Errorf("%s：%s，要直接生效", name, r.Outcome)
			}
		}
		if r := e.mustDo(t, support, adjust("more", "p1", 1)); r.Outcome != gm.OutcomePending {
			t.Errorf("同一個帳號、玩家、遊戲再加 1：%s，要成為申請", r.Outcome)
		}
	})
	t.Run("過了時間範圍，額度回來", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.mustDo(t, support, adjust("full", "p1", threshold))
		e.clock.advance(window - time.Microsecond)
		if r := e.mustDo(t, support, adjust("early", "p1", 1)); r.Outcome != gm.OutcomePending {
			t.Errorf("差一微秒滿 %s：%s，要成為申請", window, r.Outcome)
		}
		e.clock.advance(time.Microsecond)
		if r := e.mustDo(t, support, adjust("later", "p1", threshold)); r.Outcome != gm.OutcomeDone {
			t.Errorf("滿 %s：%s，要直接生效", window, r.Outcome)
		}
	})
	t.Run("沒有生效的不算", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.wantErr(t, support, adjust("overdraw", "p1", -threshold), gm.ErrInsufficient)
		e.mustDo(t, support, adjust("pending", "p1", 2*threshold))
		if r := e.mustDo(t, support, adjust("full", "p1", threshold)); r.Outcome != gm.OutcomeDone {
			t.Errorf("前面一筆被拒、一筆還在等：%s，要直接生效", r.Outcome)
		}
	})
	t.Run("另一個人核准生效的不算", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.mustDo(t, support, adjust("big", "p1", 2*threshold))
		e.mustDo(t, approver, gm.Approve{ID: "ok", Request: "big"})
		if r := e.mustDo(t, support, adjust("full", "p1", threshold)); r.Outcome != gm.OutcomeDone {
			t.Errorf("核准過的申請不該佔提出人的額度：%s", r.Outcome)
		}
	})
}
