//go:build integration

package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
)

// 驗收 E4：來源 IP 只在對端是 edge-caddy 時讀轉發標頭。訪客登入上限設 1，兩次登入帶不同的 X-Real-IP；
// 只有對端是受信任的代理時，兩次才會被算成不同來源。

// 經記憶體網路走正式的組裝流程（New → 公開路由）。記憶體網路的對端是文件保留位址，設定會拒收（只收本機與私有網段的單一位址），
// 所以這裡直接給位址清單；從環境變數開始的整條路由 TestRealIPFromEnvOverLoopback 驗。
func TestRealIPOnlyFromTrustedProxy(t *testing.T) {
	peer := netip.MustParseAddr(memoryNetworkPeer(t))
	notPeer := []netip.Addr{netip.MustParseAddr("10.89.0.7")}
	tests := []struct {
		name  string
		trust []netip.Addr
		want  int // 第二個來源的登入結果
	}{
		{"對端是受信任的代理：各來源分開計", []netip.Addr{peer}, http.StatusOK},
		{"對端不是設定裡的代理：偽造的標頭不採用", notPeer, http.StatusTooManyRequests},
		{"沒設定代理：標頭不採用", nil, http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.GuestPerMin = 1
			cfg.TrustedProxies = tt.trust
			a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
			if err != nil {
				t.Fatal(err)
			}
			h := startHarness(t, a)
			checkTwoSources(t, h.srv.Client(), h.srv.URL, tt.want)
		})
	}
}

// 從環境變數開始（config.Load → New → 真的本機連線）：對端是 127.0.0.1，MR_TRUSTED_PROXIES 列了它時標頭才會被採用。
func TestRealIPFromEnvOverLoopback(t *testing.T) {
	tests := []struct {
		name    string
		trusted string
		want    int
	}{
		{"設定的是對端的位址：各來源分開計", "127.0.0.1", http.StatusOK},
		{"設定的是別的位址：偽造的標頭不採用", "10.89.0.7", http.StatusTooManyRequests},
		{"沒設定代理：標頭不採用", "", http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{
				"MR_JWT_SECRET": "l3-integration-secret-0123456789abcdef", "MR_TEST_MODE": "1",
				"MR_GUEST_PER_MIN": "1", "MR_TRUSTED_PROXIES": tt.trusted,
			}
			cfg, err := config.Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if err != nil {
				t.Fatal(err)
			}
			a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
			if err != nil {
				t.Fatal(err)
			}
			a.Start(t.Context())
			srv := httptest.NewServer(a.Handler())
			t.Cleanup(func() {
				srv.Close()
				if err := a.Shutdown(context.Background()); err != nil {
					t.Errorf("shutdown: %v", err)
				}
				a.Close()
			})
			checkTwoSources(t, srv.Client(), srv.URL, tt.want)
		})
	}
}

// checkTwoSources 以兩個不同的 X-Real-IP 各登入一次：第一次一定成功，第二次的結果要是 want。
func checkTwoSources(t *testing.T, cli *http.Client, base string, want int) {
	t.Helper()
	login := func(realIP string) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/v1/auth/guest", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Real-IP", realIP)
		res, err := cli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		return res.StatusCode
	}
	if got := login("203.0.113.1"); got != http.StatusOK {
		t.Fatalf("第一次登入應成功，實際 %d", got)
	}
	if got := login("203.0.113.2"); got != want {
		t.Errorf("第二次登入 %d，要 %d", got, want)
	}
}

// memoryNetworkPeer 回傳記憶體網路上用戶端的位址，也就是伺服器看到的 TCP 對端。
func memoryNetworkPeer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.RemoteAddr)
	}))
	cli := srv.Client() // 第一次取用戶端時才會設好 srv.URL
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	ap, err := netip.ParseAddrPort(string(b))
	if err != nil {
		t.Fatalf("記憶體網路的對端位址 %q：%v", b, err)
	}
	return ap.Addr().String()
}
