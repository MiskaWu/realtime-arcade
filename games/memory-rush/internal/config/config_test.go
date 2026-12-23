package config

import (
	"errors"
	"fmt"
	"maps"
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

// WebSocket 的 Origin 白名單（#114 P-08）：比對是萬用字元（path.Match），寫成 `*` 等於任何網站都能替玩家開連線，
// 所以只收寫死的主機（可帶 scheme），含萬用字元就拒絕啟動；收下的清單印在啟動日誌，寫錯時看得到。
func TestAllowedOrigins(t *testing.T) {
	tests := []struct {
		name string
		val  string
		want []string
		err  error
	}{
		{"預設：只允許同源", "", nil, nil},
		{"寫死的主機，去空白與空項", " game.example , https://play.example:8443 ,", []string{"game.example", "https://play.example:8443"}, nil},
		{"星號", "*", nil, ErrInvalid},
		{"子網域萬用", "*.game.example", nil, ErrInvalid},
		{"問號", "game.exampl?", nil, ErrInvalid},
		{"字元集", "game.[a-z]xample", nil, ErrInvalid},
		{"跳脫字元", `game\.example`, nil, ErrInvalid},
		{"帶 scheme 的萬用", "https://*", nil, ErrInvalid},
		{"一項不合法就整份拒絕", "game.example,*", nil, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"MR_JWT_SECRET": realSecret}
			if tt.val != "" {
				env["MR_ALLOWED_ORIGINS"] = tt.val
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if !slices.Equal(c.AllowedOrigins, tt.want) {
				t.Errorf("AllowedOrigins = %v，要 %v", c.AllowedOrigins, tt.want)
			}
			m := c.Masked()
			i := slices.Index(m, any("allowed_origins"))
			if i < 0 || i+1 >= len(m) || m[i+1] != fmt.Sprint(tt.want) {
				t.Errorf("啟動日誌要印出白名單 allowed_origins=%v，實際 %v", tt.want, m)
			}
		})
	}
}

