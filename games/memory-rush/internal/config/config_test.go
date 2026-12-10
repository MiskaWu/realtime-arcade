package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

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
		{"管理埠 localhost", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "localhost:9090"}, nil},
		{"管理埠 IPv4 對映的本機", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[::ffff:127.0.0.1]:9090"}, nil},
		// 主機只收 IP 字面值（同統計埠）：名稱與縮寫綁到哪裡，啟動時驗不到。
		{"管理埠主機名", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "fly-local-6pn:9090"}, ErrInvalid},
		{"管理埠縮寫 0", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "0:9090"}, ErrInvalid},
		{"管理埠縮寫 0x0", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "0x0:9090"}, ErrInvalid},
		{"管理埠 IPv4 對映的全部介面", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[::ffff:0.0.0.0]:9090"}, ErrInvalid},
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

// 統計監聽埠與營運金鑰（platform/opsmetrics/SPEC.md §2；驗收 m-arcadeops-stats T2）：兩個一起給才開，
// 只綁本機或私有網段、不和公開埠與管理埠共用，金鑰至少 32 位元組，上一把不能單獨給。
func TestStatsListener(t *testing.T) {
	key := strings.Repeat("k", 33) // 33 位元組；明顯是假的值，秘密掃描不會當成金鑰
	prev := strings.Repeat("p", 32)
	base := func(kv ...string) map[string]string {
		m := map[string]string{"MR_TEST_MODE": "1"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name  string
		env   map[string]string
		addr  string
		nkeys int
		err   error
	}{
		{"都沒給就不開", base(), "", 0, nil},
		{"本機加金鑰", base("MR_STATS_ADDR", "127.0.0.1:9091", "MR_OPS_KEY", key), "127.0.0.1:9091", 1, nil},
		{"私有網段加兩把金鑰", base("MR_STATS_ADDR", "10.0.0.5:9091", "MR_OPS_KEY", key, "MR_OPS_KEY_PREVIOUS", prev), "10.0.0.5:9091", 2, nil},
		{"localhost", base("MR_STATS_ADDR", "localhost:9091", "MR_OPS_KEY", key), "localhost:9091", 1, nil},
		{"IPv4 對映的本機", base("MR_STATS_ADDR", "[::ffff:127.0.0.1]:9091", "MR_OPS_KEY", key), "[::ffff:127.0.0.1]:9091", 1, nil},
		// 主機只收 IP 字面值：名稱與「0」這類縮寫綁到哪裡由解析器與作業系統決定（系統解析器會把 0:port 綁到所有介面）。
		{"主機名", base("MR_STATS_ADDR", "memoryrush:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"公網網域", base("MR_STATS_ADDR", "example.com:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"縮寫 0", base("MR_STATS_ADDR", "0:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"縮寫 0.0", base("MR_STATS_ADDR", "0.0:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"縮寫 0x0", base("MR_STATS_ADDR", "0x0:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"縮寫 00", base("MR_STATS_ADDR", "00:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"IPv4 對映的公網位址", base("MR_STATS_ADDR", "[::ffff:8.8.8.8]:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"有埠沒金鑰", base("MR_STATS_ADDR", "127.0.0.1:9091"), "", 0, ErrMissing},
		{"有金鑰沒埠", base("MR_OPS_KEY", key), "", 0, ErrMissing},
		{"只給上一把", base("MR_STATS_ADDR", "127.0.0.1:9091", "MR_OPS_KEY_PREVIOUS", prev), "", 0, ErrMissing},
		{"金鑰太短", base("MR_STATS_ADDR", "127.0.0.1:9091", "MR_OPS_KEY", "short"), "", 0, ErrInvalid},
		{"上一把太短", base("MR_STATS_ADDR", "127.0.0.1:9091", "MR_OPS_KEY", key, "MR_OPS_KEY_PREVIOUS", "short"), "", 0, ErrInvalid},
		{"綁全部介面", base("MR_STATS_ADDR", ":9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"綁 0.0.0.0", base("MR_STATS_ADDR", "0.0.0.0:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"綁公網位址", base("MR_STATS_ADDR", "8.8.8.8:9091", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"和公開埠相同", base("MR_STATS_ADDR", "127.0.0.1:8080", "MR_OPS_KEY", key), "", 0, ErrInvalid},
		{"和管理埠相同", base("MR_STATS_ADDR", "127.0.0.1:9090", "MR_OPS_KEY", key), "", 0, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(tt.env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if c.StatsAddr != tt.addr || len(c.OpsKeys) != tt.nkeys {
				t.Errorf("StatsAddr = %q、金鑰 %d 把，要 %q、%d 把", c.StatsAddr, len(c.OpsKeys), tt.addr, tt.nkeys)
			}
			for _, kv := range c.Masked() {
				if s, ok := kv.(string); ok && (s == key || s == prev) {
					t.Error("Masked 不得印出營運金鑰")
				}
			}
		})
	}
}
