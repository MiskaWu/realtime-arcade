package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

const (
	baccarat gm.GameID = "baccarat"
	slots    gm.GameID = "slots"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type harness struct {
	t         *testing.T
	api       *api.API
	clock     *clock
	books     map[gm.GameID]*memstore.Ledger
	demoAudit *memstore.Audit // 示範身分的稽核紀錄
}

func policy(writes bool) gm.Policy {
	return gm.Policy{Games: []gm.GameID{baccarat, slots}, AdjustThreshold: 1_000, AdjustWindow: time.Hour, AdjustLimit: 100_000, RequestTTL: time.Hour, Writes: writes}
}

func newHarness(t *testing.T, env api.Env, mutate ...func(*api.Config)) *harness {
	t.Helper()
	h := &harness{
		t: t, clock: &clock{now: time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)}, demoAudit: memstore.NewAudit(),
		books: map[gm.GameID]*memstore.Ledger{baccarat: memstore.NewLedger(), slots: memstore.NewLedger()},
	}
	svc, err := gm.New(policy(true), gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{baccarat: h.books[baccarat], slots: h.books[slots]}, Audit: memstore.NewAudit(), DemoAudit: h.demoAudit, Clock: h.clock})
	if err != nil {
		t.Fatal(err)
	}
	cfg := api.Config{
		Service: svc,
		Games:   []api.Game{{ID: baccarat, Name: "百家樂", Connected: true}, {ID: slots, Name: "老虎機", Demo: true}},
		Env:     env,
		Limits:  api.Limits{Threshold: 1_000, Limit: 100_000, Window: time.Hour, TTL: time.Hour},
		Proxies: []netip.Addr{netip.MustParseAddr("172.30.0.2")},
		Clock:   h.clock,
	}
	for _, m := range mutate {
		m(&cfg)
	}
	h.api, err = api.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

type reply struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

// call 送一個請求；token 為空就不帶 Authorization，from 是對端位址（空的用 192.0.2.1）。
func (h *harness) call(method, path, token string, body any, from ...string) reply {
	h.t.Helper()
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		js, err := json.Marshal(b)
		if err != nil {
			h.t.Fatal(err)
		}
		rd = bytes.NewReader(js)
	}
	req := httptest.NewRequestWithContext(h.t.Context(), method, path, rd)
	req.RemoteAddr = "192.0.2.1:5555"
	if len(from) > 0 {
		req.RemoteAddr = from[0]
	}
	if len(from) > 1 {
		req.Header.Set("X-Real-IP", from[1])
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.api.ServeHTTP(rec, req)
	out := reply{status: rec.Code, header: rec.Header(), raw: rec.Body.String()}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		var v any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			h.t.Fatalf("%s %s 回的不是 JSON：%q", method, path, out.raw)
		}
		if m, ok := v.(map[string]any); ok {
			out.body = m
		} else {
			out.body = map[string]any{"list": v}
		}
	}
	return out
}

// login 以示範身分登入，回權杖。
func (h *harness) login(persona string) string {
	h.t.Helper()
	r := h.call(http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": persona})
	if r.status != http.StatusCreated {
		h.t.Fatalf("以 %s 登入：%d %s", persona, r.status, r.raw)
	}
	tok, _ := r.body["token"].(string)
	if tok == "" {
		h.t.Fatalf("登入沒有拿到權杖：%s", r.raw)
	}
	return tok
}

func (h *harness) grant(p gm.PlayerID, n int64) {
	h.t.Helper()
	if err := h.books[baccarat].Grant(h.t.Context(), p, n); err != nil {
		h.t.Fatal(err)
	}
}

func id(n int) string { return fmt.Sprintf("cmd-%016d", n) }

func adjust(n int, p string, amount int64) map[string]any {
	return map[string]any{"id": id(n), "game": "baccarat", "player": p, "amount": amount, "reason": "連線中斷補償"}
}

func wantStatus(t *testing.T, r reply, status int, code string) {
	t.Helper()
	if r.status != status || (code != "" && r.body["code"] != code) {
		t.Fatalf("回 %d %s，要 %d、代碼 %q", r.status, r.raw, status, code)
	}
}

// 示範登入：四個身分各是一位不同的示範人物；換身分就是另一個帳號（驗收 G2 在示範模式下也成立）。
func TestDemoPersonasAreDistinctPeople(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	r := h.call(http.MethodGet, "/v1/demo/personas", "", nil)
	wantStatus(t, r, http.StatusOK, "")
	list, _ := r.body["list"].([]any)
	if len(list) != 4 {
		t.Fatalf("示範身分 %s，要四個", r.raw)
	}
	seen := map[string]string{}
	for _, p := range []string{"viewer", "support", "operator", "approver"} {
		me := h.call(http.MethodGet, "/v1/me", h.login(p), nil)
		wantStatus(t, me, http.StatusOK, "")
		who, _ := me.body["id"].(string)
		if me.body["demo"] != true || who == "" || me.body["name"] == "" {
			t.Errorf("%s 登入後的身分 %s", p, me.raw)
		}
		if other, dup := seen[who]; dup {
			t.Errorf("%s 和 %s 是同一個帳號 %s", p, other, who)
		}
		seen[who] = p
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "admin"}), http.StatusBadRequest, "invalid")
}