// 統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006；驗收 m-arcadeops-stats T2、m-ops-svclink）：沒有 MR_STATS_PORT 就不開；
// 有的話營運金鑰、edge 網段（/24 或更窄的 IPv4）、專案、位子都要給，埠不和公開埠、管理埠相同，
// 金鑰至少 32 位元組，上一把不能單獨給；憑據固定讀 /run/secrets/svc。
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
	// full 是預備站給的一整組；kv 蓋掉其中幾個（值給空字串等於沒給）。
	full := func(kv ...string) map[string]string {
		m := base("MR_STATS_PORT", "9100", "MR_OPS_KEY", key, "MR_EDGE_NET", "172.30.0.0/24", "MR_PROJECT", "arcade-next", "MR_SLOT", "a")
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(m, kv[i])
				continue
			}
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name  string
		env   map[string]string
		port  uint16
		nkeys int
		err   error
	}{
		{"都沒給就不開", base(), 0, 0, nil},
		{"預備站的一整組", full(), 9100, 1, nil},
		{"兩把金鑰", full("MR_OPS_KEY_PREVIOUS", prev), 9100, 2, nil},
		{"位子 b、更窄的網段", full("MR_SLOT", "b", "MR_EDGE_NET", "10.1.2.0/28"), 9100, 1, nil},
		{"有金鑰沒埠", base("MR_OPS_KEY", key), 0, 0, ErrMissing},
		{"有埠沒金鑰", full("MR_OPS_KEY", ""), 0, 0, ErrMissing},
		{"只給上一把", full("MR_OPS_KEY", "", "MR_OPS_KEY_PREVIOUS", prev), 0, 0, ErrMissing},
		{"金鑰太短", full("MR_OPS_KEY", "short"), 0, 0, ErrInvalid},
		{"上一把太短", full("MR_OPS_KEY_PREVIOUS", "short"), 0, 0, ErrInvalid},
		{"埠不是數字", full("MR_STATS_PORT", "stats"), 0, 0, ErrInvalid},
		{"埠是 0", full("MR_STATS_PORT", "0"), 0, 0, ErrInvalid},
		{"埠超過 65535", full("MR_STATS_PORT", "65536"), 0, 0, ErrInvalid},
		{"和公開埠相同", full("MR_STATS_PORT", "8080"), 0, 0, ErrInvalid},
		{"和管理埠相同", full("MR_STATS_PORT", "9090"), 0, 0, ErrInvalid},
		// 比埠號、不比字串（L-912）：作業系統綁的是同一個埠，啟動到一半才撞。
		{"埠號前面帶 0 也和公開埠相同", full("MR_STATS_PORT", "08080"), 0, 0, ErrInvalid},
		{"埠號前面帶 0 也和管理埠相同", full("MR_STATS_PORT", "09090"), 0, 0, ErrInvalid},
		{"公開埠寫成服務名稱", full("MR_ADDR", "127.0.0.1:http", "MR_STATS_PORT", "80"), 0, 0, ErrInvalid},
		{"沒有 edge 網段", full("MR_EDGE_NET", ""), 0, 0, ErrInvalid},
		{"edge 網段太寬", full("MR_EDGE_NET", "172.30.0.0/16"), 0, 0, ErrInvalid},
		{"edge 網段是 IPv6", full("MR_EDGE_NET", "fd00::/120"), 0, 0, ErrInvalid},
		{"edge 網段沒對齊", full("MR_EDGE_NET", "172.30.0.5/24"), 0, 0, ErrInvalid},
		{"edge 是單一位址", full("MR_EDGE_NET", "172.30.0.5"), 0, 0, ErrInvalid},
		{"edge 網段不是私有位址（雙保險：統計監聽不綁到公開網段）", full("MR_EDGE_NET", "203.0.113.0/24"), 0, 0, ErrInvalid},
		{"沒有專案", full("MR_PROJECT", ""), 0, 0, ErrMissing},
		{"沒有位子", full("MR_SLOT", ""), 0, 0, ErrInvalid},
		{"位子不認得", full("MR_SLOT", "c"), 0, 0, ErrInvalid},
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
			if c.StatsPort != tt.port || len(c.OpsKeys) != tt.nkeys {
				t.Errorf("StatsPort = %d、金鑰 %d 把，要 %d、%d 把", c.StatsPort, len(c.OpsKeys), tt.port, tt.nkeys)
			}
			if tt.port != 0 && (c.SvcBundle != SvcBundleFile || c.Project != tt.env["MR_PROJECT"] || c.Slot != tt.env["MR_SLOT"] || c.EdgeNet.String() != tt.env["MR_EDGE_NET"]) {
				t.Errorf("憑據 %q、專案 %q、位子 %q、edge %s 沒照設定", c.SvcBundle, c.Project, c.Slot, c.EdgeNet)
			}
			for _, kv := range c.Masked() {
				if s, ok := kv.(string); ok && (s == key || s == prev) {
					t.Error("Masked 不得印出營運金鑰")
				}
			}
		})
	}
}

// 部署版本（驗收 m-ops-svclink S5）：MR_BUILD_VERSION 是映像標籤（預備站是 sha- 加 7 位十六進位），統計的 build_version 維度、
// Describe、Welcome.server_build 與重播檔都用它；格式 [A-Za-z0-9._-]{1,64}，不合就不啟動；沒給時是空的（進入點退回 git 版本）。
func TestBuildVersion(t *testing.T) {
	tests := []struct {
		name, value, want string
		err               error
	}{
		{"沒給", "", "", nil},
		{"預備站的映像標籤", "sha-1a2b3c4", "sha-1a2b3c4", nil},
		{"正式版的標籤", "v1.0.1", "v1.0.1", nil},
		{"64 字元", strings.Repeat("a", 64), strings.Repeat("a", 64), nil},
		{"65 字元", strings.Repeat("a", 65), "", ErrInvalid},
		{"有空白", "sha 1a2b3c4", "", ErrInvalid},
		{"有斜線", "release/1", "", ErrInvalid},
		{"非 ASCII", "版本1", "", ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(map[string]string{"MR_TEST_MODE": "1", "MR_BUILD_VERSION": tt.value}))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.BuildVersion != tt.want {
				t.Errorf("BuildVersion = %q，要 %q", c.BuildVersion, tt.want)
			}
		})
	}
}

