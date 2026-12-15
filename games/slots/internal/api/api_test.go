package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/keyring"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

var errSign = errors.New("測試")

type fakeSigner struct{ err error }

func (f fakeSigner) Sign(player string, now time.Time) (string, time.Time, error) {
	return "token-" + player, now.Add(time.Hour), f.err
}

// drillFailsPerMin 是測試伺服器的演練登入失敗上限，同 game-rules §16 每分鐘 10 次（正式的值由 app 建立）。
const drillFailsPerMin = 10

func newServer(edit func(*Config)) *Server {
	c := Config{
		Signer: fakeSigner{}, WS: http.NotFoundHandler(), Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler),
		Guests: mustRate(1), DrillFails: mustRate(drillFailsPerMin), Conns: mustConns(looseConns), // 訪客每分鐘 1 次；演練失敗照 game-rules §16 每分鐘 10 次
		Web: fstest.MapFS{"index.html": {Data: []byte("home")}, "assets/a.js": {Data: []byte("js")}},
	}
	if edit != nil {
		edit(&c)
	}
	return New(c)
}

func login(t *testing.T, h http.Handler, peer, realIP, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/guest", strings.NewReader(body))
	r.RemoteAddr = peer
	if realIP != "" {
		r.Header.Set("X-Real-IP", realIP)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGuestLogin(t *testing.T) {
	t.Parallel()
	w := login(t, newServer(nil).Handler(), "203.0.113.9:1", "", "")
	var resp pb.GuestLoginResponse
	if err := proto.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK || resp.GetAccessToken() != "token-"+resp.GetPlayerId() {
		t.Fatalf("%d %v %v", w.Code, &resp, err)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("憑證不得被快取：%q", got)
	}
	for name, c := range map[string]struct {
		s    *Server
		body string
		want int
	}{
		"格式錯":  {newServer(nil), "\xff\xff", http.StatusBadRequest},
		"本文太大": {newServer(nil), strings.Repeat("a", maxBodyBytes+1), http.StatusBadRequest},
		"簽發失敗": {newServer(func(c *Config) { c.Signer = fakeSigner{errSign} }), "", http.StatusInternalServerError},
	} {
		if w := login(t, c.s.Handler(), "203.0.113.9:1", "", c.body); w.Code != c.want || strings.Contains(w.Body.String(), errSign.Error()) {
			t.Errorf("%s：%d %q，要 %d", name, w.Code, w.Body, c.want)
		}
	}
}

// 驗收 E4：來源位址只在對端是受信任的代理時讀 X-Real-IP。登入上限設 1，看第二次會不會被擋。
func TestGuestLimitKeyedByRealIPOnlyFromTrustedProxy(t *testing.T) {
	t.Parallel()
	const proxy, other = "10.89.0.2:41000", "10.89.0.3:41000"
	for _, c := range []struct {
		name, peer, first, second string
		want                      int
	}{
		{"受信任的代理：不同來源分開計", proxy, "203.0.113.1", "203.0.113.2", http.StatusOK},
		{"受信任的代理：同一來源合計", proxy, "203.0.113.1", "203.0.113.1", http.StatusTooManyRequests},
		{"受信任的代理：IPv4 對映算同一來源", proxy, "203.0.113.1", "::ffff:203.0.113.1", http.StatusTooManyRequests},
		{"不受信任的對端：偽造的標頭不採用", other, "203.0.113.1", "203.0.113.2", http.StatusTooManyRequests},
		{"受信任的代理：標頭不是位址就算成代理", proxy, "10.89.0.2", "evil", http.StatusTooManyRequests},
	} {
		h := newServer(func(cfg *Config) { cfg.Proxies = []netip.Addr{netip.MustParseAddr("10.89.0.2")} }).Handler()
		if w := login(t, h, c.peer, c.first, ""); w.Code != http.StatusOK {
			t.Fatalf("%s：第一次 %d", c.name, w.Code)
		}
		if w := login(t, h, c.peer, c.second, ""); w.Code != c.want {
			t.Errorf("%s：第二次 %d，要 %d", c.name, w.Code, c.want)
		}
	}
}

func TestRoutes(t *testing.T) {
	t.Parallel()
	s := newServer(nil)
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
		return w
	}
	for p, want := range map[string]int{
		"/": 200, "/anything": 200, "/assets/a.js": 200, "/assets/none.js": 404, "/healthz": 200, "/readyz": 200,
		"/metrics": 404, "/debug/pprof/": 404, "/debug/hash": 404, "/v1/none": 404, "/v1%2fnone": 404,
		// 保留路段本身、尾端斜線與底下的路徑都是 404；開頭剛好相同的前端路由照常回首頁（L-906）。
		"/debug": 404, "/debug/": 404, "/metrics/": 404, "/metrics/x": 404, "/arcadeops": 404, "/arcadeops/": 404,
		"/debugger": 200, "/metricsx": 200, "/arcadeopsx": 200,
		// GM 監聽的路徑只在 GM 監聽（game-rules §18；驗收 c-slots-gm-link G4）。
		"/gm": 404, "/gm/": 404, "/gm/v1/titles/neon-orchard/adjust": 404, "/gm/v1/titles/neon-orchard/balance": 404, "/gmail": 200,
	} {
		w := get(p)
		if w.Code != want || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s：%d，要 %d", p, w.Code, want)
		}
	}
	s.Drain()
	if w := get("/readyz"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("排空中的 /readyz：%d", w.Code)
	}
}

