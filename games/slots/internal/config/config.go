// Package config 從環境變數讀設定。變數名和搶記憶體相同（MR_ 開頭；deploy/README.md「新遊戲的伺服器要配合什麼」），部署時每款用同一份容器範本。規則數值不是設定，在 games/slots/titles。
// 待遷移：從 games/memory-rush/internal/config 複製，platform/runtime 交付後改用它。
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config 是伺服器的全部設定。
type Config struct {
	Addr            string // 公開埠
	JWTSecret       []byte // 至少 32 位元組
	WebDir          string // 非空時由同一個伺服器提供前端靜態檔
	GuestPerMin     int    // 每個來源每分鐘的訪客登入上限（來源：IPv4 單一位址、IPv6 一個 /64）
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	Version         string       // 生效中的 RTP 版本 id；空 = 款式的預設版本
	Stage           string       // 部署環境（MR_STAGE：next 或 prod；沒設是 prod）：只載入在這裡開放的款式（engine.md §3.2 的 stages）
	Build           string       // 部署版本（統計的 build_version）；沒給是 dev
	StatsPort       uint16       // 統計監聽的埠（platform/opsmetrics/SPEC.md §2、ADR-0006）；0 = 不開
	EdgeNet         netip.Prefix // edge 網段：統計監聽綁在自己在這裡的位址，也只收這個網段的來源
	Project         string       // 專案名稱：自己的身分 slots.<專案>.internal、呼叫端 backoffice.<專案>.internal
	Slot            string       // 部署的位子（a 或 b）
	SvcBundle       string       // 服務連線憑據的檔案（SvcBundleFile；測試換成暫存檔）
	OpsKeys         [][]byte     // 營運金鑰：目前與上一把（輪替）；和 StatsPort 一起給
	GMPort          uint16       // GM 監聽的埠（platform/svclink 的控制範圍；game-rules §18）；0 = 不開
	GMCapPerAdjust  int64        // GM 調整的單筆上限（gmapi.Caps）；和 GMPort 一起給
	GMCapPerWindow  int64        // GM 調整每小時的合計上限
	GMSkipped       string       // 給了 MR_GM_PORT 卻不開的原因（正式環境或沒設 MR_STAGE）；啟動時記一筆警告
	DrillKeys       [][]byte     // 演練憑證：目前與上一把；空 = 演練登入關閉
	Conn            ConnLimits   // 每來源的連線上限（game-rules §16）
	// TestSeed 是 L4 用的固定伺服器種子（MR_TEST_SERVER_SEED，64 位十六進位）：知道它就知道每一局的結果，
	// 所以只在 MR_TEST_MODE=1 而且公開埠綁本機時收（和預設密鑰同一道防線）；nil = 每次隨機。
	TestSeed *[32]byte
}

// 讀設定時的錯誤。
var (
	ErrMissing = errors.New("缺少必要設定")
	ErrInvalid = errors.New("設定值不合法")
)

// devSecret 寫在公開的原始碼裡，只在 MR_TEST_MODE=1 而且公開埠綁本機時使用。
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
		Addr: get("MR_ADDR", "127.0.0.1:8080"), WebDir: get("MR_WEB_DIR", ""),
		Version: get("MR_SLOTS_RTP_VERSION", ""), AllowedOrigins: list(get("MR_ALLOWED_ORIGINS", "")),
	}
	// 沒設就當正式環境：部署包漏給時寧可少開只開預備環境的款式，不在正式站多開。
	if c.Stage = get("MR_STAGE", "prod"); !stages[c.Stage] {
		return c, fmt.Errorf("MR_STAGE %q 只能是 next 或 prod: %w", c.Stage, ErrInvalid)
	}
	if err := checkOrigins(c.AllowedOrigins); err != nil {
		return c, fmt.Errorf("MR_ALLOWED_ORIGINS: %w", err)
	}
	if _, ok := addrPort(c.Addr); !ok {
		return c, fmt.Errorf("MR_ADDR %q 要是「主機:埠」，埠寫 0 到 65535 的數字，不收服務名稱: %w", c.Addr, ErrInvalid)
	}
	timeout, err := strconv.Atoi(get("MR_SHUTDOWN_TIMEOUT_MS", "30000"))
	if err != nil || timeout < 0 {
		return c, fmt.Errorf("MR_SHUTDOWN_TIMEOUT_MS: %w", ErrInvalid)
	}
	c.ShutdownTimeout = time.Duration(timeout) * time.Millisecond
	if c.GuestPerMin, err = strconv.Atoi(get("MR_GUEST_PER_MIN", "10")); err != nil || c.GuestPerMin < 1 {
		return c, fmt.Errorf("MR_GUEST_PER_MIN: %w", ErrInvalid)
	}
	if c.Conn, err = loadConn(get); err != nil {
		return c, err
	}
	if c.TrustedProxies, err = proxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	secret := get("MR_JWT_SECRET", "")
	if secret == "" && get("MR_TEST_MODE", "") == "1" {
		if !loopback(c.Addr) {
			return c, fmt.Errorf("MR_TEST_MODE 的預設密鑰只能在 MR_ADDR 綁本機時使用（%s）: %w", c.Addr, ErrInvalid)
		}
		secret = devSecret
	}
	if secret == "" {
		return c, fmt.Errorf("MR_JWT_SECRET: %w", ErrMissing)
	}
	if len(secret) < 32 {
		return c, fmt.Errorf("MR_JWT_SECRET 至少 32 位元組: %w", ErrInvalid)
	}
	c.JWTSecret = []byte(secret)
	if err := c.loadTestSeed(get); err != nil {
		return c, err
	}
	if err := c.loadOps(get); err != nil {
		return c, err
	}
	if err := c.loadGM(get); err != nil {
		return c, err
	}
	if c.StatsPort != 0 || c.GMPort != 0 {
		if err := c.loadLink(get); err != nil {
			return c, err
		}
	}
	return c, nil
}

