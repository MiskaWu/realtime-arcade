package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// lookupService 是真的服務，只把局紀錄查詢換成記錄呼叫、回固定結果的假的（介面定義在使用端）。
type lookupService struct {
	api.Service
	mu     sync.Mutex
	calls  []gm.MatchQuery
	actors []gm.Actor
	page   gm.MatchPage
	detail gm.MatchDetail
	err    error
}

func (s *lookupService) Matches(_ context.Context, a gm.Actor, q gm.MatchQuery) (gm.MatchPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls, s.actors = append(s.calls, q), append(s.actors, a)
	return s.page, s.err
}

func (s *lookupService) Match(_ context.Context, a gm.Actor, q gm.MatchQuery) (gm.MatchDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls, s.actors = append(s.calls, q), append(s.actors, a)
	return s.detail, s.err
}

func (s *lookupService) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

// countingMatches 是數呼叫次數的假局紀錄。
type countingMatches struct{ n atomic.Int64 }

func (c *countingMatches) Matches(context.Context, gm.PlayerID, gm.MatchRange) (gm.MatchPage, error) {
	c.n.Add(1)
	return gm.MatchPage{Matches: []gm.MatchSummary{}}, nil
}

func (c *countingMatches) Match(context.Context, gm.PlayerID, gm.MatchID) (gm.MatchDetail, error) {
	c.n.Add(1)
	return gm.MatchDetail{}, nil
}

func lookupHarness(t *testing.T) (*harness, *lookupService) {
	t.Helper()
	f := &lookupService{}
	h := newHarness(t, api.EnvNext, func(c *api.Config) {
		f.Service = c.Service
		c.Service = f
	})
	return h, f
}

const rushPlayer = "0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f"

func listBody() map[string]any {
	return map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "客訴 #12", "from": "2026-12-10", "to": "2026-12-16"}
}

// 驗收 ML6：兩條查詢路由把本文原樣交給服務（帳號由登入那一層給），回應照 protocol.md §9 的欄位名稱。
func TestLookupRoutes(t *testing.T) {
	t.Parallel()
	h, f := lookupHarness(t)
	at := time.Date(2026, 12, 16, 3, 12, 45, 123_000_000, time.UTC)
	row := gm.MatchSummary{Match: "m-1", EndedAt: at, RulesVersion: 3, Seat: 2, Score: 1840, Chips: 1325, Wagered: 2400, PaidOut: 2725}
	f.page = gm.MatchPage{Matches: []gm.MatchSummary{row}, Next: "c-1"}
	f.detail = gm.MatchDetail{
		MatchSummary: row,
		Settlements:  []gm.Settlement{{Seq: 1, AtMs: 5, Bet: 200, Payout: 450, Target: "gpu-boss", Build: "v1"}},
		Refunds:      []gm.Refund{{Seq: 2, AtMs: 6, Amount: 100, Build: "v1"}},
	}
	tok := h.login("support")
	r := h.call(http.MethodPost, "/v1/matches", tok, listBody())
	wantStatus(t, r, http.StatusOK, "")
	rows, _ := r.body["matches"].([]any)
	first, _ := rows[0].(map[string]any)
	if len(rows) != 1 || r.body["next"] != "c-1" || first["match"] != "m-1" || first["ended_at"] != "2026-12-16T03:12:45.123Z" ||
		first["rules_version"] != 3.0 || first["seat"] != 2.0 || first["score"] != 1840.0 || first["chips"] != 1325.0 ||
		first["wagered"] != 2400.0 || first["paid_out"] != 2725.0 || len(first) != 8 {
		t.Errorf("清單 %s", r.raw)
	}
	r = h.call(http.MethodPost, "/v1/match", tok, map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "客訴 #12", "match": "m-1"})
	wantStatus(t, r, http.StatusOK, "")
	ss, _ := r.body["settlements"].([]any)
	rs, _ := r.body["refunds"].([]any)
	s0, _ := ss[0].(map[string]any)
	r0, _ := rs[0].(map[string]any)
	if r.body["match"] != "m-1" || len(r.body) != 10 || s0["target"] != "gpu-boss" || s0["payout"] != 450.0 || len(s0) != 6 || r0["amount"] != 100.0 || len(r0) != 4 {
		t.Errorf("明細 %s", r.raw)
	}
	want := []gm.MatchQuery{
		{Game: "memory-rush", Player: rushPlayer, Reason: "客訴 #12", From: "2026-12-10", To: "2026-12-16"},
		{Game: "memory-rush", Player: rushPlayer, Reason: "客訴 #12", Match: "m-1"},
	}
	if len(f.calls) != 2 || f.calls[0] != want[0] || f.calls[1] != want[1] || !slices.Equal(f.actors[0].Roles, []gm.Role{gm.RoleSupport}) || !f.actors[0].Demo {
		t.Errorf("交給服務的 %+v（帳號 %+v），要 %+v", f.calls, f.actors, want)
	}
	f.page = gm.MatchPage{Matches: []gm.MatchSummary{}}
	r = h.call(http.MethodPost, "/v1/matches", tok, listBody())
	if _, has := r.body["next"]; r.status != http.StatusOK || has {
		t.Errorf("沒有更舊的：%s，要沒有 next", r.raw)
	}
	if list, ok := r.body["matches"].([]any); !ok || len(list) != 0 {
		t.Errorf("範圍內沒有局：%s，要空陣列", r.raw)
	}
}