// 演練憑證（驗收 m-drill D1）：MR_DRILL_KEY 與輪替用的 MR_DRILL_KEY_PREVIOUS，每把至少 32 位元組；沒給就沒開演練登入。
func TestDrillKey(t *testing.T) {
	key, prev := strings.Repeat("k", 32), strings.Repeat("p", 32)
	// withStats 是開了統計監聽的一整組（營運金鑰要和統計埠一起給），再加上 kv。
	withStats := func(kv ...string) map[string]string {
		m := map[string]string{"MR_STATS_PORT": "9100", "MR_EDGE_NET": "172.30.0.0/24", "MR_PROJECT": "arcade-next", "MR_SLOT": "a"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name string
		env  map[string]string
		want int
		err  error
	}{
		{"沒給", nil, 0, nil},
		{"一把", map[string]string{"MR_DRILL_KEY": key}, 1, nil},
		{"輪替中兩把", map[string]string{"MR_DRILL_KEY": key, "MR_DRILL_KEY_PREVIOUS": prev}, 2, nil},
		{"只有上一把", map[string]string{"MR_DRILL_KEY_PREVIOUS": prev}, 0, ErrMissing},
		{"太短", map[string]string{"MR_DRILL_KEY": key[:31]}, 0, ErrInvalid},
		// 資安快審（演練那張）：同一把同時是營運金鑰與演練憑證，外洩一處兩扇門一起開。
		{"和營運金鑰相同", withStats("MR_DRILL_KEY", key, "MR_OPS_KEY", key), 0, ErrInvalid},
		{"和上一把營運金鑰相同", withStats("MR_DRILL_KEY", key, "MR_OPS_KEY", prev+"x", "MR_OPS_KEY_PREVIOUS", key), 0, ErrInvalid},
		{"上一把演練憑證和營運金鑰相同", withStats("MR_DRILL_KEY", key, "MR_DRILL_KEY_PREVIOUS", prev, "MR_OPS_KEY", prev), 0, ErrInvalid},
		{"和營運金鑰不同", withStats("MR_DRILL_KEY", key, "MR_OPS_KEY", prev), 1, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"MR_TEST_MODE": "1"}
			maps.Copy(env, tt.env)
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && len(c.DrillKeys) != tt.want {
				t.Errorf("DrillKeys 有 %d 把，要 %d", len(c.DrillKeys), tt.want)
			}
			if err == nil && strings.Contains(fmt.Sprint(c.Masked()), key) {
				t.Error("Masked 不得印出演練憑證")
			}
		})
	}
}

