// Package config 從 SLOTS_ 前綴的環境變數讀設定。規則數值不是設定，在 games/slots/titles。
// 待遷移：從 games/memory-rush/internal/config 複製，platform/runtime 交付後改用它。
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
	Addr            string // 公開埠
	JWTSecret       []byte // 至少 32 位元組
	WebDir          string // 非空時由同一個伺服器提供前端靜態檔
	GuestPerMin     int    // 每個來源位址每分鐘的訪客登入上限
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	Version         string       // 生效中的 RTP 版本 id；空 = 款式的預設版本
}

// 讀設定時的錯誤。
var (
	ErrMissing = errors.New("缺少必要設定")
	ErrInvalid = errors.New("設定值不合法")
)

// devSecret 寫在公開的原始碼裡，只在 SLOTS_DEV=1 而且公開埠綁本機時使用。
const devSecret = "slots-dev-mode-secret-do-not-use-in-prod" //nolint:gosec // 不是密鑰：綁到對外介面時拒絕啟動

// Load 以 lookup（通常是 os.LookupEnv）讀設定並驗證。
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(k, def string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return def
	}
	c := Config{
		Addr: get("SLOTS_ADDR", "127.0.0.1:8080"), WebDir: get("SLOTS_WEB_DIR", ""),
		Version: get("SLOTS_VERSION", ""), AllowedOrigins: list(get("SLOTS_ALLOWED_ORIGINS", "")),
	}
	timeout, err := strconv.Atoi(get("SLOTS_SHUTDOWN_TIMEOUT_MS", "20000"))
	if err != nil || timeout < 0 {
		return c, fmt.Errorf("SLOTS_SHUTDOWN_TIMEOUT_MS: %w", ErrInvalid)
	}
	c.ShutdownTimeout = time.Duration(timeout) * time.Millisecond
	if c.GuestPerMin, err = strconv.Atoi(get("SLOTS_GUEST_PER_MIN", "10")); err != nil || c.GuestPerMin < 1 {
		return c, fmt.Errorf("SLOTS_GUEST_PER_MIN: %w", ErrInvalid)
	}
	if c.TrustedProxies, err = proxies(list(get("SLOTS_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("SLOTS_TRUSTED_PROXIES: %w", err)
	}
	secret := get("SLOTS_JWT_SECRET", "")
	if secret == "" && get("SLOTS_DEV", "") == "1" {
		if !loopback(c.Addr) {
			return c, fmt.Errorf("SLOTS_DEV 的預設密鑰只能在 SLOTS_ADDR 綁本機時使用（%s）: %w", c.Addr, ErrInvalid)
		}
		secret = devSecret
	}
	if secret == "" {
		return c, fmt.Errorf("SLOTS_JWT_SECRET: %w", ErrMissing)
	}
	if len(secret) < 32 {
		return c, fmt.Errorf("SLOTS_JWT_SECRET 至少 32 位元組: %w", ErrInvalid)
	}
	c.JWTSecret = []byte(secret)
	return c, nil
}

func loopback(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(h)
	return h == "localhost" || err == nil && ip.IsLoopback()
}

// proxies 只收單一位址，而且要是本機或私有網段：名稱可以被同網路的別的容器冒用，網段會連它們一起信任。
func proxies(items []string) ([]netip.Addr, error) {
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

// Masked 回傳可以印進日誌的設定（祕密遮罩）。
func (c Config) Masked() []any {
	return []any{"addr", c.Addr, "web_dir", c.WebDir, "guest_per_min", c.GuestPerMin, "version", c.Version, "jwt_secret", "***", "trusted_proxies", fmt.Sprint(c.TrustedProxies)}
}
