package gm_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// 搶記憶體（ADR-0005 決策 11）：沒有跨局積分、只接局紀錄查詢。
const rush gm.GameID = "memory-rush"

// fakeMatches 是假的局紀錄連接埠：記下每次被問時稽核紀錄裡已經有幾筆查詢（驗「先寫再查」）。
type fakeMatches struct {
	mu      sync.Mutex
	audit   gm.Audit
	calls   []string
	lookups []int // 每次被問時，稽核紀錄裡 match.view 的筆數
	err     error
	page    gm.MatchPage
	detail  gm.MatchDetail
}

func (f *fakeMatches) seen(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rs, _ := f.audit.List(ctx, gm.Filter{})
	n := 0
	for _, r := range rs {
		if r.Action == gm.ActionViewMatches {
			n++
		}
	}
	f.calls, f.lookups = append(f.calls, call), append(f.lookups, n)
}

func (f *fakeMatches) Matches(ctx context.Context, p gm.PlayerID, r gm.MatchRange) (gm.MatchPage, error) {
	f.seen(ctx, "matches "+string(p)+" "+r.From+" "+r.To+" "+r.Before)
	return f.page, f.err
}

func (f *fakeMatches) Match(ctx context.Context, p gm.PlayerID, m gm.MatchID) (gm.MatchDetail, error) {
	f.seen(ctx, "match "+string(p)+" "+string(m))
	return f.detail, f.err
}

func (f *fakeMatches) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// lookupPolicy：搶記憶體沒有帳本、示範身分不能動。
func lookupPolicy() gm.Policy {
	p := policy()
	p.Games = append(p.Games, rush)
	p.NoPoints = []gm.GameID{rush}
	p.NoDemo = []gm.GameID{rush}
	return p
}

type lookupEnv struct {
	svc     *gm.Service
	audit   *memstore.Audit // 正式帳號的
	demo    *memstore.Audit // 示範身分的
	matches *fakeMatches
}

