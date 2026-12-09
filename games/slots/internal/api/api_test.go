package api

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

var errSign = errors.New("測試")

type fakeSigner struct{ err error }

func (f fakeSigner) Sign(player string, now time.Time) (string, time.Time, error) {
	return "token-" + player, now.Add(time.Hour), f.err
}

func newServer(edit func(*Config)) *Server {
	c := Config{
		Signer: fakeSigner{}, WS: http.NotFoundHandler(), Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler), GuestPerMin: 1,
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
