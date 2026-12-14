package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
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
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

const proxy = "172.30.0.2"

func newServer(opts ...func(*Config)) (*Server, chan struct{}) {
	return newServerWS(http.NotFoundHandler(), sourcelimit.ConnConfig{PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8}, opts...)
}

// newServerWS 同 newServer，/v1/ws 交給 ws、連線上限用 conn。登入每個來源 2 次；opts 在建立之前改設定。
func newServerWS(ws http.Handler, conn sourcelimit.ConnConfig, opts ...func(*Config)) (*Server, chan struct{}) {
	signer, err := session.New("baccarat", []byte(strings.Repeat("k", 32)))
	if err != nil {
		panic(err)
	}
	guests, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: 2, Per: time.Minute, MaxKeys: 100})
	if err != nil {
		panic(err)
	}
	conns, err := sourcelimit.NewConns(conn)
	if err != nil {
		panic(err)
	}
	fails, err := NewDrillFails()
	if err != nil {
		panic(err)
	}
	down := make(chan struct{})
	cfg := Config{
		Signer: signer, WS: ws, Down: down, Clock: clock.Real{}, Guests: guests, Conns: conns, DrillFails: fails,
		Logger: slog.New(slog.DiscardHandler), Proxies: []netip.Addr{netip.MustParseAddr(proxy)},
		Web: fstest.MapFS{
			"index.html":      {Data: []byte("首頁")},
			"assets/app-1.js": {Data: []byte("程式")},
		},
	}
	for _, o := range opts {
		o(&cfg)
	}
	return New(cfg), down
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
		// IPv6 以 /64 為一個來源（platform/sourcelimit）：同一個 /64 換位址不多拿額度，不同的 /64 各算各的
		{"代理後面同一個 /64 的不同 IPv6 位址", func(int) string { return proxy }, func(i int) string { return "2001:db8:1:2::" + strconv.Itoa(i+1) }, true},
		{"代理後面不同的 /64", func(int) string { return proxy }, func(i int) string { return "2001:db8:1:" + strconv.Itoa(i+10) + "::1" }, false},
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
		"/gm/v1/balance": 404, "/gm/v1/adjust": 404, // GM 監聽的路徑（protocol §8）在公開埠不退回首頁
		// 保留的第一段不論有沒有結尾斜線、後面接什麼都不退回首頁；只是開頭相同的前端路徑照舊
		"/gm": 404, "/gm/": 404, "/debug": 404, "/debug/": 404, "/metrics/": 404, "/metrics/x": 404, "/gmail": 200, "/debugger": 200,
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

// /v1/ws 先經過每來源的連線上限（protocol.md §5.3）：票放在請求的 context 裡給處理者，來源照 clientIP
// （只有受信任的代理送來的 X-Real-IP 才採用；IPv6 以 /64 為一個來源）。
func TestWSGoesThroughSourceLimit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, from, realIP, want string }{
		{"直接連進來", "10.1.1.5", "", "10.1.1.5/32"},
		{"直接連進來自報位址沒有用", "10.1.1.5", "1.2.3.4", "10.1.1.5/32"},
		{"代理代報", proxy, "1.2.3.4", "1.2.3.4/32"},
		{"代理代報的 IPv6 歸到 /64", proxy, "2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var got string
			ws := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if tk := sourcelimit.FromContext(r.Context()); tk != nil {
					got = tk.Source().String()
				}
			})
			s, _ := newServerWS(ws, sourcelimit.ConnConfig{PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8})
			do(t, s, http.MethodGet, "/v1/ws", "", c.from, c.realIP)
			if got != c.want {
				t.Errorf("處理者拿到的來源是 %q，要 %q（沒拿到票表示 /v1/ws 沒經過連線上限）", got, c.want)
			}
		})
	}
}

// 同一個來源的同時連線超過 PerSource 時，在升級之前就回 429，處理者不會被呼叫；別的來源照常進得來。
func TestWSPerSourceRejectedBeforeUpgrade(t *testing.T) {
	t.Parallel()
	hold, entered := make(chan struct{}), make(chan struct{}, 4)
	ws := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-hold // 處理者等連線結束才回來；這裡用 hold 代表連線還活著
	})
	s, _ := newServerWS(ws, sourcelimit.ConnConfig{PerSource: 1, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8})
	done := make(chan struct{})
	go func() {
		defer close(done)
		do(t, s, http.MethodGet, "/v1/ws", "", proxy, "1.2.3.4")
	}()
	<-entered
	if code := do(t, s, http.MethodGet, "/v1/ws", "", proxy, "1.2.3.4").Code; code != http.StatusTooManyRequests {
		t.Errorf("同一個來源的第二條連線得到 %d，要 429", code)
	}
	go func() { do(t, s, http.MethodGet, "/v1/ws", "", proxy, "5.6.7.8") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Error("別的來源進不來")
	}
	close(hold)
	<-done
}