// 正式環境只有示範身分（ADR-0005 決策 5、9，2026-12-15 改）：示範入口照常，正式帳號登入不存在（404）；
// info 不回寫入的開關（每個環境都開，沒有要分的）；示範那一欄是這一份收示範身分（沒設模式是兩種並存，驗收 g-gm-split-modes SM5）。
// 遊戲清單照實寫示範身分能不能動那一款。
func TestProductionIsDemoOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvProd)
	if r := h.call(http.MethodGet, "/v1/demo/personas", "", nil); r.status != http.StatusOK {
		t.Errorf("正式環境的示範身分 %d %s", r.status, r.raw)
	}
	h.login("support")
	wantStatus(t, h.call(http.MethodPost, "/v1/sessions", "", map[string]string{"account": "ops-ming", "key": strings.Repeat("A", 43)}), http.StatusNotFound, "not_found")
	info := h.call(http.MethodGet, "/v1/info", "", nil)
	_, writes := info.body["writes"]
	if info.body["env"] != "prod" || info.body["sign_in"] != false || writes || info.body["demo"] != true {
		t.Errorf("正式環境的 info %s", info.raw)
	}
	if !strings.Contains(info.raw, `{"id":"baccarat","name":"百家樂","connected":true,"demo":false,"features":["points"]}`) ||
		!strings.Contains(info.raw, `{"id":"slots","name":"老虎機","connected":false,"demo":true,"features":["points"]}`) {
		t.Errorf("遊戲清單要照實寫接上了沒有、示範身分能不能動：%s", info.raw)
	}
	if !api.EnvProd.DemoOnly() || !api.Env("").DemoOnly() || api.EnvNext.DemoOnly() {
		t.Error("正式環境（含零值）只有示範身分，預備環境不是")
	}
	for _, s := range []string{"", "PROD", "production", "dev", "staging", "local", "NEXT"} {
		env, err := api.ParseEnv(s)
		if s == "" && (err != nil || env != api.EnvProd) {
			t.Errorf("沒設環境要當正式，得到 %v、%v", env, err)
		}
		if s != "" && err == nil {
			t.Errorf("不認得的環境 %q 要報錯，得到 %v", s, env)
		}
	}
}

// 冪等、門檻、雙人核准走一遍 HTTP：同一個編號重送不再生效，超過門檻成為申請，只有另一個人能核准。
func TestAdjustApproveOverHTTP(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	h.grant("p1", 500)
	zhe, zhou := h.login("support"), h.login("approver")

	first := h.call(http.MethodPost, "/v1/adjust", zhe, adjust(1, "p1", 300))
	wantStatus(t, first, http.StatusOK, "")
	if first.body["outcome"] != "done" || first.body["replay"] != false {
		t.Fatalf("直接生效：%s", first.raw)
	}
	again := h.call(http.MethodPost, "/v1/adjust", zhe, adjust(1, "p1", 300))
	if again.body["outcome"] != "done" || again.body["replay"] != true {
		t.Fatalf("同一個編號重送：%s", again.raw)
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(1, "p1", 301)), http.StatusConflict, "key_conflict")

	big := h.call(http.MethodPost, "/v1/adjust", zhe, adjust(2, "p1", 2_000))
	if big.body["outcome"] != "pending" {
		t.Fatalf("超過門檻：%s", big.raw)
	}
	req, _ := big.body["request"].(string)
	reqs := h.call(http.MethodGet, "/v1/requests", zhe, nil)
	if !strings.Contains(reqs.raw, req) || !strings.Contains(reqs.raw, `"requester_name":"阿哲"`) {
		t.Fatalf("申請清單 %s 要有 %s 與提出人", reqs.raw, req)
	}
	// 客服不能核准：被拒也寫紀錄，回確定的結果。
	no := h.call(http.MethodPost, "/v1/approve", zhe, map[string]any{"id": id(3), "request": req})
	if no.status != http.StatusOK || no.body["outcome"] != "refused" || no.body["code"] != "forbidden" {
		t.Fatalf("客服核准：%s", no.raw)
	}
	ok := h.call(http.MethodPost, "/v1/approve", zhou, map[string]any{"id": id(4), "request": req, "note": "看過工單"})
	if ok.body["outcome"] != "done" {
		t.Fatalf("核准：%s", ok.raw)
	}
	pl := h.call(http.MethodGet, "/v1/players/baccarat/p1", h.login("viewer"), nil)
	wantStatus(t, pl, http.StatusOK, "")
	if pl.body["balance"] != float64(2_800) || pl.body["connected"] != true {
		t.Fatalf("玩家 %s，餘額要 2800、已接上遊戲", pl.raw)
	}
	adj, _ := pl.body["adjustments"].([]any)
	if len(adj) != 2 || !strings.Contains(pl.raw, `"approved_by_name":"老周"`) {
		t.Fatalf("明細 %s", pl.raw)
	}
}