// 本文不合（不認得的欄位、清單帶局號的欄位名稱以外的東西、沒登入）不進服務。
func TestLookupRejectsBadBodies(t *testing.T) {
	t.Parallel()
	h, f := lookupHarness(t)
	tok := h.login("support")
	for name, c := range map[string]struct {
		path, token string
		body        any
		status      int
		code        string
	}{
		"沒登入":       {"/v1/matches", "", listBody(), http.StatusUnauthorized, "unauthorized"},
		"不認得的欄位":    {"/v1/matches", tok, map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "x", "limit": 500}, http.StatusBadRequest, "invalid"},
		"清單帶局號":     {"/v1/matches", tok, map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "x", "match": "m-1"}, http.StatusBadRequest, "invalid"},
		"明細帶範圍":     {"/v1/match", tok, map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "x", "match": "m-1", "from": "2026-12-10"}, http.StatusBadRequest, "invalid"},
		"不是 JSON":   {"/v1/matches", tok, "{", http.StatusBadRequest, "invalid"},
		"用 GET 查清單": {"/v1/matches", tok, nil, http.StatusNotFound, "not_found"},
	} {
		method := http.MethodPost
		if name == "用 GET 查清單" {
			method = http.MethodGet
		}
		r := h.call(method, c.path, c.token, c.body)
		if r.status != c.status || (c.code != "" && r.body["code"] != c.code) {
			t.Errorf("%s：%d %s，要 %d %s", name, r.status, r.raw, c.status, c.code)
		}
	}
	if n := f.count(); n != 0 {
		t.Errorf("本文不合還進了服務 %d 次", n)
	}
}

// 服務回的錯對到狀態碼與代碼；回應只有代碼，不帶錯誤字串。
func TestLookupErrorCodes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{gm.ErrInvalid, http.StatusBadRequest, "invalid"},
		{gm.ErrForbidden, http.StatusForbidden, "forbidden"},
		{gm.ErrDemoGame, http.StatusForbidden, "demo_game"},
		{gm.ErrNoLookup, http.StatusNotFound, "no_lookup"},
		{gm.ErrMatchNotFound, http.StatusNotFound, "no_match"},
		{gm.ErrMatchesBusy, http.StatusServiceUnavailable, "busy"},
		{gm.ErrStoreFull, http.StatusServiceUnavailable, "store_full"},
		{errors.New("連不上"), http.StatusServiceUnavailable, "unavailable"},
	} {
		h, f := lookupHarness(t)
		f.err = c.err
		r := h.call(http.MethodPost, "/v1/matches", h.login("support"), listBody())
		if r.status != c.status || r.body["code"] != c.code || len(r.body) != 1 {
			t.Errorf("服務回 %v：%d %s，要 %d {code: %s}", c.err, r.status, r.raw, c.status, c.code)
		}
	}
}

// 驗收 ML7：每個帳號每小時 60 次（清單與明細合算）；第 61 次回 429、不進服務（所以不寫稽核紀錄、不問遊戲）。
// 另一個帳號不受影響；過一分鐘補回一次。
func TestLookupHourlyLimitPerAccount(t *testing.T) {
	t.Parallel()
	h, f := lookupHarness(t)
	sup, op := h.login("support"), h.login("operator")
	detail := map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "客訴", "match": "m-1"}
	for i := range api.LookupsPerHour {
		path, body := "/v1/matches", any(listBody())
		if i%2 == 1 {
			path, body = "/v1/match", detail
		}
		wantStatus(t, h.call(http.MethodPost, path, sup, body), http.StatusOK, "")
	}
	r := h.call(http.MethodPost, "/v1/match", sup, detail)
	wantStatus(t, r, http.StatusTooManyRequests, "rate_limited")
	if got := r.header.Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After %q，要 60（一小時 60 次，一分鐘補一次）", got)
	}
	if n := f.count(); n != api.LookupsPerHour {
		t.Errorf("進服務 %d 次，要 %d（第 61 次不進）", n, api.LookupsPerHour)
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/matches", op, listBody()), http.StatusOK, "")
	h.clock.advance(time.Minute)
	wantStatus(t, h.call(http.MethodPost, "/v1/matches", sup, listBody()), http.StatusOK, "")
	wantStatus(t, h.call(http.MethodPost, "/v1/matches", sup, listBody()), http.StatusTooManyRequests, "rate_limited")
}

