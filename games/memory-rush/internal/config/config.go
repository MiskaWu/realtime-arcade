// Package config 從 MR_ 前綴的環境變數讀設定（backend.md §3）。規則數值不是設定，在 games/memory-rush/internal/sim/rules。
package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config 是伺服器的全部設定。
type Config struct {
	Addr             string        // 公開埠
	AdminAddr        string        // 管理埠（/metrics、/debug/pprof），只綁本機或私有網段
	JWTSecret        []byte        // 至少 32 位元組
	DatabaseURL      string        // 空字串 = 記憶體儲存（只適合開發與測試）
	WebDir           string        // 非空時由同一個伺服器提供前端靜態檔
	TestMode         bool          // 開啟 /debug/hash；公開埠綁本機時允許預設密鑰
	MatchWait        time.Duration // 配對湊人上限
	HelloWait        time.Duration // 房間等待真人 Hello 的上限（WAITING）
	Conn             ConnLimits    // 每來源的連線上限（protocol.md §5）
	MaxRooms         int
	GuestPerMin      int // 每個來源（IPv4 位址、IPv6 /64）每分鐘的訪客登入上限；只有壓測需要調高（同一台機器開上百個 bot）
	ShutdownTimeout  time.Duration
	AllowedOrigins   []string     // WebSocket Origin 白名單（寫死的主機，不收萬用字元）；空 = 只允許同源
	TrustedProxies   []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	Stage            string       // 環境：StageNext、StageProd，或空字串（沒設，當正式）；只有預備站開 GM 監聽（ADR-0006 決策 5）
	StatsPort        uint16       // 統計監聽的埠（platform/opsmetrics/SPEC.md §2、ADR-0006）；0 = 不開
	GMPort           uint16       // GM 監聽的埠（protocol.md §9，唯讀的局紀錄查詢）；0 = 不開
	GMLookupsPerHour int          // GM 監聽每小時最多幾次查詢（每個行程一份）；和 GMPort 一起給
	GMSkipped        string       // 給了 MR_GM_PORT 卻不開的原因（正式環境或沒設 MR_STAGE）；啟動時記一筆警告
	EdgeNet          netip.Prefix // edge 網段：統計與 GM 監聽綁在自己在這裡的位址，也只收這個網段的來源
	Project          string       // 專案名稱：自己的身分 memory-rush.<專案>.internal、呼叫端 backoffice／gm.<專案>.internal
	Slot             string       // 部署的位子（a 或 b）
	SvcBundle        string       // 服務連線憑據的檔案（SvcBundleFile；測試換成暫存檔）
	OpsKeys          [][]byte     // 營運金鑰：目前與上一把（輪替）；和 StatsPort 一起給
	BuildVersion     string       // 部署版本（映像標籤）；空 = 進入點退回 git 版本
	DrillKeys        [][]byte     // 演練憑證：目前與上一把（輪替）；空 = 沒開演練登入
}

// 讀設定時的錯誤。
var (
	ErrMissing = errors.New("缺少必要設定")
	ErrInvalid = errors.New("設定值不合法")
)