// loadTestSeed 讀 L4 用的固定伺服器種子；不是測試模式或公開埠沒有綁本機就拒絕啟動，不默默忽略。
func (c *Config) loadTestSeed(get func(k, def string) string) error {
	v := get("MR_TEST_SERVER_SEED", "")
	if v == "" {
		return nil
	}
	if get("MR_TEST_MODE", "") != "1" || !loopback(c.Addr) {
		return fmt.Errorf("MR_TEST_SERVER_SEED 只能在 MR_TEST_MODE=1、MR_ADDR 綁本機時使用（%s）: %w", c.Addr, ErrInvalid)
	}
	b, err := hex.DecodeString(v)
	if err != nil || len(b) != 32 {
		return fmt.Errorf("MR_TEST_SERVER_SEED 要是 64 位十六進位: %w", ErrInvalid)
	}
	c.TestSeed = (*[32]byte)(b)
	return nil
}

// buildPattern 是統計維度字串的格式（platform/opsmetrics/SPEC.md §3）。
var buildPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// minKeyBytes 是營運金鑰與演練憑證的最短長度（SPEC §2、§3）。
const minKeyBytes = 32

// SvcBundleFile 是服務連線憑據的檔案（podman secret 以檔案掛進來；ADR-0006）。
const SvcBundleFile = "/run/secrets/svc"

// stages 是部署環境（和 engine.StageNext、engine.StageProd 相同；營運後台的 MR_STAGE 也是這兩個值）。
var stages = map[string]bool{"next": true, "prod": true}

// slots 是部署的兩個位子（單元的 %i）。
var slots = map[string]bool{"a": true, "b": true}

// addrPort 取位址的埠號，只收數字：比數字不比字串（「09100」和「9100」是同一個埠），
// 服務名稱（「http」）要到綁定時才換成埠號，在這裡比不出撞埠，Load 一開始就拒收（L-500）。
func addrPort(addr string) (uint16, bool) {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseUint(p, 10, 16)
	return uint16(n), err == nil
}

// loadOps 讀統計與演練的設定。營運金鑰與演練憑證各收目前與上一把（輪替）。
// 統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）沒有 MR_STATS_PORT 就不開；有的話走 platform/svclink 的雙向憑證，
// 要配營運金鑰，連線設定見 loadLink；埠不和公開埠相同。
func (c *Config) loadOps(get func(k, def string) string) error {
	c.Build = get("MR_BUILD_VERSION", "dev")
	if !buildPattern.MatchString(c.Build) {
		return fmt.Errorf("MR_BUILD_VERSION 只收英數與 ._-，最多 64 字: %w", ErrInvalid)
	}
	var err error
	if c.OpsKeys, err = keyPair(get, "MR_OPS_KEY"); err != nil {
		return err
	}
	if c.DrillKeys, err = keyPair(get, "MR_DRILL_KEY"); err != nil {
		return err
	}
	port := get("MR_STATS_PORT", "")
	if port == "" {
		if len(c.OpsKeys) > 0 {
			return fmt.Errorf("給了 MR_OPS_KEY 卻沒有 MR_STATS_PORT: %w", ErrMissing)
		}
		return nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return fmt.Errorf("MR_STATS_PORT %q 要是 1 到 65535: %w", port, ErrInvalid)
	}
	c.StatsPort = uint16(n)
	if len(c.OpsKeys) == 0 {
		return fmt.Errorf("MR_STATS_PORT 要配 MR_OPS_KEY: %w", ErrMissing)
	}
	if p, _ := addrPort(c.Addr); p == c.StatsPort { // Load 已確認 MR_ADDR 的埠是數字
		return fmt.Errorf("MR_STATS_PORT 不得與 MR_ADDR 的埠相同: %w", ErrInvalid)
	}
	return nil
}

