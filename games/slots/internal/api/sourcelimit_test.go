package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/keyring"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// looseConns 是不會擋到單元測試的每來源連線上限。
var looseConns = sourcelimit.ConnConfig{PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8}

// mustRate 是每來源的速率表：每分鐘 burst 次。設定是常數，建不起來是測試寫錯。
func mustRate(burst int) *sourcelimit.Rate {
	r, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: burst, Per: time.Minute, MaxKeys: 100})
	if err != nil {
		panic(err)
	}
	return r
}

// mustConns 是 /v1/ws 的每來源連線上限。
func mustConns(cfg sourcelimit.ConnConfig) *sourcelimit.Conns {
	c, err := sourcelimit.NewConns(cfg)
	if err != nil {
		panic(err)
	}
	return c
}

const proxyPeer, otherPeer = "10.89.0.2:41000", "10.89.0.3:41000"

// wsServer 起一個 /v1/ws 由 ws 處理、只信任 proxyPeer 的路由。
func wsServer(ws http.Handler, conn sourcelimit.ConnConfig) http.Handler {
	return New(Config{
		Signer: fakeSigner{}, WS: ws, Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler),
		Guests: mustRate(10), DrillFails: mustRate(drillFailsPerMin), Conns: mustConns(conn), Proxies: []netip.Addr{netip.MustParseAddr("10.89.0.2")},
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

// 驗收 CS3：/v1/ws 經過每來源上限（game-rules §16，#114 P-01）：處理者拿得到票，來源照驗收 E4 取，IPv6 歸到 /64。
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
			wsGet(t, wsServer(ws, looseConns), c.peer, c.realIP)
			if got != c.want {
				t.Errorf("處理者拿到的來源是 %q，要 %q（沒拿到票表示 /v1/ws 沒經過連線上限）", got, c.want)
			}
		})
	}
}

// 驗收 CS5：同一個來源的同時連線超過 PerSource 時，在升級之前就回 429，處理者不會被呼叫；別的來源照常進得來。
// 改壞時（沒經過連線上限）第二條會進到處理者：用 select 讓它 5 秒內就失敗，不會卡住。
func TestWSPerSourceRejectedBeforeUpgrade(t *testing.T) {
	t.Parallel()
	hold, entered := make(chan struct{}), make(chan struct{}, 4)
	ws := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-hold // 處理者等連線結束才回來；這裡用 hold 代表連線還活著
	})
	h := wsServer(ws, sourcelimit.ConnConfig{PerSource: 1, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8})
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

// 驗收 CS4：訪客登入的限流和連線上限同一個鍵（P-02）：同一個 /64 的不同 IPv6 位址共用一份額度，不同的 /64 各自一份。
func TestGuestLimitIPv6Keyed64(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, second string
		want         int
	}{
		{"同一個 /64 的不同位址", "[2001:db8:1:2:ffff::2]:1", http.StatusTooManyRequests},
		{"不同的 /64", "[2001:db8:1:3::1]:1", http.StatusOK},
	} {
		h := newServer(nil).Handler() // 每分鐘 1 次
		if w := login(t, h, "[2001:db8:1:2::1]:1", "", ""); w.Code != http.StatusOK {
			t.Fatalf("%s：第一次登入 %d", c.name, w.Code)
		}
		if w := login(t, h, c.second, "", ""); w.Code != c.want {
			t.Errorf("%s：第二次登入 %d，要 %d", c.name, w.Code, c.want)
		}
	}
}

// 驗收 CS4：演練登入的失敗次數也以來源為鍵（game-rules §16）：同一個 /64 換位址不能重新拿到 10 次，
// 失敗到上限之後同一個 /64 連正確的憑證也擋（404）；別的 /64 照常。
func TestDrillFailsIPv6Keyed64(t *testing.T) {
	t.Parallel()
	h := newServer(func(c *Config) { c.Drill = keyring.New([]byte(drillKey)) }).Handler()
	for i := range 10 {
		peer := []string{"[2001:db8:1:2::1]:1", "[2001:db8:1:2::2]:1"}[i%2] // 同一個 /64 輪流換位址
		if w := drillLogin(t, h, peer, "Bearer wrong", "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
			t.Fatalf("第 %d 次失敗：%d", i+1, w.Code)
		}
	}
	if w := drillLogin(t, h, "[2001:db8:1:2:ffff::9]:1", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
		t.Errorf("同一個 /64 失敗 10 次之後，換一個位址帶正確的憑證得到 %d，要 404", w.Code)
	}
	if w := drillLogin(t, h, "[2001:db8:1:3::1]:1", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
		t.Errorf("別的 /64 帶正確的憑證得到 %d，要 200", w.Code)
	}
}
