package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

const proxy = "172.30.0.2"

func newServer() (*Server, chan struct{}) {
	signer, err := session.New("baccarat", []byte(strings.Repeat("k", 32)))
	if err != nil {
		panic(err)
	}
	down := make(chan struct{})
	return New(Config{
		Signer: signer, WS: http.NotFoundHandler(), Down: down, Clock: clock.Real{},
		Logger: slog.New(slog.DiscardHandler), GuestCap: 2, Proxies: []netip.Addr{netip.MustParseAddr(proxy)},
		Web: fstest.MapFS{
			"index.html":      {Data: []byte("首頁")},
			"assets/app-1.js": {Data: []byte("程式")},
		},
	}), down
}

func do(t *testing.T, s *Server, method, path, body, from, realIP string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("X-Forwarded-For", "9.9.9.9") // 用戶端自己就能填，一律不看
	if realIP != "" {
		r.Header.Set("X-Real-IP", realIP)
	}
	r.RemoteAddr = from + ":1234"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func login(t *testing.T, s *Server, body, from, realIP string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, s, http.MethodPost, "/v1/auth/guest", body, from, realIP)
}

func TestGuestLogin(t *testing.T) {
	t.Parallel()
	s, _ := newServer()
	w := login(t, s, `{"displayName":"  阿\u0000明\u202e  "}`, "1.1.1.1", "")
	var resp pb.GuestLoginResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %v", w.Code, err)
	}
	if resp.GetDisplayName() != "阿明" || resp.GetBalance() != ledger.NewPlayerGrant || resp.GetWsUrl() != "v1/ws" {
		t.Errorf("回應 %v", &resp)
	}
	// 登入憑證由 platform/session 簽：用途是 access、簽發者是 baccarat（別款遊戲或別種用途的憑證在這裡驗不過）。
	var c session.Claims
	err := s.cfg.Signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c)
	if err != nil || c.Sub != resp.GetPlayerId() || c.Name != "阿明" || c.Iss != "baccarat" || resp.GetExpiresAt() != c.Exp {
		t.Errorf("token 的內容 %+v（expires_at %d）%v", c, resp.GetExpiresAt(), err)
	}
	w = login(t, s, `{"displayName":"  "}`, "1.1.1.2", "")
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil || !strings.HasPrefix(resp.GetDisplayName(), "Guest-") {
		t.Errorf("清完是空的名字應給訪客名：%q %v", resp.GetDisplayName(), err)
	}
	if code := login(t, s, `{"displayName":1}`, "1.1.1.1", "").Code; code != http.StatusBadRequest {
		t.Errorf("本文不合法應回 400：%d", code)
	}
	w = login(t, s, `{"displayName":"`+strings.Repeat("長", 40)+`"}`, "1.1.1.3", "")
	if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil || utf8.RuneCountInString(resp.GetDisplayName()) != session.MaxNameRunes {
		t.Errorf("名字應截到 %d 字：%q %v", session.MaxNameRunes, resp.GetDisplayName(), err)
	}
}

// 每個來源分開限流；來源是 TCP 對端，只有受信任的代理可以用 X-Real-IP 代報。
func TestGuestLimit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		from, realIP func(i int) string
		blocked      bool
	}{
		{"同一個來源", func(int) string { return "1.1.1.1" }, func(int) string { return "" }, true},
		{"自報不同來源沒有用", func(int) string { return "1.1.1.1" }, ip, true},
		{"不同來源", ip, func(int) string { return "" }, false},
		{"代理後面的不同來源", func(int) string { return proxy }, ip, false},
		{"代理後面的同一個來源", func(int) string { return proxy }, func(int) string { return "2.2.2.2" }, true},
		{"代理沒帶來源就算同一個", func(int) string { return proxy }, func(int) string { return "" }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, _ := newServer()
			var last int
			for i := range 3 { // 上限是 2
				last = login(t, s, "{}", c.from(i), c.realIP(i)).Code
			}
			if want := map[bool]int{true: http.StatusTooManyRequests, false: http.StatusOK}[c.blocked]; last != want {
				t.Errorf("第三次得到 %d，應為 %d", last, want)
			}
		})
	}
}

func ip(i int) string { return netip.AddrFrom4([4]byte{10, 1, 1, byte(i)}).String() }

func TestReadiness(t *testing.T) {
	t.Parallel()
	code := func(s *Server, path string) int { return do(t, s, http.MethodGet, path, "", "1.1.1.1", "").Code }
	s, down := newServer()
	if code(s, "/healthz") != http.StatusOK || code(s, "/readyz") != http.StatusOK {
		t.Error("正常時應該就緒")
	}
	close(down)
	if code(s, "/readyz") != http.StatusServiceUnavailable {
		t.Error("牌桌死掉後不該就緒")
	}
	s, _ = newServer()
	s.Drain()
	if code(s, "/readyz") != http.StatusServiceUnavailable || code(s, "/healthz") != http.StatusOK {
		t.Error("排空時不該就緒，但還活著")
	}
}

func TestStatic(t *testing.T) {
	t.Parallel()
	s, _ := newServer()
	for path, want := range map[string]int{
		"/": 200, "/table": 200, "/assets/app-1.js": 200,
		"/assets/none.js": 404, "/v1/none": 404, "/metrics": 404, "/debug/pprof/": 404,
	} {
		w := do(t, s, http.MethodGet, path, "", "1.1.1.1", "")
		if w.Code != want {
			t.Errorf("%s 得到 %d，應為 %d", path, w.Code, want)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s 沒有安全標頭", path)
		}
	}
}
