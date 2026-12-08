// Package config 從 MR_ 前綴的環境變數讀設定（backend.md §3）。規則數值不是設定，在 games/memory-rush/internal/sim/rules。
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
	Addr            string        // 公開埠
	AdminAddr       string        // 管理埠（/metrics、/debug/pprof），只綁本機或私有網段
	JWTSecret       []byte        // 至少 32 位元組
	DatabaseURL     string        // 空字串 = 記憶體儲存（只適合開發與測試）
	WebDir          string        // 非空時由同一個伺服器提供前端靜態檔
	TestMode        bool          // 開啟 /debug/hash；公開埠綁本機時允許預設密鑰
	MatchWait       time.Duration // 配對湊人上限
	HelloWait       time.Duration // 房間等待真人 Hello 的上限（WAITING）
	MaxRooms        int
	GuestPerMin     int // 每 IP 每分鐘的訪客登入上限；只有壓測需要調高（同一台機器開上百個 bot）
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
}

// 讀設定時的錯誤。
var (
	ErrMissing = errors.New("缺少必要設定")
	ErrInvalid = errors.New("設定值不合法")
)

// testSecret 只在 MR_TEST_MODE=1 且沒給密鑰時使用。
const testSecret = "memoryrush-test-mode-secret-do-not-use-in-prod"

// Load 以 lookup（通常是 os.LookupEnv）讀設定並驗證。
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(k, def string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return def
	}
	c := Config{
		Addr:        get("MR_ADDR", "127.0.0.1:8080"),
		AdminAddr:   get("MR_ADMIN_ADDR", "127.0.0.1:9090"),
		DatabaseURL: get("MR_DATABASE_URL", ""),
		WebDir:      get("MR_WEB_DIR", ""),
		TestMode:    get("MR_TEST_MODE", "") == "1",
	}
	var err error
	if c.MatchWait, err = ms(get("MR_MATCH_WAIT_MS", "3000")); err != nil {
		return c, fmt.Errorf("MR_MATCH_WAIT_MS: %w", err)
	}
	if c.HelloWait, err = ms(get("MR_HELLO_WAIT_MS", "5000")); err != nil {
		return c, fmt.Errorf("MR_HELLO_WAIT_MS: %w", err)
	}
	if c.ShutdownTimeout, err = ms(get("MR_SHUTDOWN_TIMEOUT_MS", "120000")); err != nil {
		return c, fmt.Errorf("MR_SHUTDOWN_TIMEOUT_MS: %w", err)
	}
	if c.MaxRooms, err = strconv.Atoi(get("MR_MAX_ROOMS", "500")); err != nil || c.MaxRooms < 1 {
		return c, fmt.Errorf("MR_MAX_ROOMS: %w", ErrInvalid)
	}
	if c.GuestPerMin, err = strconv.Atoi(get("MR_GUEST_PER_MIN", "10")); err != nil || c.GuestPerMin < 1 {
		return c, fmt.Errorf("MR_GUEST_PER_MIN: %w", ErrInvalid)
	}
	c.AllowedOrigins = list(get("MR_ALLOWED_ORIGINS", ""))
	// 部署在 edge-caddy 後面時，只有它送來的 X-Real-IP 才採用（驗收 E4）。
	if c.TrustedProxies, err = parseProxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	if err := checkAdminAddr(c.AdminAddr); err != nil {
		return c, fmt.Errorf("MR_ADMIN_ADDR %q 只能綁本機或私有網段: %w", c.AdminAddr, err)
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

// checkAdminAddr：管理埠不得綁全部介面（省略主機、0.0.0.0、::）或公網位址。
// 主機名在啟動時無法判斷位址範圍（例如部署平台的內網名稱），照用。
func checkAdminAddr(addr string) error {
	h, _, err := net.SplitHostPort(addr)
	if err != nil || h == "" {
		return ErrInvalid
	}
	if ip, perr := netip.ParseAddr(h); perr == nil && !ip.IsLoopback() && !ip.IsPrivate() {
		return ErrInvalid
	}
	return nil
}

// parseProxies 解析受信任的反向代理：只收單一位址，而且要是本機或私有網段（跟 MR_ADMIN_ADDR 同一個判斷）。
// 不收主機名與網段：部署平台的 edge 網路上還有別的專案的容器，名稱可以被它們用網路別名冒用，網段則會連它們一起信任；
// 平台把 edge-caddy 固定在一個位址，照填即可（docs/backend.md §3）。
func parseProxies(items []string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, item := range items {
		a, err := netip.ParseAddr(item)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("%q 不是單一位址: %w", item, ErrInvalid)
		}
		if a = a.Unmap(); !a.IsLoopback() && !a.IsPrivate() {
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
	db := "（記憶體）"
	if c.DatabaseURL != "" {
		db = "postgres://***"
	}
	return []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "database", db, "web_dir", c.WebDir, "test_mode", c.TestMode,
		"match_wait_ms", c.MatchWait.Milliseconds(), "max_rooms", c.MaxRooms, "guest_per_min", c.GuestPerMin, "jwt_secret", "***",
		"trusted_proxies", fmt.Sprint(c.TrustedProxies),
	}
}