// newLookupEnv：百家樂與老虎機照舊有帳本；搶記憶體沒有帳本（NoPoints）、接上局紀錄，示範身分不能動（NoDemo）。
func newLookupEnv(t *testing.T, wrap func(gm.Audit) gm.Audit) *lookupEnv {
	t.Helper()
	e := &lookupEnv{audit: memstore.NewAudit(), demo: memstore.NewAudit()}
	var a gm.Audit = e.audit
	if wrap != nil {
		a = wrap(a)
	}
	e.matches = &fakeMatches{audit: e.audit}
	svc, err := gm.New(lookupPolicy(), gm.Deps{
		Ledgers: map[gm.GameID]gm.Ledger{game: memstore.NewLedger(), "slots": memstore.NewLedger()},
		Matches: map[gm.GameID]gm.MatchRecords{rush: e.matches},
		Audit:   a, DemoAudit: e.demo, Clock: &fakeClock{now: time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatalf("建服務：%v", err)
	}
	e.svc = svc
	return e
}

func (e *lookupEnv) lookups(t *testing.T) []gm.Record {
	t.Helper()
	var out []gm.Record
	for _, r := range e.records(t) {
		if r.Action == gm.ActionViewMatches {
			out = append(out, r)
		}
	}
	return out
}

const playerP gm.PlayerID = "0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f"

func listQuery() gm.MatchQuery {
	return gm.MatchQuery{Game: rush, Player: playerP, Reason: "客訴 #123：說第三局分數不對", From: "2026-12-10", To: "2026-12-16"}
}

func detailQuery() gm.MatchQuery {
	return gm.MatchQuery{Game: rush, Player: playerP, Reason: "客訴 #123", Match: "6f1e2d3c-4b5a-4968-8776-655443322110"}
}

// 驗收 ML6：每次查詢先寫一筆稽核紀錄再問遊戲；紀錄帶遊戲、玩家、範圍或局號、原因，結果不進稽核。
func TestLookupWritesAuditBeforeAsking(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	e.matches.page = gm.MatchPage{Matches: []gm.MatchSummary{{Match: "m1", Score: 42}}, Next: "c1"}
	page, err := e.svc.Matches(t.Context(), support, listQuery())
	if err != nil || len(page.Matches) != 1 || page.Next != "c1" {
		t.Fatalf("查清單：%+v、%v", page, err)
	}
	if _, err := e.svc.Match(t.Context(), operator, detailQuery()); err != nil {
		t.Fatalf("查明細：%v", err)
	}
	if got := e.matches.lookups; len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("問遊戲時稽核紀錄裡的查詢筆數：%v，要 [1 2]（先寫再查）", got)
	}
	rs := e.lookups(t)
	if len(rs) != 2 {
		t.Fatalf("查詢紀錄 %d 筆，要 2", len(rs))
	}
	list, one := rs[0], rs[1]
	q := listQuery()
	if list.Actor != support.ID || list.Outcome != gm.OutcomeDone || list.Input.Game != rush || list.Input.Player != playerP ||
		list.Input.Reason != q.Reason || list.Input.From != q.From || list.Input.To != q.To || list.Input.Match != "" || list.Input.Amount != 0 {
		t.Errorf("清單的紀錄：%+v", list)
	}
	if one.Actor != operator.ID || one.Input.Match != detailQuery().Match || one.Input.From != "" || one.Input.To != "" {
		t.Errorf("明細的紀錄：%+v", one)
	}
	if list.Command == "" || list.Command == one.Command || !gm.ValidID(string(list.Command)) {
		t.Errorf("查詢的編號由服務產生、每次不同、合格式：%q、%q", list.Command, one.Command)
	}
	if err := gm.VerifyChain(e.records(t)); err != nil {
		t.Errorf("查詢紀錄接在同一條稽核鏈上：%v", err)
	}
	if want := []string{"matches " + string(playerP) + " 2026-12-10 2026-12-16 ", "match " + string(playerP) + " " + string(detailQuery().Match)}; strings.Join(e.matches.calls, "|") != strings.Join(want, "|") {
		t.Errorf("問遊戲的內容：%q，要 %q", e.matches.calls, want)
	}
}

func (e *lookupEnv) records(t *testing.T) []gm.Record {
	t.Helper()
	return slices.Concat(listAll(t, e.audit), listAll(t, e.demo))
}

// 驗收 ML5：只有客服與營運能查；檢視、核准被拒，不寫紀錄、不問遊戲。
func TestLookupFollowsTheMatrix(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		who gm.Actor
		ok  bool
	}{{viewer, false}, {support, true}, {operator, true}, {approver, false}} {
		e := newLookupEnv(t, nil)
		_, err := e.svc.Matches(t.Context(), c.who, listQuery())
		switch {
		case c.ok && err != nil:
			t.Errorf("%s 查局紀錄：%v", c.who.ID, err)
		case !c.ok && !errors.Is(err, gm.ErrForbidden):
			t.Errorf("%s 查局紀錄：要 ErrForbidden，得到 %v", c.who.ID, err)
		case !c.ok && (len(e.lookups(t)) != 0 || e.matches.count() != 0):
			t.Errorf("%s 被拒：不寫紀錄、不問遊戲（紀錄 %d 筆、問了 %d 次）", c.who.ID, len(e.lookups(t)), e.matches.count())
		}
	}
}

// 驗收 ML5、審查 (1)：示範身分查不到接上遊戲的局紀錄（NoDemo），不寫紀錄、不問遊戲。
func TestLookupBlocksDemoActors(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	for _, who := range []gm.Actor{{ID: "demo-support", Roles: []gm.Role{gm.RoleSupport}, Demo: true}, {ID: "demo-operator", Roles: []gm.Role{gm.RoleOperator}, Demo: true}} {
		if _, err := e.svc.Matches(t.Context(), who, listQuery()); !errors.Is(err, gm.ErrDemoGame) {
			t.Errorf("%s 查清單：要 ErrDemoGame，得到 %v", who.ID, err)
		}
		if _, err := e.svc.Match(t.Context(), who, detailQuery()); !errors.Is(err, gm.ErrDemoGame) {
			t.Errorf("%s 查明細：要 ErrDemoGame，得到 %v", who.ID, err)
		}
	}
	if len(e.lookups(t)) != 0 || e.matches.count() != 0 {
		t.Errorf("示範身分被擋：紀錄 %d 筆、問了遊戲 %d 次，都要 0", len(e.lookups(t)), e.matches.count())
	}
}

