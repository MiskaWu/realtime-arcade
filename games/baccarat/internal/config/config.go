// Package config 從 MR_ 前綴的環境變數讀設定。和搶記憶體用同一組名字：兩款跑在同一份映像裡，MR_ADDR 等由映像給。
// 規則數值不是設定，在 games/baccarat/internal/sim/rules。第一版的積分在記憶體裡，不讀 MR_DATABASE_URL。
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Config 是伺服器的全部設定。
type Config struct {
	Addr            string     // 公開埠
	AdminAddr       string     // 管理埠（/metrics、/debug/pprof），只綁本機或私有網段
	JWTSecret       []byte     // 至少 32 位元組
	WebDir          string     // 非空時由同一個伺服器提供前端靜態檔
	TestMode        bool       // 公開埠綁本機時允許預設密鑰
	GuestPerMin     int        // 每個來源每分鐘的訪客登入上限（來源：IPv4 單一位址、IPv6 一個 /64）
	Conn            ConnLimits // 每來源的連線上限（protocol.md §5.3）
	SeatsPerSource  int        // 同一來源在同一桌最多幾位玩家（table.md §1、§3 SEATS_PER_SOURCE）；上界（全桌座位數）由 app 檢查
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	StatsAddr       string       // 營運統計的監聽埠；空 = 不開
	OpsKeys         [][]byte     // 營運金鑰：目前與上一把（輪替）
}

// ConnLimits 是 /v1/ws 的每來源連線上限（protocol.md §5.3；欄位與順序同 platform/sourcelimit 的 ConnConfig，app 直接轉型）。
// 區塊是 IPv4 /24、IPv6 /48。
type ConnLimits struct {
	PerSource    int // 同一個來源同時幾條連線（含還沒送 Hello 的）
	Pending      int // 全站還沒完成握手的連線
	MaxSources   int // 全站有完成握手的連線的來源數
	BlockPending int // 同一個區塊還沒完成握手的連線
	BlockSources int // 同一個區塊有完成握手的連線的來源數
}

// minKeyBytes 是營運金鑰最少的位元組數（platform/opsmetrics/SPEC.md §2：至少 32 位元組的隨機值）。
const minKeyBytes = 32

// 讀設定時的錯誤。
var (
	ErrMissing = errors.New("缺少必要設定")
	ErrInvalid = errors.New("設定值不合法")
)

// testSecret 只在 MR_TEST_MODE=1 且沒給密鑰時使用。
const testSecret = "baccarat-test-mode-secret-do-not-use-in-prod"