// loadLink 讀 svclink 監聽共用的連線設定（ADR-0006）：統計與 GM 的監聽各開一個 svclink.Server，綁在自己在 edge 網段的位址，
// 用同一份憑據（固定讀 SvcBundleFile）、同一個身分 slots.<專案>.internal。edge 網段、專案與位子都要給。
func (c *Config) loadLink(get func(k, def string) string) error {
	var err error
	edge := get("MR_EDGE_NET", "")
	if c.EdgeNet, err = netip.ParsePrefix(edge); err != nil || !c.EdgeNet.Addr().Is4() || c.EdgeNet.Bits() < 24 || c.EdgeNet.Masked() != c.EdgeNet {
		return fmt.Errorf("MR_EDGE_NET %q 要是 /24 或更窄的 IPv4 網段: %w", edge, ErrInvalid)
	}
	if c.Project = get("MR_PROJECT", ""); c.Project == "" {
		return fmt.Errorf("MR_STATS_PORT、MR_GM_PORT 要配 MR_PROJECT: %w", ErrMissing)
	}
	if c.Slot = get("MR_SLOT", ""); !slots[c.Slot] {
		return fmt.Errorf("MR_SLOT %q 只能是 a 或 b: %w", c.Slot, ErrInvalid)
	}
	c.SvcBundle = SvcBundleFile
	return nil
}

// keyPair 讀「目前」與「上一把」兩個秘密；上一把不能單獨給，兩把都至少 32 位元組。
func keyPair(get func(k, def string) string, name string) ([][]byte, error) {
	cur, prev := get(name, ""), get(name+"_PREVIOUS", "")
	if cur == "" {
		if prev != "" {
			return nil, fmt.Errorf("給了 %s_PREVIOUS 卻沒有 %s: %w", name, name, ErrMissing)
		}
		return nil, nil
	}
	out := [][]byte{[]byte(cur)}
	if prev != "" {
		out = append(out, []byte(prev))
	}
	for _, k := range out {
		if len(k) < minKeyBytes {
			return nil, fmt.Errorf("%s 至少 %d 位元組: %w", name, minKeyBytes, ErrInvalid)
		}
	}
	return out, nil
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

// originProbes 是和這個服務無關的來源：允許來源清單裡任何一項比對得到它們，就等於任何網站都能連進來。
// 比法照 coder/websocket v1.8.15 的 authenticateOrigin：樣式含「://」時比「協定://主機」，否則比主機（含埠），都轉小寫後 path.Match。
var originProbes = []string{"attacker.invalid", "attacker.invalid:8443"}

// checkOrigins 擋下允許來源清單裡會比對到任意網站的樣式（`*`、`*.*`、`https://*`）與寫錯的樣式（#114 P-08）。
// 寫錯的樣式原本要等第一條帶 Origin 的連線才報錯，啟動時看不出來。
func checkOrigins(patterns []string) error {
	for _, p := range patterns {
		lower := strings.ToLower(p)
		for _, host := range originProbes {
			targets := []string{host}
			if strings.Contains(lower, "://") {
				targets = []string{"https://" + host, "http://" + host}
			}
			for _, target := range targets {
				matched, err := path.Match(lower, target)
				if err != nil {
					return fmt.Errorf("%q 不是合法的比對樣式: %w", p, ErrInvalid)
				}
				if matched {
					return fmt.Errorf("%q 會比對到任何網站（等於關掉來源檢查），請寫出允許的網域: %w", p, ErrInvalid)
				}
			}
		}
	}
	return nil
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
	return []any{
		"addr", c.Addr, "allowed_origins", fmt.Sprint(c.AllowedOrigins), "web_dir", c.WebDir, "guest_per_min", c.GuestPerMin, "version", c.Version, "jwt_secret", "***", "trusted_proxies", fmt.Sprint(c.TrustedProxies),
		"build", c.Build, "stats_port", c.StatsPort, "edge_net", c.EdgeNet.String(), "project", c.Project, "slot", c.Slot, "ops_keys", len(c.OpsKeys), "drill_keys", len(c.DrillKeys),
		"stage", c.Stage, "gm_port", c.GMPort, "gm_cap_per_adjust", c.GMCapPerAdjust, "gm_cap_per_hour", c.GMCapPerWindow,
		"conn_per_source", c.Conn.PerSource, "conn_pending", c.Conn.Pending, "conn_max_sources", c.Conn.MaxSources,
		"conn_block_pending", c.Conn.BlockPending, "conn_block_sources", c.Conn.BlockSources,
		"test_seed", c.TestSeed != nil,
	}
}