// 驗收 ML6：內容不合規定（原因、範圍、游標、局號、玩家）回 ErrInvalid，不寫紀錄、不問遊戲。
func TestLookupRejectsBadQueries(t *testing.T) {
	t.Parallel()
	list := func(f func(*gm.MatchQuery)) gm.MatchQuery { q := listQuery(); f(&q); return q }
	one := func(f func(*gm.MatchQuery)) gm.MatchQuery { q := detailQuery(); f(&q); return q }
	lists := map[string]gm.MatchQuery{
		"沒有原因":        list(func(q *gm.MatchQuery) { q.Reason = "  " }),
		"原因有控制字元":     list(func(q *gm.MatchQuery) { q.Reason = "a\x00b" }),
		"原因太長":        list(func(q *gm.MatchQuery) { q.Reason = strings.Repeat("字", 200) }),
		"玩家不合格式":      list(func(q *gm.MatchQuery) { q.Player = "a b" }),
		"不認得的遊戲":      list(func(q *gm.MatchQuery) { q.Game = "nope" }),
		"只給起日":        list(func(q *gm.MatchQuery) { q.To = "" }),
		"只給訖日":        list(func(q *gm.MatchQuery) { q.From = "" }),
		"起日晚於訖日":      list(func(q *gm.MatchQuery) { q.From, q.To = "2026-12-16", "2026-12-15" }),
		"含頭尾超過 7 天":   list(func(q *gm.MatchQuery) { q.From, q.To = "2026-12-09", "2026-12-16" }),
		"日期格式不對":      list(func(q *gm.MatchQuery) { q.From = "2026/12/10" }),
		"日期不存在":       list(func(q *gm.MatchQuery) { q.From, q.To = "2026-02-30", "2026-03-01" }),
		"訖日晚於今天（台北）":  list(func(q *gm.MatchQuery) { q.From, q.To = "2026-12-14", "2026-12-17" }),
		"起日早於 90 天前":  list(func(q *gm.MatchQuery) { q.From, q.To = "2026-09-16", "2026-09-20" }),
		"游標有不收的字元":    list(func(q *gm.MatchQuery) { q.Before = "a/b" }),
		"游標太長":        list(func(q *gm.MatchQuery) { q.Before = strings.Repeat("a", 129) }),
		"清單帶了局號":      list(func(q *gm.MatchQuery) { q.Match = "m1" }),
		"明細的局號不合格式":   one(func(q *gm.MatchQuery) { q.Match = "a b" }),
		"明細帶了範圍":      one(func(q *gm.MatchQuery) { q.From, q.To = "2026-12-10", "2026-12-16" }),
		"明細帶了游標":      one(func(q *gm.MatchQuery) { q.Before = "c1" }),
		"明細沒有局號（走清單）": one(func(q *gm.MatchQuery) { q.Match = "" }),
	}
	e := newLookupEnv(t, nil)
	for name, q := range lists {
		var err error
		if strings.HasPrefix(name, "明細") {
			_, err = e.svc.Match(t.Context(), support, q)
		} else {
			_, err = e.svc.Matches(t.Context(), support, q)
		}
		if !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("%s：要 ErrInvalid，得到 %v", name, err)
		}
	}
	if len(e.lookups(t)) != 0 || e.matches.count() != 0 {
		t.Errorf("內容不合規定：紀錄 %d 筆、問了遊戲 %d 次，都要 0", len(e.lookups(t)), e.matches.count())
	}
	// 兩個日期都不給是遊戲的預設範圍（最近 7 天）；剛好 7 天可以
	for name, q := range map[string]gm.MatchQuery{
		"不給日期":     list(func(q *gm.MatchQuery) { q.From, q.To = "", "" }),
		"剛好 7 天":   listQuery(),
		"同一天":      list(func(q *gm.MatchQuery) { q.From = q.To }),
		"剛好 90 天前": list(func(q *gm.MatchQuery) { q.From, q.To = "2026-09-17", "2026-09-20" }),
		"帶游標":      list(func(q *gm.MatchQuery) { q.Before = "1765843200123-6f1e2d3c" }),
	} {
		if _, err := e.svc.Matches(t.Context(), support, q); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}
}

// 沒有接上局紀錄的遊戲（沒有轉接器，例如正式站、或百家樂這種只有帳本的）回 ErrNoLookup，不寫紀錄。
func TestLookupNeedsAConnectedGame(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	q := listQuery()
	q.Game = game
	if _, err := e.svc.Matches(t.Context(), support, q); !errors.Is(err, gm.ErrNoLookup) {
		t.Fatalf("查百家樂的局紀錄：要 ErrNoLookup，得到 %v", err)
	}
	if len(e.lookups(t)) != 0 {
		t.Errorf("沒接上：不寫紀錄，得到 %d 筆", len(e.lookups(t)))
	}
}