// Load 以 lookup（通常是 os.LookupEnv）讀設定並驗證。
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(k, def string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return def
	}
	c := Config{
		Addr:      get("MR_ADDR", "127.0.0.1:8080"),
		AdminAddr: get("MR_ADMIN_ADDR", "127.0.0.1:9090"),
		WebDir:    get("MR_WEB_DIR", ""),
		TestMode:  get("MR_TEST_MODE", "") == "1",
	}
	var err error
	// 排空最長約 20 秒（table.md §10）。
	if c.ShutdownTimeout, err = ms(get("MR_SHUTDOWN_TIMEOUT_MS", "30000")); err != nil {
		return c, fmt.Errorf("MR_SHUTDOWN_TIMEOUT_MS: %w", err)
	}
	if c.GuestPerMin, err = strconv.Atoi(get("MR_GUEST_PER_MIN", "10")); err != nil || c.GuestPerMin < 1 {
		return c, fmt.Errorf("MR_GUEST_PER_MIN: %w", ErrInvalid)
	}
	// 正式環境不給、用預設 2；演練與本機多 bot 都從同一個位址連，用它調高（同 MR_GUEST_PER_MIN）
	if c.SeatsPerSource, err = strconv.Atoi(get("MR_SEATS_PER_SOURCE", "2")); err != nil || c.SeatsPerSource < 1 {
		return c, fmt.Errorf("MR_SEATS_PER_SOURCE 要是正整數: %w", ErrInvalid)
	}
	if c.Conn, err = loadConn(get); err != nil {
		return c, err
	}
	c.AllowedOrigins = list(get("MR_ALLOWED_ORIGINS", ""))
	// 部署在 edge-caddy 後面時，只有它送來的 X-Real-IP 才採用（驗收 E4）。
	if c.TrustedProxies, err = parseProxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	if err := checkInternalAddr(c.AdminAddr); err != nil {
		return c, fmt.Errorf("MR_ADMIN_ADDR %q 的主機只收本機或私有網段的 IP 字面值，或 localhost: %w", c.AdminAddr, err)
	}
	if err := c.loadStats(get); err != nil {
		return c, err
	}
	secret := get("MR_JWT_SECRET", "")
	if secret == "" && c.TestMode {
		// 預設密鑰寫在公開的原始碼裡：綁到對外介面時，任何人都能簽 token。
		if !isLoopback(c.Addr) {
			return c, fmt.Errorf("MR_TEST_MODE 的預設密鑰只能在 MR_ADDR 綁本機時使用（%s），對外請給 MR_JWT_SECRET: %w", c.Addr, ErrInvalid)
		}
		secret = testSecret
	}
	if secret == "" {
		return c, fmt.Errorf("MR_JWT_SECRET: %w", ErrMissing)
	}
	if len(secret) < 32 {
		return c, fmt.Errorf("MR_JWT_SECRET 至少 32 位元組: %w", ErrInvalid)
	}
	c.JWTSecret = []byte(secret)
	return c, nil
}

// loadStats 讀營運統計的設定（RULES.md「營運統計」）。統計監聽埠只綁本機或私有網段，不與公開埠、管理埠共用；
// 網路層的隔離不由本專案單獨掌控，所以金鑰一定要有。
func (c *Config) loadStats(get func(k, def string) string) error {
	cur, prev := get("MR_OPS_KEY", ""), get("MR_OPS_KEY_PREVIOUS", "")
	if cur == "" && prev != "" {
		return fmt.Errorf("給了 MR_OPS_KEY_PREVIOUS 卻沒有 MR_OPS_KEY: %w", ErrMissing)
	}
	for _, k := range []string{cur, prev} {
		if k != "" {
			if len(k) < minKeyBytes {
				return fmt.Errorf("MR_OPS_KEY 與 MR_OPS_KEY_PREVIOUS 至少 %d 位元組: %w", minKeyBytes, ErrInvalid)
			}
			c.OpsKeys = append(c.OpsKeys, []byte(k))
		}
	}
	c.StatsAddr = get("MR_STATS_ADDR", "")
	switch {
	case c.StatsAddr == "" && len(c.OpsKeys) > 0:
		return fmt.Errorf("給了 MR_OPS_KEY 卻沒有 MR_STATS_ADDR: %w", ErrMissing)
	case c.StatsAddr == "":
		return nil
	case len(c.OpsKeys) == 0:
		return fmt.Errorf("MR_STATS_ADDR 要配 MR_OPS_KEY: %w", ErrMissing)
	case c.StatsAddr == c.Addr || c.StatsAddr == c.AdminAddr:
		return fmt.Errorf("MR_STATS_ADDR 不得與 MR_ADDR、MR_ADMIN_ADDR 相同: %w", ErrInvalid)
	}
	if err := checkInternalAddr(c.StatsAddr); err != nil {
		return fmt.Errorf("MR_STATS_ADDR %q 的主機只收本機或私有網段的 IP 字面值，或 localhost: %w", c.StatsAddr, err)
	}
	return nil
}