// GM 監聽（protocol.md §9；驗收 g-mr-gm-lookup ML9）：有 MR_GM_PORT、而且 MR_STAGE=next 才開；MR_STAGE=prod 或沒設，給了也不開、
// 其他 GM 設定都不看（只記原因）；MR_STAGE 只收 next、prod 或不設；每小時上限預設 600、天花板 3,600，不是正整數或超過就不啟動。
// 監聽的連線設定（edge 網段、專案、位子）和統計監聽共用；埠不和公開埠、管理埠、統計埠相同。
func TestGMListener(t *testing.T) {
	key := strings.Repeat("k", 33)
	base := func(kv ...string) map[string]string {
		m := map[string]string{"MR_TEST_MODE": "1"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	// full 是預備站給的一整組（沒有統計監聽）；kv 蓋掉其中幾個（值給空字串等於沒給）。
	full := func(kv ...string) map[string]string {
		m := base("MR_STAGE", "next", "MR_GM_PORT", "9200", "MR_EDGE_NET", "172.30.0.0/24", "MR_PROJECT", "arcade-next", "MR_SLOT", "a")
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(m, kv[i])
				continue
			}
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name    string
		env     map[string]string
		port    uint16
		perHour int
		skipped bool
		err     error
	}{
		{"都沒給就不開", base(), 0, 0, false, nil},
		{"只給環境不開", base("MR_STAGE", "next"), 0, 0, false, nil},
		{"正式環境沒給埠", base("MR_STAGE", "prod"), 0, 0, false, nil},
		{"預備站的一整組", full(), 9200, DefaultGMLookupsPerHour, false, nil},
		{"和統計監聽一起開", full("MR_STATS_PORT", "9100", "MR_OPS_KEY", key), 9200, DefaultGMLookupsPerHour, false, nil},
		{"每小時上限調低", full("MR_GM_LOOKUPS_PER_HOUR", "1"), 9200, 1, false, nil},
		{"每小時上限到天花板", full("MR_GM_LOOKUPS_PER_HOUR", "3600"), 9200, MaxGMLookupsPerHour, false, nil},
		{"每小時上限超過天花板", full("MR_GM_LOOKUPS_PER_HOUR", "3601"), 0, 0, false, ErrInvalid},
		{"每小時上限是 0", full("MR_GM_LOOKUPS_PER_HOUR", "0"), 0, 0, false, ErrInvalid},
		{"每小時上限是負數", full("MR_GM_LOOKUPS_PER_HOUR", "-1"), 0, 0, false, ErrInvalid},
		{"每小時上限不是數字", full("MR_GM_LOOKUPS_PER_HOUR", "many"), 0, 0, false, ErrInvalid},
		{"正式環境給了埠也不開，其他 GM 設定都不看", full("MR_STAGE", "prod", "MR_GM_LOOKUPS_PER_HOUR", "many", "MR_PROJECT", ""), 0, 0, true, nil},
		{"沒設環境當正式，不開", full("MR_STAGE", "", "MR_GM_LOOKUPS_PER_HOUR", "many"), 0, 0, true, nil},
		{"環境寫錯就不啟動", base("MR_STAGE", "staging"), 0, 0, false, ErrInvalid},
		{"環境大寫也不收", full("MR_STAGE", "NEXT"), 0, 0, false, ErrInvalid},
		{"埠不是數字", full("MR_GM_PORT", "gm"), 0, 0, false, ErrInvalid},
		{"埠是 0", full("MR_GM_PORT", "0"), 0, 0, false, ErrInvalid},
		{"埠超過 65535", full("MR_GM_PORT", "65536"), 0, 0, false, ErrInvalid},
		{"和公開埠相同", full("MR_GM_PORT", "8080"), 0, 0, false, ErrInvalid},
		{"和管理埠相同", full("MR_GM_PORT", "09090"), 0, 0, false, ErrInvalid},
		{"和統計埠相同", full("MR_GM_PORT", "9100", "MR_STATS_PORT", "9100", "MR_OPS_KEY", key), 0, 0, false, ErrInvalid},
		{"沒有專案", full("MR_PROJECT", ""), 0, 0, false, ErrMissing},
		{"沒有 edge 網段", full("MR_EDGE_NET", ""), 0, 0, false, ErrInvalid},
		{"edge 網段不是私有位址", full("MR_EDGE_NET", "203.0.113.0/24"), 0, 0, false, ErrInvalid},
		{"沒有位子", full("MR_SLOT", ""), 0, 0, false, ErrInvalid},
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
			if c.GMPort != tt.port || c.GMLookupsPerHour != tt.perHour || (c.GMSkipped != "") != tt.skipped {
				t.Errorf("GMPort = %d、每小時 %d、不開的原因 %q，要 %d、%d、有原因 %v", c.GMPort, c.GMLookupsPerHour, c.GMSkipped, tt.port, tt.perHour, tt.skipped)
			}
			if tt.port != 0 && (c.SvcBundle != SvcBundleFile || c.Project != tt.env["MR_PROJECT"] || c.Slot != tt.env["MR_SLOT"] || c.EdgeNet.String() != tt.env["MR_EDGE_NET"]) {
				t.Errorf("憑據 %q、專案 %q、位子 %q、edge %s 沒照設定", c.SvcBundle, c.Project, c.Slot, c.EdgeNet)
			}
			if !slices.Contains(c.Masked(), any("gm_port")) || !slices.Contains(c.Masked(), any("stage")) {
				t.Error("啟動日誌要記 GM 埠與環境")
			}
		})
	}
}
