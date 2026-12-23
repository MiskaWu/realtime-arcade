package config

import (
	"errors"
	"slices"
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
		// 主機名與「0」綁到哪裡由解析與作業系統決定，設定檢查驗不到；部署一律給 IP 字面值（lessons L-805）。
		{"管理埠主機名", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "fly-local-6pn:9090"}, ErrInvalid},
		{"管理埠網域名稱", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "example.com:9090"}, ErrInvalid},
		{"管理埠數字縮寫 0", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "0:9090"}, ErrInvalid},
		{"管理埠對映的公網位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[::ffff:8.8.8.8]:9090"}, ErrInvalid},
		{"管理埠 localhost", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "localhost:9090"}, nil},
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

// 每來源的連線上限（protocol.md §5.3，platform/sourcelimit）：預設是正式值；L3 與演練的用戶端都從同一個位址連，
// 要能調高（同 MR_GUEST_PER_MIN）；區塊的不得大於全站的。
func TestConnLimits(t *testing.T) {
	prod := ConnLimits{PerSource: 16, Pending: 1024, MaxSources: 128, BlockPending: 128, BlockSources: 16}
	env := func(kv ...string) map[string]string {
		m := map[string]string{"MR_TEST_MODE": "1"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name string
		env  map[string]string
		want ConnLimits
		err  error
	}{
		{"預設是正式值", env(), prod, nil},
		{
			"全部調高", env("MR_CONN_PER_SOURCE", "100000", "MR_CONN_PENDING", "90000", "MR_CONN_MAX_SOURCES", "80000",
				"MR_CONN_BLOCK_PENDING", "70000", "MR_CONN_BLOCK_SOURCES", "60000"),
			ConnLimits{PerSource: 100000, Pending: 90000, MaxSources: 80000, BlockPending: 70000, BlockSources: 60000},
			nil,
		},
		{"零不合法", env("MR_CONN_PER_SOURCE", "0"), ConnLimits{}, ErrInvalid},
		{"負數不合法", env("MR_CONN_PENDING", "-1"), ConnLimits{}, ErrInvalid},
		{"非數字", env("MR_CONN_MAX_SOURCES", "x"), ConnLimits{}, ErrInvalid},
		{"區塊的未完成握手大於全站的", env("MR_CONN_BLOCK_PENDING", "1025"), ConnLimits{}, ErrInvalid},
		{"區塊的來源數大於全站的", env("MR_CONN_BLOCK_SOURCES", "129"), ConnLimits{}, ErrInvalid},
		{
			"區塊等於全站照收", env("MR_CONN_BLOCK_PENDING", "1024", "MR_CONN_BLOCK_SOURCES", "128"),
			ConnLimits{PerSource: 16, Pending: 1024, MaxSources: 128, BlockPending: 1024, BlockSources: 128},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(tt.env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.Conn != tt.want {
				t.Errorf("Conn = %+v，要 %+v", c.Conn, tt.want)
			}
		})
	}
	// 啟動日誌的設定摘要寫出實際的值，營運看得到正式環境用的是哪一組
	c, err := Load(lookup(env()))
	if err != nil {
		t.Fatal(err)
	}
	m := c.Masked()
	for k, want := range map[string]int{"conn_per_source": 16, "conn_pending": 1024, "conn_max_sources": 128, "conn_block_pending": 128, "conn_block_sources": 16} {
		i := slices.Index(m, any(k))
		if i < 0 || i+1 >= len(m) || m[i+1] != any(want) {
			t.Errorf("設定摘要的 %s 要是 %d：%v", k, want, m)
		}
	}
}

// 驗收 HS2：每來源上限從 4 調成 16（擁有者 2026-12-15 拍板）時，最壞的連線總數 Pending + MaxSources × PerSource
// （platform/sourcelimit 保證 4）維持調整前的 3072 條：每條連線佔多少記憶體還沒量過，只調高 PerSource 上界會跟著變 4 倍，
// 所以來源數同步調低。區塊的兩個值維持全站的 1/8（要占滿全站得有 8 個區塊）。要調高任何一個，先量每條連線的記憶體、
// 確認容器裝得下，再改這裡的上界。
func TestConnLimitsKeepMemoryBound(t *testing.T) {
	t.Parallel()
	const maxConns = 3072 // 容器 128 MB（GOMEMLIMIT 96 MiB）；platform/sourcelimit README「建議值」
	c, err := Load(lookup(map[string]string{"MR_TEST_MODE": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	l := c.Conn
	if total := l.Pending + l.MaxSources*l.PerSource; total > maxConns {
		t.Errorf("預設的最壞連線總數 %d + %d × %d = %d，超過 %d：調高每來源上限要同步調低來源數", l.Pending, l.MaxSources, l.PerSource, total, maxConns)
	}
	if l.BlockSources*8 != l.MaxSources || l.BlockPending*8 != l.Pending {
		t.Errorf("區塊的值要是全站的 1/8：來源數 %d／%d、未完成握手 %d／%d", l.BlockSources, l.MaxSources, l.BlockPending, l.Pending)
	}
}

// 同一區塊的座位上限（table.md §1、§3 SEATS_PER_BLOCK）：正式環境不給、用規格值（0 表示沒給，app 換成牌桌的常數）；
// 演練與本機多 bot 都從同一個位址連，要能調高。給了就要是正整數；上界（全桌座位數）由 app 檢查。
func TestSeatsPerBlock(t *testing.T) {
	tests := []struct {
		name string
		v    string
		want int
		err  error
	}{
		{"沒給是 0（用規格值）", "", 0, nil},
		{"調高", "100", 100, nil},
		{"一照收", "1", 1, nil},
		{"零不合法", "0", 0, ErrInvalid},
		{"負數不合法", "-1", 0, ErrInvalid},
		{"非數字", "x", 0, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"MR_TEST_MODE": "1"}
			if tt.v != "" {
				env["MR_SEATS_PER_BLOCK"] = tt.v
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.SeatsPerBlock != tt.want {
				t.Errorf("SeatsPerBlock = %d，要 %d", c.SeatsPerBlock, tt.want)
			}
			if err == nil {
				m := c.Masked()
				i := slices.Index(m, any("seats_per_block"))
				if i < 0 || i+1 >= len(m) {
					t.Fatalf("設定摘要沒有 seats_per_block：%v", m)
				}
				if want := map[bool]any{true: "規格值", false: tt.want}[tt.want == 0]; m[i+1] != want {
					t.Errorf("設定摘要的 seats_per_block = %v，要 %v", m[i+1], want)
				}
			}
		})
	}
}

// 允許來源清單（MR_ALLOWED_ORIGINS，#114 的 P-08）：會放行任何網站的樣式（`*` 之類）與寫錯的樣式都讓伺服器不啟動；
// 正常的網域、萬用子網域照收。啟動日誌的設定摘要寫出清單，沒給時寫「只允許同源」，營運看得到正式環境放行了誰。
func TestAllowedOrigins(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, origins string
		want          []string
		summary       string
		err           error
	}{
		{"沒給只允許同源", "", nil, "只允許同源", nil},
		{"網域、萬用子網域、帶埠號", " app.example.com, *.Example.com ,localhost:5173", []string{"app.example.com", "*.Example.com", "localhost:5173"}, "app.example.com,*.Example.com,localhost:5173", nil},
		{"帶協定的網域", "https://app.example.com", []string{"https://app.example.com"}, "https://app.example.com", nil},
		{"星號", "*", nil, "", ErrInvalid},
		{"混在正常的網域裡", "app.example.com,*", nil, "", ErrInvalid},
		{"任何有點的主機", "*.*", nil, "", ErrInvalid},
		{"任何主機帶任何埠", "*:*", nil, "", ErrInvalid},
		{"問號加星號", "?*", nil, "", ErrInvalid},
		{"帶協定的星號", "*://*", nil, "", ErrInvalid},
		{"https 的任何主機", "https://*", nil, "", ErrInvalid},
		{"任何網域的頂級網域", "*.invalid", nil, "", ErrInvalid},
		{"寫錯的樣式", "[app.example.com", nil, "", ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load(lookup(map[string]string{"MR_TEST_MODE": "1", "MR_ALLOWED_ORIGINS": tt.origins}))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if !slices.Equal(c.AllowedOrigins, tt.want) {
				t.Errorf("AllowedOrigins = %q，要 %q", c.AllowedOrigins, tt.want)
			}
			m := c.Masked()
			i := slices.Index(m, any("allowed_origins"))
			if i < 0 || i+1 >= len(m) || m[i+1] != any(tt.summary) {
				t.Errorf("設定摘要的 allowed_origins 要是 %q：%v", tt.summary, m)
			}
		})
	}
}
