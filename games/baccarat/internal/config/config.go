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
	Addr            string // 公開埠
	AdminAddr       string // 管理埠（/metrics、/debug/pprof），只綁本機或私有網段
	JWTSecret       []byte // 至少 32 位元組
	WebDir          string // 非空時由同一個伺服器提供前端靜態檔
	TestMode        bool   // 公開埠綁本機時允許預設密鑰
	GuestPerMin     int    // 每 IP 每分鐘的訪客登入上限
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	GMPort          int          // GM 埠的埠號（protocol.md §8）；位址取本機網卡上落在 GMPeerNet 的那一個；沒給或不合格時是 0
	GMToken         []byte       // GM 端點的權杖（至少 32 位元組）
	GMPeerNet       netip.Prefix // GM 私有網路的網段；沒給、格式不對或不是整段私有時是零值

	gmPortGiven bool   // MR_GM_PORT 有給（含不合格的）
	gmPeerGiven bool   // MR_GM_PEER_NET 有給（含不合格的）
	gmProblem   string // 有給卻不能用的原因（埠號或網段）
}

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
	c.AllowedOrigins = list(get("MR_ALLOWED_ORIGINS", ""))
	// 部署在 edge-caddy 後面時，只有它送來的 X-Real-IP 才採用（驗收 E4）。
	if c.TrustedProxies, err = parseProxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	if err := checkPrivateAddr(c.AdminAddr); err != nil {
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
	// GM 埠要 MR_GM_PORT、這把密鑰與 MR_GM_PEER_NET 都有才開，缺一個就不開、不報錯；正式環境三個都不給（protocol.md §8）。
	if gm := get("MR_GM_TOKEN", ""); gm != "" {
		if len(gm) < 32 {
			return c, fmt.Errorf("MR_GM_TOKEN 至少 32 位元組: %w", ErrInvalid)
		}
		c.GMToken = []byte(gm)
	}
	// 埠號與網段不能用時只是不開 GM 埠（寫警告），不讓伺服器起不來：GM 埠的問題不該擋住遊戲。
	var problems []string
	if raw := get("MR_GM_PORT", ""); raw != "" {
		c.gmPortGiven = true
		if p, err := strconv.Atoi(raw); err == nil && p >= 1 && p <= 65535 {
			c.GMPort = p
		} else {
			problems = append(problems, fmt.Sprintf("MR_GM_PORT %q 不是 1–65535 的埠號（只給埠，位址取本機網卡）", raw))
		}
	}
	if raw := get("MR_GM_PEER_NET", ""); raw != "" {
		c.gmPeerGiven = true
		var p string
		if c.GMPeerNet, p = parsePeerNet(raw); p != "" {
			problems = append(problems, p)
		}
	}
	c.gmProblem = strings.Join(problems, "；")
	return c, nil
}

// GMEnabled 回報要不要開 GM 埠：MR_GM_PORT、MR_GM_TOKEN、MR_GM_PEER_NET 都有、而且都合格才開。
func (c Config) GMEnabled() bool { return c.GMPort != 0 && c.GMToken != nil && c.GMPeerNet.IsValid() }

// GMSkipReason 是 GM 埠不開、而且該寫警告的原因：三個變數只給了一部分，或埠號、網段不合格。
// GM 埠會開、或三個都沒給（正式環境）時是空字串。
func (c Config) GMSkipReason() string {
	given := c.gmPortGiven || c.GMPort != 0
	if c.GMEnabled() || (!given && c.GMToken == nil && !c.gmPeerGiven && !c.GMPeerNet.IsValid()) {
		return ""
	}
	if c.gmProblem != "" {
		return c.gmProblem
	}
	var missing []string
	for _, m := range []struct {
		name string
		ok   bool
	}{{"MR_GM_PORT", given}, {"MR_GM_TOKEN", c.GMToken != nil}, {"MR_GM_PEER_NET", c.gmPeerGiven || c.GMPeerNet.IsValid()}} {
		if !m.ok {
			missing = append(missing, m.name)
		}
	}
	return "沒給 " + strings.Join(missing, "、")
}

// parsePeerNet 解析 GM 私有網路的網段：要是 CIDR，而且整段（第一個與最後一個位址）都在本機或私有網段。
// 主機位元照收（10.89.7.5/24 視同 10.89.7.0/24）。不能用時回零值與原因。
func parsePeerNet(raw string) (netip.Prefix, string) {
	p, err := netip.ParsePrefix(raw)
	if err != nil {
		return netip.Prefix{}, fmt.Sprintf("MR_GM_PEER_NET %q 不是網段（要寫成 10.89.7.0/24 這種 CIDR）", raw)
	}
	p = p.Masked()
	private := func(a netip.Addr) bool { a = a.Unmap(); return a.IsPrivate() || a.IsLoopback() }
	if !private(p.Addr()) || !private(lastAddr(p)) {
		return netip.Prefix{}, fmt.Sprintf("MR_GM_PEER_NET %q 不是整段落在私有網段", raw)
	}
	return p, ""
}

// lastAddr 是網段裡最後一個位址（主機位元全設 1）。
func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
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

// checkPrivateAddr：管理埠不得綁全部介面（省略主機、0.0.0.0、::）或公網位址。
// 主機名在啟動時無法判斷位址範圍（例如部署平台的內網名稱），照用。
func checkPrivateAddr(addr string) error {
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
	var peer string
	if c.GMPeerNet.IsValid() {
		peer = c.GMPeerNet.String()
	}
	return []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "web_dir", c.WebDir, "test_mode", c.TestMode,
		"guest_per_min", c.GuestPerMin, "jwt_secret", "***",
		"trusted_proxies", fmt.Sprint(c.TrustedProxies), "gm_port", c.GMPort, "gm_peer_net", peer, "gm_endpoints", c.GMEnabled(),
	}
}