// 錯誤只回代碼：不回帶玩家識別碼或內部原因的字串（ADR-0005 待決：第五段 API 只回代碼）。
func TestErrorsCarryOnlyCodes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	zhe := h.login("support")
	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
		code   string
	}{
		{"玩家識別碼不合格式", http.MethodGet, "/v1/players/baccarat/secret%20player", nil, http.StatusBadRequest, "invalid"},
		{"不認得的遊戲", http.MethodGet, "/v1/players/poker/secret-player", nil, http.StatusBadRequest, "invalid"},
		{"編號太短", http.MethodPost, "/v1/adjust", map[string]any{"id": "x", "game": "baccarat", "player": "secret-player", "amount": 1, "reason": "r"}, http.StatusBadRequest, "invalid"},
		{"金額不是整數", http.MethodPost, "/v1/adjust", `{"id":"` + id(9) + `","game":"baccarat","player":"secret-player","amount":1.5,"reason":"r"}`, http.StatusBadRequest, "invalid"},
		{"多了欄位", http.MethodPost, "/v1/adjust", `{"id":"` + id(9) + `","game":"baccarat","player":"secret-player","amount":1,"reason":"r","admin":true}`, http.StatusBadRequest, "invalid"},
		{"沒寫原因", http.MethodPost, "/v1/adjust", map[string]any{"id": id(9), "game": "baccarat", "player": "secret-player", "amount": 1, "reason": ""}, http.StatusBadRequest, "invalid"},
		{"本文太大", http.MethodPost, "/v1/adjust", `{"reason":"` + strings.Repeat("a", 5_000) + `"}`, http.StatusRequestEntityTooLarge, "too_large"},
		{"未知路徑", http.MethodGet, "/v1/nope", nil, http.StatusNotFound, "not_found"},
	}
	for _, c := range cases {
		r := h.call(c.method, c.path, zhe, c.body)
		if r.status != c.status || r.body["code"] != c.code {
			t.Errorf("%s：%d %s，要 %d %s", c.name, r.status, r.raw, c.status, c.code)
		}
		if strings.Contains(r.raw, "secret") || len(r.body) > 2 {
			t.Errorf("%s：錯誤回應帶了代碼以外的內容 %s", c.name, r.raw)
		}
		if r.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s：API 回應要 no-store", c.name)
		}
	}
}

// 沒帶、帶錯、過期、登出後的權杖都回 401；權杖只在 Authorization 標頭，不認 cookie 與網址參數。
func TestTokens(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	tok := h.login("operator")
	wantStatus(t, h.call(http.MethodGet, "/v1/me", "", nil), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, h.call(http.MethodGet, "/v1/me", tok+"x", nil), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, h.call(http.MethodGet, "/v1/me?token="+tok, "", nil), http.StatusUnauthorized, "unauthorized")
	wantStatus(t, h.call(http.MethodGet, "/v1/me", tok, nil), http.StatusOK, "")
	h.clock.advance(api.SessionTTL)
	wantStatus(t, h.call(http.MethodGet, "/v1/me", tok, nil), http.StatusUnauthorized, "unauthorized")
	tok = h.login("operator")
	wantStatus(t, h.call(http.MethodDelete, "/v1/session", tok, nil), http.StatusNoContent, "")
	wantStatus(t, h.call(http.MethodGet, "/v1/me", tok, nil), http.StatusUnauthorized, "unauthorized")
}