// 驗收 ML7：用真的服務與真的稽核紀錄：第 61 次被擋時稽核紀錄的筆數不變、遊戲沒被呼叫。
func TestLookupLimitWritesNoAudit(t *testing.T) {
	t.Parallel()
	audit := memstore.NewAudit()
	src := &countingMatches{}
	clk := &clock{now: time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)}
	svc, err := gm.New(gm.Policy{
		Games: []gm.GameID{"memory-rush"}, NoPoints: []gm.GameID{"memory-rush"}, NoDemo: []gm.GameID{"memory-rush"},
		AdjustThreshold: 1, AdjustWindow: time.Hour, AdjustLimit: 2, RequestTTL: time.Hour, Writes: true,
	}, gm.Deps{Matches: map[gm.GameID]gm.MatchRecords{"memory-rush": src}, Audit: audit, DemoAudit: memstore.NewAudit(), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	a, err := api.New(api.Config{
		Service: svc, Games: []api.Game{{ID: "memory-rush", Name: "搶記憶體", Connected: true, Features: []string{"matches"}, Note: "沒有積分"}},
		Env: api.EnvNext, Clock: clk, Accounts: []api.Account{account("cs-1", "客服", gm.RoleSupport, 9)},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, api: a, clock: clk}
	tok := h.mustSignIn("cs-1", key(9))
	body := map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "客訴"}
	for range api.LookupsPerHour {
		wantStatus(t, h.call(http.MethodPost, "/v1/matches", tok, body), http.StatusOK, "")
	}
	before, _ := audit.List(t.Context(), gm.Filter{})
	wantStatus(t, h.call(http.MethodPost, "/v1/matches", tok, body), http.StatusTooManyRequests, "rate_limited")
	after, _ := audit.List(t.Context(), gm.Filter{})
	if len(before) != api.LookupsPerHour || len(after) != len(before) || src.n.Load() != int64(api.LookupsPerHour) {
		t.Errorf("稽核紀錄 %d → %d 筆、遊戲被問 %d 次；要 %d → %d、%d", len(before), len(after), src.n.Load(), api.LookupsPerHour, api.LookupsPerHour, api.LookupsPerHour)
	}
}

// 驗收 g-gm-match-screen MS8：查詢的上限由 /v1/me 給畫面，值和服務擋的是同一份常數。
func TestMeCarriesLookupLimits(t *testing.T) {
	t.Parallel()
	h, _ := lookupHarness(t)
	me := h.call(http.MethodGet, "/v1/me", h.login("support"), nil)
	limits, _ := me.body["limits"].(map[string]any)
	for k, want := range map[string]int{"lookup_range_days": gm.MaxRangeDays, "lookup_age_days": gm.MaxAgeDays, "lookups_per_hour": api.LookupsPerHour} {
		if limits[k] != float64(want) {
			t.Errorf("limits.%s 是 %v，要 %d：%s", k, limits[k], want, me.raw)
		}
	}
}

// 驗收 g-gm-match-screen MS11：瀏覽器測試拿 matchlink_examples.json 的回應當這個 API 的回應，所以兩邊的鍵集合要相同。
func TestLookupReplyHasExampleKeys(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/matchlink_examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name   string         `json:"name"`
			Result string         `json:"result"`
			Reply  map[string]any `json:"reply"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	h, f := lookupHarness(t)
	row := gm.MatchSummary{Match: "m-1", EndedAt: h.clock.Now()}
	f.page = gm.MatchPage{Matches: []gm.MatchSummary{row}, Next: "c-1"}
	f.detail = gm.MatchDetail{MatchSummary: row, Settlements: []gm.Settlement{{Target: "ssd", Build: "v1"}}, Refunds: []gm.Refund{{Build: "v1"}}}
	tok := h.login("support")
	got := map[string]map[string]any{
		"page":   h.call(http.MethodPost, "/v1/matches", tok, listBody()).body,
		"detail": h.call(http.MethodPost, "/v1/match", tok, map[string]any{"game": "memory-rush", "player": rushPlayer, "reason": "客訴", "match": "m-1"}).body,
	}
	checked := map[string]bool{}
	for _, c := range file.Cases {
		reply, ok := got[c.Result]
		if !ok {
			continue
		}
		for key, v := range c.Reply {
			if _, has := reply[key]; !has {
				t.Errorf("%s：樣例有 %s，API 的回應沒有", c.Name, key)
			}
			list, _ := v.([]any)
			if len(list) == 0 {
				continue
			}
			want, _ := list[0].(map[string]any)
			rows, _ := reply[key].([]any)
			have, _ := rows[0].(map[string]any)
			if !slices.Equal(slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(have))) {
				t.Errorf("%s 的 %s：樣例的鍵 %v，API 的 %v", c.Name, key, slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(have)))
			}
			checked[key] = true
		}
	}
	if len(checked) != 3 {
		t.Errorf("比對到的列 %v，要有 matches、settlements、refunds", checked)
	}
}