// 驗收 ML6：稽核紀錄寫不進去（例如滿了）就不查。
func TestLookupWithoutAuditDoesNotAsk(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, func(a gm.Audit) gm.Audit { return failingAudit{a} })
	if _, err := e.svc.Matches(t.Context(), support, listQuery()); !errors.Is(err, gm.ErrStoreFull) {
		t.Fatalf("稽核滿了：要 ErrStoreFull，得到 %v", err)
	}
	if e.matches.count() != 0 {
		t.Errorf("稽核寫不進去還問了遊戲 %d 次", e.matches.count())
	}
}

// failingAudit 讀照舊、附加一律回 ErrStoreFull。
type failingAudit struct{ gm.Audit }

func (failingAudit) Append(context.Context, gm.Record) (gm.Record, error) {
	return gm.Record{}, gm.ErrStoreFull
}

// 稽核紀錄留過重新啟動：新啟動的服務（換版時也可能兩份同時）在同一刻查，編號不會和之前的撞。
func TestLookupIDsSurviveRestart(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	for i := range 3 {
		svc, err := gm.New(lookupPolicy(), gm.Deps{
			Ledgers: map[gm.GameID]gm.Ledger{game: memstore.NewLedger(), "slots": memstore.NewLedger()},
			Matches: map[gm.GameID]gm.MatchRecords{rush: e.matches},
			Audit:   e.audit, DemoAudit: e.demo, Clock: &fakeClock{now: time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Match(t.Context(), support, detailQuery()); err != nil {
			t.Errorf("第 %d 次啟動之後查：%v", i+1, err)
		}
	}
}

// 驗收 ML6：遊戲那邊失敗或逾時，紀錄照樣留著，錯誤原樣往上傳。
func TestLookupFailureKeepsTheRecord(t *testing.T) {
	t.Parallel()
	for _, want := range []error{gm.ErrMatchNotFound, gm.ErrMatchesBusy, gm.ErrInvalid, context.DeadlineExceeded} {
		e := newLookupEnv(t, nil)
		e.matches.err = want
		if _, err := e.svc.Match(t.Context(), support, detailQuery()); !errors.Is(err, want) {
			t.Errorf("遊戲回 %v：服務回 %v", want, err)
		}
		if n := len(e.lookups(t)); n != 1 {
			t.Errorf("遊戲回 %v：紀錄要留 1 筆，得到 %d", want, n)
		}
	}
}

// 查詢紀錄不是調整：不出現在玩家的調整、申請與懸著的意圖裡，也不吃調整的額度。
func TestLookupRecordsAreNotAdjustments(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	q := listQuery()
	for range 3 {
		if _, err := e.svc.Matches(t.Context(), support, q); err != nil {
			t.Fatal(err)
		}
	}
	if rs, err := e.svc.Requests(t.Context(), approver); err != nil || len(rs) != 0 {
		t.Errorf("申請：%v、%v", rs, err)
	}
	if rs, err := e.svc.Dangling(t.Context(), operator); err != nil || len(rs) != 0 {
		t.Errorf("懸著的意圖：%v、%v", rs, err)
	}
	v, err := e.svc.Player(t.Context(), support, rush, playerP)
	if err != nil || len(v.Adjustments) != 0 || !v.NoPoints {
		t.Errorf("查搶記憶體的玩家：%+v、%v，要沒有積分、沒有調整", v, err)
	}
}

// 驗收 ML3：沒有積分的遊戲，調整一律拒絕（not_adjustable），照常寫一筆被拒的稽核紀錄；示範身分也是這個原因。
func TestAdjustNoPointsGameIsRefused(t *testing.T) {
	t.Parallel()
	e := newLookupEnv(t, nil)
	demo := gm.Actor{ID: "demo-support", Roles: []gm.Role{gm.RoleSupport}, Demo: true}
	for i, who := range []gm.Actor{support, operator, demo} {
		id := gm.CommandID("na-" + string(rune('a'+i)))
		r, err := e.svc.Do(t.Context(), who, gm.Adjust{ID: id, Game: rush, Player: playerP, Amount: 100, Reason: "補償"})
		if !errors.Is(err, gm.ErrNotAdjustable) || r.Outcome != gm.OutcomeRefused || r.Code != "not_adjustable" {
			t.Errorf("%s 調整搶記憶體：%+v、%v，要被拒、代碼 not_adjustable", who.ID, r, err)
		}
		again, err := e.svc.Do(t.Context(), who, gm.Adjust{ID: id, Game: rush, Player: playerP, Amount: 100, Reason: "補償"})
		if !errors.Is(err, gm.ErrNotAdjustable) || !again.Replay {
			t.Errorf("%s 同一個編號重送：%+v、%v，要回同一個拒絕", who.ID, again, err)
		}
	}
	if n := len(e.records(t)); n != 3 {
		t.Errorf("稽核紀錄 %d 筆，要 3 筆被拒", n)
	}
}

// 驗收 ML2、ML3：服務的規定要自洽，否則起不來：沒有積分的遊戲不給帳本、有積分的一定要有帳本，
// 局紀錄只給認得的遊戲，而且那一款一定在 NoDemo（示範身分查不到真人的局紀錄，審查 (1)）。
func TestNewChecksLookupPolicy(t *testing.T) {
	t.Parallel()
	ok := func() (gm.Policy, gm.Deps) {
		p := policy()
		p.Games = append(p.Games, rush)
		p.NoPoints, p.NoDemo = []gm.GameID{rush}, []gm.GameID{rush}
		return p, gm.Deps{
			Ledgers: map[gm.GameID]gm.Ledger{game: memstore.NewLedger(), "slots": memstore.NewLedger()},
			Matches: map[gm.GameID]gm.MatchRecords{rush: &fakeMatches{}},
			Audit:   memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: &fakeClock{},
		}
	}
	if p, d := ok(); func() error { _, err := gm.New(p, d); return err }() != nil {
		t.Fatal("自洽的規定建不起來")
	}
	cases := map[string]func(*gm.Policy, *gm.Deps){
		"沒有積分的遊戲給了帳本":     func(_ *gm.Policy, d *gm.Deps) { d.Ledgers[rush] = memstore.NewLedger() },
		"有積分的遊戲沒有帳本":      func(_ *gm.Policy, d *gm.Deps) { delete(d.Ledgers, "slots") },
		"沒有積分的遊戲不在清單上":    func(p *gm.Policy, _ *gm.Deps) { p.NoPoints = append(p.NoPoints, "nope") },
		"局紀錄給了不在清單上的遊戲":   func(_ *gm.Policy, d *gm.Deps) { d.Matches["nope"] = &fakeMatches{} },
		"局紀錄的遊戲不在 NoDemo": func(p *gm.Policy, _ *gm.Deps) { p.NoDemo = nil },
		"局紀錄是 nil":        func(_ *gm.Policy, d *gm.Deps) { d.Matches[rush] = nil },
	}
	for name, mutate := range cases {
		p, d := ok()
		mutate(&p, &d)
		if _, err := gm.New(p, d); !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("%s：要 ErrInvalid，得到 %v", name, err)
		}
	}
}

// 驗收 ML6：輸入的新欄位只在有值時才進雜湊，改之前寫下的紀錄雜湊不變。向量是加欄位之前的程式算的（chain 的兩筆）。
func TestOldRecordHashesUnchanged(t *testing.T) {
	t.Parallel()
	want := []string{
		"8c420e774b24e7be6c25bfa39a027281838f82b2ca3ba1cf9a9491751d4c4bfa",
		"db8bcda5764ccafbfcf25ce6b081fb49131e3a3f311e46962b3c18f4883da5b1",
	}
	for i, r := range chain(2) {
		if r.Hash != want[i] {
			t.Errorf("第 %d 筆的雜湊 %s，改之前是 %s", r.Seq, r.Hash, want[i])
		}
	}
}

// 查詢的欄位各自帶名稱進雜湊：同一個值放在不同欄位，雜湊不同。
func TestLookupFieldsAreTagged(t *testing.T) {
	t.Parallel()
	base := chain(1)[0]
	seen := map[string]string{}
	for name, in := range map[string]gm.Input{
		"from":   {From: "2026-12-10"},
		"to":     {To: "2026-12-10"},
		"before": {Before: "2026-12-10"},
		"match":  {Match: "2026-12-10"},
	} {
		r := base
		r.Input = in
		h := gm.Chain(r.Prev, r).Hash
		if other, dup := seen[h]; dup {
			t.Errorf("%s 和 %s 放同一個值，雜湊相同", name, other)
		}
		seen[h] = name
	}
}