// 讀取照權限表：檢視看不到申請與稽核紀錄，客服看不到稽核紀錄；稽核紀錄標出示範。
func TestReadPermissionsAndDemoMarks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	h.grant("p1", 100)
	viewer, zhe, mia := h.login("viewer"), h.login("support"), h.login("operator")
	h.call(http.MethodPost, "/v1/adjust", zhe, adjust(1, "p1", 10))
	wantStatus(t, h.call(http.MethodGet, "/v1/requests", viewer, nil), http.StatusForbidden, "forbidden")
	wantStatus(t, h.call(http.MethodGet, "/v1/audit", viewer, nil), http.StatusForbidden, "forbidden")
	wantStatus(t, h.call(http.MethodGet, "/v1/audit", zhe, nil), http.StatusForbidden, "forbidden")
	wantStatus(t, h.call(http.MethodGet, "/v1/audit/dangling", zhe, nil), http.StatusForbidden, "forbidden")
	log := h.call(http.MethodGet, "/v1/audit?after=0&limit=50", mia, nil)
	wantStatus(t, log, http.StatusOK, "")
	recs, _ := log.body["records"].([]any)
	if len(recs) != 2 || !strings.Contains(log.raw, `"demo":true`) || !strings.Contains(log.raw, `"actor_name":"阿哲"`) {
		t.Errorf("稽核紀錄 %s", log.raw)
	}
	wantStatus(t, h.call(http.MethodGet, "/v1/audit?limit=-1", mia, nil), http.StatusBadRequest, "invalid")
	wantStatus(t, h.call(http.MethodGet, "/v1/audit/dangling", mia, nil), http.StatusOK, "")
}

// 限流：同一個來源一分鐘內登入太多次回 429；只有受信任的代理帶來的 X-Real-IP 才算數。
func TestRateLimits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	body := map[string]string{"persona": "support"}
	proxy := "172.30.0.2:40000"
	for i := range api.SessionsPerMinute {
		if r := h.call(http.MethodPost, "/v1/demo/sessions", "", body, proxy, "198.51.100.7"); r.status != http.StatusCreated {
			t.Fatalf("第 %d 次登入：%d", i+1, r.status)
		}
	}
	over := h.call(http.MethodPost, "/v1/demo/sessions", "", body, proxy, "198.51.100.7")
	wantStatus(t, over, http.StatusTooManyRequests, "rate_limited")
	if over.header.Get("Retry-After") == "" {
		t.Error("429 要帶 Retry-After")
	}
	if r := h.call(http.MethodPost, "/v1/demo/sessions", "", body, proxy, "198.51.100.8"); r.status != http.StatusCreated {
		t.Errorf("另一個來源被一起擋了：%d", r.status)
	}
	// 不是受信任代理帶的 X-Real-IP 不算：照對端位址算，換標頭繞不過。
	for i := range api.SessionsPerMinute {
		h.call(http.MethodPost, "/v1/demo/sessions", "", body, "203.0.113.9:1", fmt.Sprintf("10.0.0.%d", i))
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/demo/sessions", "", body, "203.0.113.9:1", "10.0.0.99"), http.StatusTooManyRequests, "rate_limited")
	h.clock.advance(time.Minute)
	if r := h.call(http.MethodPost, "/v1/demo/sessions", "", body, proxy, "198.51.100.7"); r.status != http.StatusCreated {
		t.Errorf("過了一分鐘還被擋：%d", r.status)
	}
}

// 來源和 platform/sourcelimit 同一套：IPv4 一個位址、IPv6 一段 /64 算一個來源。
// 經受信任代理的 X-Real-IP 與直接連上的對端位址都一樣。
func TestRateLimitSourceIsIPv6Prefix(t *testing.T) {
	t.Parallel()
	body := map[string]string{"persona": "support"}
	cases := []struct {
		name          string
		from          func(host string) []string
		same, another string // 同一段 /64 的另一個位址、另一段 /64 的位址
	}{
		{"經代理", func(host string) []string { return []string{"172.30.0.2:40000", host} }, "2001:db8:1:2:ffff::1", "2001:db8:1:3::1"},
		{"直接連上", func(host string) []string { return []string{"[" + host + "]:5555"} }, "2001:db8:1:2:ffff::1", "2001:db8:1:3::1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, api.EnvNext)
			for i := range api.SessionsPerMinute {
				if r := h.call(http.MethodPost, "/v1/demo/sessions", "", body, tc.from(fmt.Sprintf("2001:db8:1:2::%x", i+1))...); r.status != http.StatusCreated {
					t.Fatalf("第 %d 次登入：%d", i+1, r.status)
				}
			}
			wantStatus(t, h.call(http.MethodPost, "/v1/demo/sessions", "", body, tc.from(tc.same)...), http.StatusTooManyRequests, "rate_limited")
			if r := h.call(http.MethodPost, "/v1/demo/sessions", "", body, tc.from(tc.another)...); r.status != http.StatusCreated {
				t.Errorf("另一段 /64 被一起擋了：%d", r.status)
			}
		})
	}
}

