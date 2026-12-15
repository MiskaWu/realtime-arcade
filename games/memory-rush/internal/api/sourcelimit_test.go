package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// looseConns 是不會擋到單元測試的每來源連線上限。
var looseConns = sourcelimit.ConnConfig{PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8}

// testGuests 是訪客登入的每來源限流：每分鐘 burst 次（protocol.md §4）。
func testGuests(t *testing.T, burst int) *sourcelimit.Rate {
	t.Helper()
	r, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: burst, Per: time.Minute, MaxKeys: 100})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// testConns 是 /v1/ws 的每來源連線上限。
func testConns(t *testing.T, cfg sourcelimit.ConnConfig) *sourcelimit.Conns {
	t.Helper()
	c, err := sourcelimit.NewConns(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// wsServer 起一個 /v1/ws 由 ws 處理、經 proxyOnly 代理的路由。
func wsServer(t *testing.T, ws http.Handler, conn sourcelimit.ConnConfig) http.Handler {
	t.Helper()
	return New(Config{
		Signer: testSigner(t), Matcher: &fakeMatcher{ticket: match.Ticket{RoomID: "room-1", MatchID: "match-1"}},
		Store: &countingStore{Memory: store.NewMemory()}, WS: ws, Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler),
		Guests: testGuests(t, 10), Conns: testConns(t, conn), Proxies: proxyOnly,
	}).Handler()
}

// wsGet 從 peer 打一次 GET /v1/ws（realIP 非空時帶 X-Real-IP），回狀態碼。
func wsGet(t *testing.T, h http.Handler, peer, realIP string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/ws", http.NoBody)
	req.RemoteAddr = peer
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// /v1/ws 經過每來源上限（protocol.md §5，#114 P-01）：處理者拿得到票，來源照驗收 E4 取，IPv6 歸到 /64。
func TestWSGoesThroughSourceLimit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, peer, realIP, want string }{
		{"直接連進來", otherPeer, "", "10.89.0.3/32"},
		{"直接連進來自報位址沒有用", otherPeer, "203.0.113.1", "10.89.0.3/32"},
		{"代理代報", proxyPeer, "203.0.113.1", "203.0.113.1/32"},
		{"代理代報的 IPv6 歸到 /64", proxyPeer, "2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var got string
			ws := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				if tk := sourcelimit.FromContext(r.Context()); tk != nil {
					got = tk.Source().String()
				}
			})
			wsGet(t, wsServer(t, ws, looseConns), c.peer, c.realIP)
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
	h := wsServer(t, ws, sourcelimit.ConnConfig{PerSource: 1, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8})
	done := make(chan struct{})
	go func() {
		defer close(done)
		wsGet(t, h, proxyPeer, "203.0.113.1")
	}()
	<-entered
	second := make(chan int, 1)
	go func() { second <- wsGet(t, h, proxyPeer, "203.0.113.1") }()
	select {
	case code := <-second:
		if code != http.StatusTooManyRequests {
			t.Errorf("同一個來源的第二條連線得到 %d，要 429", code)
		}
	case <-entered:
		t.Error("同一個來源的第二條連線進到了處理者，要在升級之前回 429")
	case <-time.After(5 * time.Second):
		t.Error("同一個來源的第二條連線沒有回應")
	}
	go func() { wsGet(t, h, proxyPeer, "203.0.113.2") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Error("別的來源進不來")
	}
	close(hold)
	<-done
}

// 登入限流的鍵和連線上限相同（P-02）：同一個 /64 的不同 IPv6 位址共用一份額度，不同的 /64 各自一份。
func TestGuestLimitIPv6Keyed64(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		first, second string
		want          int
	}{
		{"同一個 /64 的不同位址", "2001:db8:1:2::1", "2001:db8:1:2:ffff::2", http.StatusTooManyRequests},
		{"不同的 /64", "2001:db8:1:2::1", "2001:db8:1:3::1", http.StatusOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			login := guestLogin(t, proxyOnly, slog.New(slog.DiscardHandler))
			if got := login(guestReq{proxyPeer, []string{c.first}}.request(t)); got != http.StatusOK {
				t.Fatalf("第一次登入 %d", got)
			}
			if got := login(guestReq{proxyPeer, []string{c.second}}.request(t)); got != c.want {
				t.Errorf("第二次登入 %d，要 %d", got, c.want)
			}
		})
	}
}
