package config

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// MR_GM_TOKEN 沒給時 GM 端點不存在（protocol.md §8）；給了要至少 32 位元組；日誌裡只看得到有沒有給，看不到值。
// GM 埠要 MR_GM_ADDR、MR_GM_TOKEN、MR_GM_PEER_NET 三個都有才開，缺一個就不開、也不報錯；
// 網段格式不對或不是整段私有時也不開、不報錯，GMSkipReason 給出要寫進警告的原因（protocol.md §8）。
func TestGMPort(t *testing.T) {
	const long = "gm-token-for-config-test-0123456789"
	const peer = "10.89.7.0/24"
	tests := []struct {
		name   string
		addr   string
		tok    string
		peer   string
		wantOn bool
		reason string // GMSkipReason 要含的字；空字串表示不寫警告
		err    error
	}{
		{"三個都沒給", "", "", "", false, "", nil},
		{"只給權杖", "", long, "", false, "MR_GM_ADDR", nil},
		{"只給位址", "10.0.0.5:9091", "", "", false, "MR_GM_TOKEN", nil},
		{"只給網段", "", "", peer, false, "MR_GM_ADDR", nil},
		{"沒給網段", "10.0.0.5:9091", long, "", false, "MR_GM_PEER_NET", nil},
		{"三個都給", "10.0.0.5:9091", long, peer, true, "", nil},
		{"主機名稱照收", "gm-baccarat-a:9091", long, peer, true, "", nil},
		{"本機", "127.0.0.1:9091", long, peer, true, "", nil},
		{"網段帶主機位元照收", "gm-baccarat-a:9091", long, "10.89.7.5/24", true, "", nil},
		{"IPv6 私有網段", "gm-baccarat-a:9091", long, "fd00:89:7::/64", true, "", nil},
		{"網段格式不對", "gm-baccarat-a:9091", long, "10.89.7.0", false, "MR_GM_PEER_NET", nil},
		{"網段是公網", "gm-baccarat-a:9091", long, "8.8.8.0/24", false, "MR_GM_PEER_NET", nil},
		{"網段只有開頭是私有", "gm-baccarat-a:9091", long, "192.168.0.0/15", false, "MR_GM_PEER_NET", nil},
		{"網段是全部位址", "gm-baccarat-a:9091", long, "0.0.0.0/0", false, "MR_GM_PEER_NET", nil},
		{"權杖太短", "10.0.0.5:9091", long[:31], peer, false, "", ErrInvalid},
		{"權杖太短、沒給位址也擋", "", long[:31], "", false, "", ErrInvalid},
		{"綁全部介面", "0.0.0.0:9091", long, peer, false, "", ErrInvalid},
		{"省略主機", ":9091", long, peer, false, "", ErrInvalid},
		{"公網位址", "8.8.8.8:9091", long, peer, false, "", ErrInvalid},
		{"沒有埠", "10.0.0.5", long, peer, false, "", ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"MR_TEST_MODE": "1"}
			for k, v := range map[string]string{"MR_GM_ADDR": tt.addr, "MR_GM_TOKEN": tt.tok, "MR_GM_PEER_NET": tt.peer} {
				if v != "" {
					env[k] = v
				}
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if c.GMEnabled() != tt.wantOn {
				t.Errorf("GMEnabled() = %v，要 %v", c.GMEnabled(), tt.wantOn)
			}
			if tt.wantOn && (c.GMAddr != tt.addr || !slices.Equal(c.GMToken, []byte(tt.tok)) || c.GMPeerNet != netip.MustParsePrefix(tt.peer).Masked()) {
				t.Errorf("GMAddr = %q、GMToken = %q、GMPeerNet = %v，要 %q、%q、%q", c.GMAddr, c.GMToken, c.GMPeerNet, tt.addr, tt.tok, tt.peer)
			}
			if r := c.GMSkipReason(); (tt.reason == "") != (r == "") || !strings.Contains(r, tt.reason) {
				t.Errorf("GMSkipReason() = %q，要含 %q", r, tt.reason)
			}
			masked := fmt.Sprint(c.Masked()...)
			if strings.Contains(masked, long) || !strings.Contains(masked, fmt.Sprint("gm_endpoints", tt.wantOn)) {
				t.Errorf("日誌的設定 %q 應只寫 GM 埠開了沒，不寫權杖", masked)
			}
		})
	}
}

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// 壓測從同一個 IP 開上百個 bot，訪客登入上限要能調高；正式環境沿用預設的每分鐘 10 次（backend.md §3）。
func TestGuestPerMinute(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want int
		err  error
	}{
		{"預設", map[string]string{"MR_TEST_MODE": "1"}, 10, nil},
		{"調高", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "100000"}, 100000, nil},
		{"零不合法", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "0"}, 0, ErrInvalid},
		{"非數字", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "x"}, 0, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(tt.env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.GuestPerMin != tt.want {
				t.Errorf("GuestPerMin = %d，要 %d", c.GuestPerMin, tt.want)
			}
		})
	}
}