// 每個來源的限流表有筆數上限：同一分鐘內來了比上限還多的來源，表也不超過上限。
func TestRateLimitTablesAreBounded(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	for i := range api.MaxSourceKeys + 1 {
		addr := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		if r := h.call(http.MethodGet, "/v1/info", "", nil, netip.AddrPortFrom(addr, 1).String()); r.status != http.StatusOK {
			t.Fatalf("第 %d 個來源：%d", i+1, r.status)
		}
	}
	if reads := h.api.LimitStats().Reads.Keys; reads > api.MaxSourceKeys {
		t.Errorf("讀取的限流表 %d 筆，超過上限 %d", reads, api.MaxSourceKeys)
	}
}

// 驗收 g-gm-limit-metrics LM1：五種限流各用完額度再多送一次，那一次回 429，統計就在那一種多 1、其他四種不動
// （管理埠的 gm_*_limited_total 照這份輸出）。
func TestRateLimitsAreCounted(t *testing.T) {
	t.Parallel()
	under := func(t *testing.T, r reply, i int) {
		t.Helper()
		if r.status == http.StatusTooManyRequests {
			t.Fatalf("額度還沒用完，第 %d 次就被擋", i+1)
		}
	}
	cases := []struct {
		name string
		over func(t *testing.T) *harness // 用完額度，回傳已經多送一次（要是 429）的那一組
		want func(s api.LimitStats) uint64
	}{
		{"讀取", func(t *testing.T) *harness {
			t.Helper()
			h := newHarness(t, api.EnvNext)
			for i := range api.ReadsPerMinute {
				under(t, h.call(http.MethodGet, "/v1/info", "", nil, "198.51.100.20:1"), i)
			}
			wantStatus(t, h.call(http.MethodGet, "/v1/info", "", nil, "198.51.100.20:1"), http.StatusTooManyRequests, "rate_limited")
			return h
		}, func(s api.LimitStats) uint64 { return s.Reads.Limited }},
		{"登入", func(t *testing.T) *harness {
			t.Helper()
			h := newHarness(t, api.EnvNext)
			body := map[string]string{"persona": "support"}
			for i := range api.SessionsPerMinute {
				under(t, h.call(http.MethodPost, "/v1/demo/sessions", "", body, "198.51.100.7:1"), i)
			}
			wantStatus(t, h.call(http.MethodPost, "/v1/demo/sessions", "", body, "198.51.100.7:1"), http.StatusTooManyRequests, "rate_limited")
			return h
		}, func(s api.LimitStats) uint64 { return s.Logins.Limited }},
		{"每個來源的寫入", func(t *testing.T) *harness {
			t.Helper()
			h := newHarness(t, api.EnvNext)
			zhe := h.login("support")
			for i := range api.WritesPerMinute {
				under(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(i, "p1", 1), "198.51.100.30:1"), i)
			}
			wantStatus(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(999, "p1", 1), "198.51.100.30:1"), http.StatusTooManyRequests, "rate_limited")
			return h
		}, func(s api.LimitStats) uint64 { return s.Writes.Limited }},
		{"全體的寫入", func(t *testing.T) *harness {
			t.Helper()
			// 每個來源送滿自己的額度，湊滿全體的額度，再換一個來源送一筆：擋它的是全體那一層。
			h := newHarness(t, api.EnvNext)
			zhe := h.login("support")
			for i := range api.WritesGlobalPerMinute {
				from := netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 1, 0, byte(i / api.WritesPerMinute)}), 1).String()
				under(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(i, "p1", 1), from), i)
			}
			wantStatus(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(9999, "p1", 1), "10.2.0.1:1"), http.StatusTooManyRequests, "rate_limited")
			return h
		}, func(s api.LimitStats) uint64 { return s.WritesGlobal }},
		{"查局紀錄", func(t *testing.T) *harness {
			t.Helper()
			h, _ := lookupHarness(t)
			sup := h.login("support")
			for i := range api.LookupsPerHour {
				under(t, h.call(http.MethodPost, "/v1/matches", sup, listBody()), i)
			}
			wantStatus(t, h.call(http.MethodPost, "/v1/matches", sup, listBody()), http.StatusTooManyRequests, "rate_limited")
			return h
		}, func(s api.LimitStats) uint64 { return s.Lookups }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := tc.over(t).api.LimitStats()
			total := s.Reads.Limited + s.Logins.Limited + s.Writes.Limited + s.WritesGlobal + s.Lookups
			if got := tc.want(s); got != 1 || total != 1 {
				t.Errorf("「%s」擋下 %d 次、五種合計 %d 次，都要是 1：%+v", tc.name, got, total, s)
			}
		})
	}
}

