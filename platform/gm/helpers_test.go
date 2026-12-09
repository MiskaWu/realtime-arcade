package gm_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

const (
	game      gm.GameID = "baccarat"
	threshold int64     = 1_000
	limit     int64     = 100_000
	ttl                 = time.Hour
	window              = 2 * time.Hour // 累計門檻的時間範圍
)

// 測試用的帳號：每個角色兩個。promoted 是 operator-1 後來改成核准角色（同一個帳號）；dual 是讀設定時就該被拒的組合。
var (
	viewer    = gm.Actor{ID: "viewer-1", Roles: []gm.Role{gm.RoleViewer}}
	support   = gm.Actor{ID: "support-1", Roles: []gm.Role{gm.RoleSupport}}
	operator  = gm.Actor{ID: "operator-1", Roles: []gm.Role{gm.RoleOperator}}
	operator2 = gm.Actor{ID: "operator-2", Roles: []gm.Role{gm.RoleOperator}}
	approver  = gm.Actor{ID: "approver-1", Roles: []gm.Role{gm.RoleApprover}}
	approver2 = gm.Actor{ID: "approver-2", Roles: []gm.Role{gm.RoleApprover}}
	promoted  = gm.Actor{ID: operator.ID, Roles: []gm.Role{gm.RoleApprover}}
	dual      = gm.Actor{ID: "dual-1", Roles: []gm.Role{gm.RoleOperator, gm.RoleApprover}}
)

// fakeClock 是可以手動往前撥的時鐘。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// env 是一套接好替身的服務。
type env struct {
	svc     *gm.Service
	ledger  *memstore.Ledger // 百家樂（game）的帳
	ledgers map[gm.GameID]*memstore.Ledger
	rounds  map[gm.GameID]*memstore.Rounds
	audit   *memstore.Audit
	clock   *fakeClock
}

func policy() gm.Policy {
	return gm.Policy{Games: []gm.GameID{game, "slots"}, AdjustThreshold: threshold, AdjustWindow: window, AdjustLimit: limit, RequestTTL: ttl, Writes: true}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, policy(), nil)
}

// newEnvWith 用指定的規定建服務；wrap 不是 nil 時用它包住稽核紀錄（注入故障用）。
func newEnvWith(t *testing.T, p gm.Policy, wrap func(gm.Audit) gm.Audit) *env {
	t.Helper()
	books := map[gm.GameID]*memstore.Ledger{game: memstore.NewLedger(), "slots": memstore.NewLedger()}
	played := map[gm.GameID]*memstore.Rounds{game: memstore.NewRounds(), "slots": memstore.NewRounds()}
	e := &env{ledger: books[game], ledgers: books, rounds: played, audit: memstore.NewAudit(), clock: &fakeClock{now: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}}
	var a gm.Audit = e.audit
	if wrap != nil {
		a = wrap(a)
	}
	svc, err := gm.New(p, gm.Deps{Ledgers: e.deps(), Rounds: e.roundDeps(), Audit: a, Clock: e.clock})
	if err != nil {
		t.Fatalf("建服務：%v", err)
	}
	e.svc = svc
	return e
}

func (e *env) grant(t *testing.T, p gm.PlayerID, amount int64) {
	t.Helper()
	if err := e.ledger.Grant(t.Context(), p, amount); err != nil {
		t.Fatalf("發積分：%v", err)
	}
}

func (e *env) balance(t *testing.T, a gm.Account) int64 {
	t.Helper()
	v, err := e.ledger.Balance(t.Context(), a)
	if err != nil {
		t.Fatalf("查餘額：%v", err)
	}
	return v
}

func (e *env) records(t *testing.T) []gm.Record {
	t.Helper()
	rs, err := e.audit.List(t.Context(), gm.Filter{})
	if err != nil {
		t.Fatalf("讀稽核紀錄：%v", err)
	}
	return rs
}

func (e *env) do(t *testing.T, a gm.Actor, c gm.Command) (gm.Result, error) {
	t.Helper()
	return e.svc.Do(t.Context(), a, c)
}

// mustDo 執行並要求沒有錯誤。
func (e *env) mustDo(t *testing.T, a gm.Actor, c gm.Command) gm.Result {
	t.Helper()
	r, err := e.do(t, a, c)
	if err != nil {
		t.Fatalf("%s 執行 %+v：%v", a.ID, c, err)
	}
	return r
}

// wantErr 執行並要求回指定的錯誤。
func (e *env) wantErr(t *testing.T, a gm.Actor, c gm.Command, want error) gm.Result {
	t.Helper()
	r, err := e.do(t, a, c)
	if !errors.Is(err, want) {
		t.Fatalf("%s 執行 %+v：錯誤 %v，要 %v", a.ID, c, err, want)
	}
	return r
}

func (e *env) request(t *testing.T, id gm.RequestID) gm.Request {
	t.Helper()
	rs, err := e.svc.Requests(t.Context(), approver)
	if err != nil {
		t.Fatalf("列申請：%v", err)
	}
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("找不到申請 %s", id)
	return gm.Request{}
}

func adjust(id string, p gm.PlayerID, amount int64) gm.Adjust {
	return gm.Adjust{ID: gm.CommandID(id), Game: game, Player: p, Amount: amount, Reason: "活動補償"}
}

// deps 是接給服務的各款遊戲的帳。
func (e *env) deps() map[gm.GameID]gm.Ledger {
	out := make(map[gm.GameID]gm.Ledger, len(e.ledgers))
	for g, l := range e.ledgers {
		out[g] = l
	}
	return out
}

// roundDeps 是接給服務的各款遊戲的局紀錄。
func (e *env) roundDeps() map[gm.GameID]gm.Rounds {
	out := make(map[gm.GameID]gm.Rounds, len(e.rounds))
	for g, r := range e.rounds {
		out[g] = r
	}
	return out
}

// wallet 是測試用的玩家帳戶；測試裡的玩家識別碼都合格式。
func wallet(p gm.PlayerID) gm.Account {
	a, err := gm.PlayerAccount(p)
	if err != nil {
		panic(err)
	}
	return a
}