// buildPattern 是部署版本的格式（platform/opsmetrics/SPEC.md §3 的 build_version）。
var buildPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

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
	if c.Conn, err = loadConn(get); err != nil {
		return c, err
	}
	if c.AllowedOrigins, err = parseOrigins(list(get("MR_ALLOWED_ORIGINS", ""))); err != nil {
		return c, fmt.Errorf("MR_ALLOWED_ORIGINS: %w", err)
	}
	// 部署在 edge-caddy 後面時，只有它送來的 X-Real-IP 才採用（驗收 E4）。
	if c.TrustedProxies, err = parseProxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	if err := checkInternalAddr(c.AdminAddr); err != nil {
		return c, fmt.Errorf("MR_ADMIN_ADDR %q 只能綁本機或私有網段，主機只收 IP 字面值或 localhost: %w", c.AdminAddr, err)
	}
	// 環境（protocol.md §9）：只收 next、prod 或不設；寫錯就不啟動，不猜是哪個環境。
	if c.Stage = get("MR_STAGE", ""); c.Stage != "" && c.Stage != StageNext && c.Stage != StageProd {
		return c, fmt.Errorf("MR_STAGE %q 只能是 next、prod 或不設: %w", c.Stage, ErrInvalid)
	}
	if err := c.loadStats(get); err != nil {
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
	// 演練憑證（platform/opsmetrics/SPEC.md §3）：比較方式與營運金鑰相同，所以規則也相同。
	drillKeys, keyErr := keyPair(get, "MR_DRILL_KEY")
	if keyErr != nil {
		return c, keyErr
	}
	c.DrillKeys = drillKeys
	// 同一把不能同時是營運金鑰與演練憑證：外洩一處，統計與演練身分兩扇門一起開。
	for _, d := range c.DrillKeys {
		for _, o := range c.OpsKeys {
			if bytes.Equal(d, o) {
				return c, fmt.Errorf("MR_DRILL_KEY（含上一把）不得和 MR_OPS_KEY（含上一把）相同: %w", ErrInvalid)
			}
		}
	}
	// 部署版本（D 線 2026-12-11、裁決 D-2026-12-11-D-01）：統計的 build_version、Describe、Welcome.server_build 與重播檔共用這一個值。
	if c.BuildVersion = get("MR_BUILD_VERSION", ""); c.BuildVersion != "" && !buildPattern.MatchString(c.BuildVersion) {
		return c, fmt.Errorf("MR_BUILD_VERSION %q 只能是 1 到 64 個英數、點、底線或連字號: %w", c.BuildVersion, ErrInvalid)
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

// checkInternalAddr：管理埠只能綁本機或私有網段，不得綁全部介面（省略主機、0.0.0.0、::）或公網位址。
// 主機只收 IP 字面值或 localhost：主機名與「0」「0x0」這類縮寫綁到哪裡由解析器與作業系統決定
// （系統解析器會把 0:port 綁到所有介面），啟動時驗不到。實際綁到的位址由 app.Serve 再驗一次。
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

// InternalHost 是管理埠、統計埠與受信任代理可以用的位址：本機或私有網段（IPv4 對映的位址先還原）。
// 設定檢查與啟動後對實際位址的檢查（app.Serve）共用這一個判斷。
func InternalHost(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

// parseOrigins 解析 WebSocket 的 Origin 白名單（#114 P-08）：每一項是寫死的主機（可帶 scheme 與埠）。
// 升級時的比對是萬用字元（coder/websocket 用 path.Match），`*` 會放行任何網站、`*.*` 幾乎一樣，
// 所以含萬用字元或跳脫字元的整份拒絕，不猜哪一種寫法夠窄。
func parseOrigins(items []string) ([]string, error) {
	for _, s := range items {
		if strings.ContainsAny(s, `*?[\]`) {
			return nil, fmt.Errorf("%q 含萬用字元，只收寫死的主機: %w", s, ErrInvalid)
		}
	}
	return items, nil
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
	db := "（記憶體）"
	if c.DatabaseURL != "" {
		db = "postgres://***"
	}
	return []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "database", db, "web_dir", c.WebDir, "test_mode", c.TestMode,
		"conn_per_source", c.Conn.PerSource, "conn_pending", c.Conn.Pending, "conn_max_sources", c.Conn.MaxSources,
		"conn_block_pending", c.Conn.BlockPending, "conn_block_sources", c.Conn.BlockSources,
		"match_wait_ms", c.MatchWait.Milliseconds(), "max_rooms", c.MaxRooms, "guest_per_min", c.GuestPerMin, "jwt_secret", "***",
		"trusted_proxies", fmt.Sprint(c.TrustedProxies), "allowed_origins", fmt.Sprint(c.AllowedOrigins), "stage", c.Stage, "stats_port", c.StatsPort, "gm_port", c.GMPort, "gm_lookups_per_hour", c.GMLookupsPerHour, "edge_net", c.EdgeNet.String(), "project", c.Project, "slot", c.Slot, "ops_keys", len(c.OpsKeys), "build_version", c.BuildVersion, "drill_keys", len(c.DrillKeys),
	}
}

// minKeyBytes 是營運金鑰的最短長度（platform/opsmetrics/SPEC.md §2：至少 32 位元組的隨機值）。
const minKeyBytes = 32

// SvcBundleFile 是服務連線憑據的檔案（podman secret 以檔案掛進來；ADR-0006）。
const SvcBundleFile = "/run/secrets/svc"

// slots 是部署的兩個位子（單元的 %i）。
var slots = map[string]bool{"a": true, "b": true}

// loadStats 讀統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）：沒有 MR_STATS_PORT 就不開。
// 有的話要配營運金鑰（收目前與上一把，輪替）；埠不和公開埠、管理埠相同。連線設定（edge 網段、專案、位子、憑據）見 loadLink。
func (c *Config) loadStats(get func(k, def string) string) error {
	var err error
	if c.OpsKeys, err = keyPair(get, "MR_OPS_KEY"); err != nil {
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
	if c.portTaken(int(n)) {
		return fmt.Errorf("MR_STATS_PORT 不得與 MR_ADDR、MR_ADMIN_ADDR 的埠相同: %w", ErrInvalid)
	}
	return nil
}

// 環境（protocol.md §9）：只有預備站開 GM 監聽（ADR-0006 決策 5）。
const (
	StageNext = "next"
	StageProd = "prod"
)

// GM 監聽每小時的查詢上限（protocol.md §9、ADR-0006 決策 6）：沒給用預設，設定超過天花板就不啟動。
const (
	DefaultGMLookupsPerHour = 600
	MaxGMLookupsPerHour     = 3600
)

// gmSkipped 是給了 MR_GM_PORT 卻不開的原因（啟動時記一筆警告）。
var gmSkipped = map[string]string{
	"":        "沒設 MR_STAGE：當成正式環境，不開 GM 監聽（只有 MR_STAGE=next 才開）",
	StageProd: "MR_STAGE=prod：正式環境不開 GM 監聽",
}

// loadGM 讀 GM 監聽（protocol.md §9、ADR-0006 決策 2、5、6）：沒有 MR_GM_PORT 不開；只有預備站（MR_STAGE=next）才開，
// 正式環境與沒設 MR_STAGE 給了也不開，其他 GM 設定都不看（決策 5：三道各自擋的其中一道，正式範本本來就沒有這些變數）。
// 沒設當正式：漏設環境時是關，不是開。每小時上限有預設值，不是正整數或超過天花板就不啟動；
// 埠不和公開埠、管理埠、統計埠相同。連線設定見 loadLink。
func (c *Config) loadGM(get func(k, def string) string) error {
	port := get("MR_GM_PORT", "")
	if port == "" {
		return nil
	}
	if c.Stage != StageNext {
		c.GMSkipped = gmSkipped[c.Stage]
		return nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return fmt.Errorf("MR_GM_PORT %q 要是 1 到 65535: %w", port, ErrInvalid)
	}
	if c.portTaken(int(n)) || n == uint64(c.StatsPort) {
		return fmt.Errorf("MR_GM_PORT 不得與 MR_ADDR、MR_ADMIN_ADDR、MR_STATS_PORT 的埠相同: %w", ErrInvalid)
	}
	per := get("MR_GM_LOOKUPS_PER_HOUR", strconv.Itoa(DefaultGMLookupsPerHour))
	if c.GMLookupsPerHour, err = strconv.Atoi(per); err != nil || c.GMLookupsPerHour < 1 || c.GMLookupsPerHour > MaxGMLookupsPerHour {
		return fmt.Errorf("MR_GM_LOOKUPS_PER_HOUR %q 要是 1 到 %d: %w", per, MaxGMLookupsPerHour, ErrInvalid)
	}
	c.GMPort = uint16(n)
	return nil
}

// portTaken 回報埠號 n 是不是公開埠或管理埠。比埠號、不比字串（L-912）：「08080」與「8080」、
// 服務名稱「http」與「80」是同一個埠。
func (c *Config) portTaken(n int) bool {
	for _, a := range []string{c.Addr, c.AdminAddr} {
		if _, p, err := net.SplitHostPort(a); err == nil && portOf(p) == n {
			return true
		}
	}
	return false
}

// loadLink 讀 svclink 監聽共用的連線設定（ADR-0006）：統計與 GM 的監聽各開一個 svclink.Server，綁在自己在 edge 網段的位址，
// 用同一份憑據（固定讀 SvcBundleFile）、同一個身分 memory-rush.<專案>.internal。edge 網段、專案與位子都要給。
func (c *Config) loadLink(get func(k, def string) string) error {
	var err error
	edge := get("MR_EDGE_NET", "")
	if c.EdgeNet, err = netip.ParsePrefix(edge); err != nil || !c.EdgeNet.Addr().Is4() || c.EdgeNet.Bits() < 24 || c.EdgeNet.Masked() != c.EdgeNet || !c.EdgeNet.Addr().IsPrivate() {
		return fmt.Errorf("MR_EDGE_NET %q 要是私有位址的 /24 或更窄的 IPv4 網段: %w", edge, ErrInvalid)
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

// keyPair 讀「目前」與「上一把」兩個秘密；上一把不能單獨給，兩把都至少 minKeyBytes 位元組。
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

// portOf 是位址裡的埠號：數字（含前導零）或服務名稱（http 之類）都換成數字；認不得回 -1。
// 服務名稱查的是本機的服務表（沒有就用標準函式庫內建的那份），不連網路；讀設定還沒有 context，用 Background。
func portOf(p string) int {
	n, err := net.DefaultResolver.LookupPort(context.Background(), "tcp", p)
	if err != nil {
		return -1
	}
	return n
}