// 寫入的限流：同一個來源一分鐘內送太多寫入回 429，而且沒有寫進稽核紀錄。
func TestWriteRateLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	zhe := h.login("support")
	for i := range api.WritesPerMinute {
		if r := h.call(http.MethodPost, "/v1/adjust", zhe, adjust(i, "p1", 1)); r.status != http.StatusOK {
			t.Fatalf("第 %d 筆：%d %s", i+1, r.status, r.raw)
		}
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/adjust", zhe, adjust(999, "p1", 1)), http.StatusTooManyRequests, "rate_limited")
	rs, err := h.demoAudit.List(t.Context(), gm.Filter{Command: gm.CommandID("demo-zhe:" + id(999))})
	if err != nil || len(rs) != 0 {
		t.Errorf("被限流的寫入留下了紀錄：%v、%v", rs, err)
	}
}

// 結果不明與寫入關閉時懸著的意圖：回 503 並標出「用同一個編號重送」；新的指令在寫入關閉時被拒，是確定的結果，不標（審查 G-2）。
func TestRetryHints(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		err   error
		code  string
		retry bool
	}{
		{"寫入關閉、懸著的意圖", fmt.Errorf("x：%w：%w", gm.ErrWritesDisabled, gm.ErrIntentHeld), "writes_disabled", true},
		{"帳本結果不明", errors.New("逾時"), "unavailable", true},
		{"紀錄壞了", gm.ErrCorrupt, "internal", false},
		{"記憶體儲存滿了", fmt.Errorf("x：%w", gm.ErrStoreFull), "store_full", false},
	} {
		h := newHarness(t, api.EnvNext, func(cfg *api.Config) { cfg.Service = failing{Service: cfg.Service, err: c.err} })
		r := h.call(http.MethodPost, "/v1/adjust", h.login("support"), adjust(1, "p1", 1))
		if r.body["code"] != c.code || r.body["retry_same_id"] != c.retry || r.status < 500 {
			t.Errorf("%s：%d %s，要代碼 %s、retry_same_id=%v", c.name, r.status, r.raw, c.code, c.retry)
		}
	}
	h := newHarness(t, api.EnvNext, func(cfg *api.Config) { cfg.Service = mustService(t, false) })
	r := h.call(http.MethodPost, "/v1/adjust", h.login("support"), adjust(1, "p1", 1))
	if r.status != http.StatusOK || r.body["outcome"] != "refused" || r.body["code"] != "writes_disabled" || r.body["retry_same_id"] != nil {
		t.Errorf("寫入關閉時新的指令：%d %s，要確定的拒絕、不標重送", r.status, r.raw)
	}
}

type failing struct {
	api.Service
	err error
}

func (f failing) Do(context.Context, gm.Actor, gm.Command) (gm.Result, error) {
	return gm.Result{}, f.err
}

func mustService(t *testing.T, writes bool) *gm.Service {
	t.Helper()
	svc, err := gm.New(policy(writes), gm.Deps{
		Ledgers: map[gm.GameID]gm.Ledger{baccarat: memstore.NewLedger(), slots: memstore.NewLedger()},
		Audit:   memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: &clock{now: time.Now()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// 健康檢查：存活一直是 200；開始排空後就緒回 503。
func TestHealth(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext)
	wantStatus(t, h.call(http.MethodGet, "/healthz", "", nil), http.StatusOK, "")
	wantStatus(t, h.call(http.MethodGet, "/readyz", "", nil), http.StatusOK, "")
	h.api.Drain()
	wantStatus(t, h.call(http.MethodGet, "/healthz", "", nil), http.StatusOK, "")
	wantStatus(t, h.call(http.MethodGet, "/readyz", "", nil), http.StatusServiceUnavailable, "")
}