const realSecret = "0123456789abcdef0123456789abcdef" // 32 位元組，測試用

// 正式模式（沒有 MR_TEST_MODE）一定要給夠長的密鑰（backend.md §3）。
func TestProductionNeedsSecret(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		err  error
	}{
		{"沒給密鑰", map[string]string{}, ErrMissing},
		{"密鑰太短", map[string]string{"MR_JWT_SECRET": "short"}, ErrInvalid},
		{"夠長", map[string]string{"MR_JWT_SECRET": realSecret}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(lookup(tt.env)); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
		})
	}
}

// 測試模式的公開預設密鑰只能在公開埠綁本機時使用：綁到對外介面時，任何人都能用公開的密鑰簽 token。
// 管理埠（/metrics、pprof）不得綁全部介面或公網位址（backend.md §3、§7）。2026-12-05 安全審查。
func TestBindAddressGuards(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		err  error
	}{
		{"測試模式＋預設密鑰＋本機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "127.0.0.1:8080"}, nil},
		{"測試模式＋預設密鑰＋localhost", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "localhost:8080"}, nil},
		{"測試模式＋預設密鑰＋IPv6 本機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "[::1]:8080"}, nil},
		{"測試模式＋預設密鑰＋全部介面", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "0.0.0.0:8080"}, ErrInvalid},
		{"測試模式＋預設密鑰＋省略主機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": ":8080"}, ErrInvalid},
		{"測試模式＋預設密鑰＋區網位址", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "192.168.1.5:8080"}, ErrInvalid},
		{"測試模式＋自己的密鑰＋區網（手機實測）", map[string]string{"MR_TEST_MODE": "1", "MR_JWT_SECRET": realSecret, "MR_ADDR": "0.0.0.0:8080"}, nil},
		{"管理埠綁全部介面", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "0.0.0.0:9090"}, ErrInvalid},
		{"管理埠省略主機", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": ":9090"}, ErrInvalid},
		{"管理埠 IPv6 全部介面", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[::]:9090"}, ErrInvalid},
		{"管理埠公網位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "8.8.8.8:9090"}, ErrInvalid},
		{"管理埠私有位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "10.0.0.5:9090"}, nil},
		{"管理埠 IPv6 私有位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[fdaa::3]:9090"}, nil},
		{"管理埠主機名（部署平台的內網名稱）", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "fly-local-6pn:9090"}, nil},
		{"管理埠格式錯誤", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "9090"}, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(lookup(tt.env)); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
		})
	}
}

// 部署在 edge-caddy 後面時，只採用它送來的 X-Real-IP（驗收 E4）。清單只放本機或私有網段的單一位址（逗號分隔），
// 其餘一律在啟動時拒絕。
func TestTrustedProxies(t *testing.T) {
	tests := []struct {
		name string
		val  string
		want []string
		err  error
	}{
		{"預設：不在代理後面", "", nil, nil},
		{"平台的 edge-caddy", "172.30.0.2", []string{"172.30.0.2"}, nil},
		{"多個位址，去空白與空項", " 172.30.0.2 , ::1 ,", []string{"172.30.0.2", "::1"}, nil},
		{"IPv4 對映的寫法當成 IPv4", "::ffff:172.30.0.2", []string{"172.30.0.2"}, nil},
		// 只收單一位址：同一個 edge 網路上還有別的專案的容器，信任整段或靠名稱解析都會讓它們自報來源。
		{"主機名", "edge-caddy", nil, ErrInvalid},
		{"網段", "172.30.0.0/24", nil, ErrInvalid},
		{"單一位址寫成網段", "172.30.0.2/32", nil, ErrInvalid},
		{"公開位址", "203.0.113.5", nil, ErrInvalid},
		{"未指定位址", "0.0.0.0", nil, ErrInvalid},
		{"帶介面代號", "fe80::1%eth0", nil, ErrInvalid},
		{"一項不合法就整份拒絕", "172.30.0.2,edge caddy", nil, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"MR_JWT_SECRET": realSecret}
			if tt.val != "" {
				env["MR_TRUSTED_PROXIES"] = tt.val
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			got := make([]string, len(c.TrustedProxies))
			for i, a := range c.TrustedProxies {
				got[i] = a.String()
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("TrustedProxies = %v，要 %v", got, tt.want)
			}
		})
	}
}