var drillKey, oldDrillKey = strings.Repeat("d", 32), strings.Repeat("e", 32)

func drillLogin(t *testing.T, h http.Handler, peer, auth, query string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/drill?"+query, nil)
	r.RemoteAddr = peer
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 驗收 S7（platform/opsmetrics/SPEC.md §3）：bot 身分只能由演練憑證取得；訪客登入永遠是真人。
// 憑證缺少、錯誤、或伺服器沒開演練登入，回應都一樣是 404（看不出這個端點在不在）；失敗計入每個來源位址每分鐘 10 次的上限。
func TestDrillLogin(t *testing.T) {
	t.Parallel()
	withDrill := func(c *Config) { c.Drill = keyring.New([]byte(drillKey), []byte(oldDrillKey)) }
	h := newServer(withDrill).Handler()
	for _, key := range []string{drillKey, oldDrillKey} {
		w := drillLogin(t, h, "203.0.113.9:1", "Bearer "+key, "drill_id=d1&bot_cohort=a")
		var resp pb.GuestLoginResponse
		if err := proto.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK || resp.GetAccessToken() != "token-"+resp.GetPlayerId() {
			t.Fatalf("演練登入：%d %v %v", w.Code, &resp, err)
		}
		if got := drill.Of(resp.GetPlayerId()); got != (drill.Tags{Bot: true, Drill: "d1", Cohort: "a"}) {
			t.Fatalf("演練登入的玩家 %q 應該帶 bot、d1、a，得 %+v", resp.GetPlayerId(), got)
		}
	}
	var guest pb.GuestLoginResponse
	if err := proto.Unmarshal(login(t, h, "203.0.113.9:1", "", "").Body.Bytes(), &guest); err != nil || drill.Of(guest.GetPlayerId()).Bot {
		t.Fatalf("訪客登入拿到 bot 身分：%q %v", guest.GetPlayerId(), err)
	}

	var first string
	for name, c := range map[string]struct {
		h    http.Handler
		auth string
	}{
		"沒有憑證":      {h, ""},
		"憑證錯":       {h, "Bearer " + strings.Repeat("x", 32)},
		"不是 Bearer": {h, "Basic " + drillKey},
		"沒開演練登入":    {newServer(nil).Handler(), "Bearer " + drillKey},
	} {
		w := drillLogin(t, c.h, "203.0.113.50:1", c.auth, "drill_id=d1&bot_cohort=a")
		if w.Code != http.StatusNotFound {
			t.Errorf("%s：%d，要 404", name, w.Code)
		}
		if first == "" {
			first = w.Body.String()
		} else if w.Body.String() != first {
			t.Errorf("%s：回應和其他被拒的情況不同", name)
		}
	}
	for _, q := range []string{"", "drill_id=d1", "bot_cohort=a", "drill_id=D1&bot_cohort=a", "drill_id=d1&bot_cohort=a.b", "drill_id=" + strings.Repeat("a", 41) + "&bot_cohort=a"} {
		if w := drillLogin(t, h, "203.0.113.9:1", "Bearer "+drillKey, q); w.Code != http.StatusBadRequest {
			t.Errorf("演練編號或族群不合格式（%q）：%d，要 400", q, w.Code)
		}
	}

	// 失敗上限：同一個來源 10 次失敗之後，連正確的憑證也擋；別的來源不受影響。
	h = newServer(withDrill).Handler()
	for i := range 10 {
		if w := drillLogin(t, h, "203.0.113.77:1", "Bearer wrong", "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
			t.Fatalf("第 %d 次失敗：%d", i+1, w.Code)
		}
	}
	// 到了上限的回應也和不存在的路徑相同（404、同一個本文、沒有 Retry-After）：回 429 就等於告訴對方這個路徑存在。
	for _, auth := range []string{"Bearer " + drillKey, "Bearer wrong", ""} {
		w := drillLogin(t, h, "203.0.113.77:1", auth, "drill_id=d1&bot_cohort=a")
		if w.Code != http.StatusNotFound || w.Body.String() != first || w.Header().Get("Retry-After") != "" {
			t.Fatalf("失敗 10 次之後（%q）應該和不存在的路徑一樣回 404，得 %d、Retry-After %q", auth, w.Code, w.Header().Get("Retry-After"))
		}
	}
	if w := drillLogin(t, h, "203.0.113.78:1", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
		t.Fatalf("別的來源不受影響，得 %d", w.Code)
	}
	// 成功不計入失敗：同一個來源成功很多次都不會被擋。
	for range 20 {
		if w := drillLogin(t, h, "203.0.113.79:1", "Bearer "+drillKey, "drill_id=d2&bot_cohort=b"); w.Code != http.StatusOK {
			t.Fatalf("成功的登入不該被擋，得 %d", w.Code)
		}
	}
}

// countingKeys 數演練憑證被比對幾次；每次先停 1 毫秒（synctest 的假時鐘），讓同時送出的請求都有機會走到比對。
type countingKeys struct {
	n  atomic.Int32
	ok string
}

func (c *countingKeys) Match(presented string) bool {
	c.n.Add(1)
	time.Sleep(time.Millisecond)
	return presented == c.ok
}

// 驗收 c-slots-drill-limit L1（L-504）：失敗上限在同時送來的請求下也成立。同一個來源同時送 50 個錯的憑證，
// 一分鐘內真正拿去比對的不超過上限；憑證對了不扣次（連續成功超過上限也照常登入）。
func TestDrillLoginLimitHoldsUnderConcurrency(t *testing.T) {
	const peer = "203.0.113.90:1"
	synctest.Test(t, func(t *testing.T) {
		keys := &countingKeys{ok: drillKey}
		h := newServer(func(c *Config) { c.Drill = keys }).Handler()
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { drillLogin(t, h, peer, "Bearer wrong", "drill_id=d1&bot_cohort=a") })
		}
		wg.Wait()
		if n := keys.n.Load(); n > drillFailsPerMin {
			t.Errorf("同時送 50 個錯的憑證：拿去比對的應不超過 %d 次，得 %d 次", drillFailsPerMin, n)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		h := newServer(func(c *Config) { c.Drill = &countingKeys{ok: drillKey} }).Handler()
		for k := range 2 * drillFailsPerMin {
			if w := drillLogin(t, h, peer, "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
				t.Fatalf("第 %d 次正確的演練登入應成功（對了不扣次），得 %d", k+1, w.Code)
			}
		}
	})
}

// 驗收 S1：統計端點不在公開埠；不管什麼方法，/arcadeops/ 底下（含用戶端回報，platform/opsmetrics 就緒前）一律 404，不退回首頁。
func TestArcadeopsPathsAreNotOnThePublicPort(t *testing.T) {
	t.Parallel()
	h := newServer(nil).Handler()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, p := range []string{"/arcadeops/v1/describe", "/arcadeops/v1/stats", "/arcadeops/v1/client-reports", "/arcadeops/v1%2fstats", "/arcadeops"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, p, nil))
			if w.Code != http.StatusNotFound {
				t.Errorf("%s %s：%d，要 404", method, p, w.Code)
			}
		}
	}
}