// loadConn 讀每來源的連線上限。預設是正式值（protocol.md §5.3）；L3 與演練的用戶端都從同一個位址連，
// 用環境變數調高（同 MR_GUEST_PER_MIN）。區塊的不得大於全站的。
func loadConn(get func(k, def string) string) (ConnLimits, error) {
	var l ConnLimits
	for _, f := range []struct {
		key, def string
		dst      *int
	}{
		{"MR_CONN_PER_SOURCE", "4", &l.PerSource},
		{"MR_CONN_PENDING", "1024", &l.Pending},
		{"MR_CONN_MAX_SOURCES", "512", &l.MaxSources},
		{"MR_CONN_BLOCK_PENDING", "128", &l.BlockPending},
		{"MR_CONN_BLOCK_SOURCES", "64", &l.BlockSources},
	} {
		v, err := strconv.Atoi(get(f.key, f.def))
		if err != nil || v < 1 {
			return l, fmt.Errorf("%s 要是正整數: %w", f.key, ErrInvalid)
		}
		*f.dst = v
	}
	if l.BlockPending > l.Pending || l.BlockSources > l.MaxSources {
		return l, fmt.Errorf("MR_CONN_BLOCK_PENDING、MR_CONN_BLOCK_SOURCES 不得大於全站的 MR_CONN_PENDING、MR_CONN_MAX_SOURCES: %w", ErrInvalid)
	}
	return l, nil
}

// isLoopback 回報 host:port 是否綁在本機（localhost、127.0.0.0/8、::1）。
func isLoopback(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.IsLoopback()
}

// checkInternalAddr 檢查管理埠與統計監聽埠的位址：主機只收 IP 字面值或 localhost，而且要是本機或私有網段。
// 名稱與「0」這類縮寫綁到哪裡由解析與作業系統決定，這裡驗不到，一律拒絕（看不懂的輸入不放行）；
// 實際綁到的位址由 app.Serve 在開始服務前再驗一次（lessons L-805）。
func checkInternalAddr(addr string) error {
	h, _, err := net.SplitHostPort(addr)
	if err != nil || h == "" {
		return ErrInvalid
	}
	if h == "localhost" {
		return nil
	}
	if ip, err := netip.ParseAddr(h); err != nil || !InternalHost(ip) {
		return ErrInvalid
	}
	return nil
}

// InternalHost 是管理埠、統計監聽埠與受信任的反向代理可以用的位址：本機或私有網段（IPv4 對映的位址先還原）。
// 設定檢查與開始服務前對實際位址的檢查（app.Serve）共用這一個判斷。
func InternalHost(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

// parseProxies 解析受信任的反向代理：只收單一位址，而且要是本機或私有網段（跟管理埠同一個判斷）。
// 不收主機名與網段：部署平台的 edge 網路上還有別的專案的容器，名稱可以被它們用網路別名冒用，網段則會連它們一起信任；
// 平台把 edge-caddy 固定在一個位址，照填即可（docs/backend.md §3）。
func parseProxies(items []string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, item := range items {
		a, err := netip.ParseAddr(item)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("%q 不是單一位址: %w", item, ErrInvalid)
		}
		if a = a.Unmap(); !InternalHost(a) {
			return nil, fmt.Errorf("%q 不是本機或私有網段的位址: %w", item, ErrInvalid)
		}
		out = append(out, a)
	}
	return out, nil
}

// list 把逗號分隔的值切開，去掉空白與空項。
func list(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func ms(s string) (time.Duration, error) {
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, ErrInvalid
	}
	return time.Duration(v) * time.Millisecond, nil
}

// Masked 回傳可以印進日誌的設定（祕密遮罩）。
func (c Config) Masked() []any {
	return []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "web_dir", c.WebDir, "test_mode", c.TestMode,
		"guest_per_min", c.GuestPerMin, "jwt_secret", "***",
		"seats_per_source", c.SeatsPerSource,
		"conn_per_source", c.Conn.PerSource, "conn_pending", c.Conn.Pending, "conn_max_sources", c.Conn.MaxSources,
		"conn_block_pending", c.Conn.BlockPending, "conn_block_sources", c.Conn.BlockSources,
		"trusted_proxies", fmt.Sprint(c.TrustedProxies), "stats_addr", c.StatsAddr, "ops_keys", len(c.OpsKeys),
	}
}
