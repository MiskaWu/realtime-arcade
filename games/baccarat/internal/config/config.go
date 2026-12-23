// Package config 從 MR_ 前綴的環境變數讀設定。和搶記憶體用同一組名字：兩款跑在同一份映像裡，MR_ADDR 等由映像給。
// 規則數值不是設定，在 games/baccarat/internal/sim/rules。第一版的積分在記憶體裡，不讀 MR_DATABASE_URL。
package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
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
	SeatsPerBlock   int        // 同一區塊在真人桌最多幾位玩家（table.md §1、§3 SEATS_PER_BLOCK）；0 = 沒給，用規格值
	ShutdownTimeout time.Duration
	AllowedOrigins  []string     // WebSocket Origin 白名單；空 = 只允許同源
	TrustedProxies  []netip.Addr // 受信任的反向代理（單一位址）；空 = 不在代理後面
	Stage           string       // 環境階段（MR_STAGE，和營運後台同一組）：next、prod 或不設（GM 當成正式）
	StatsPort       uint16       // 營運統計監聽的埠（platform/svclink）；0 = 不開
	GMPort          uint16       // GM 監聽的埠（platform/svclink 的控制範圍）；0 = 不開
	GMCapPerAdjust  int64        // GM 調整的單筆上限（gmapi.Caps）；和 GMPort 一起給
	GMCapPerWindow  int64        // GM 調整每小時的合計上限
	GMSkipped       string       // 給了 MR_GM_PORT 卻不開的原因（正式環境或沒設 MR_STAGE）；啟動時記一筆警告
	EdgeNet         netip.Prefix // edge 網段：svclink 監聽綁在自己在這裡的位址，也只收這個網段的來源
	Project         string       // 專案名稱：自己的身分 baccarat.<專案>.internal、呼叫端 backoffice.<專案>.internal 與 gm.<專案>.internal
	Slot            string       // 部署的位子（a 或 b）
	SvcBundle       string       // 服務連線憑據的檔案（SvcBundleFile；測試換成暫存檔）
	OpsKeys         [][]byte     // 營運金鑰：目前與上一把（輪替）；和 StatsPort 一起給
	BuildVersion    string       // 部署版本（映像標籤，MR_BUILD_VERSION）；空 = 進入點退回 git 版本
	DrillKeys       [][]byte     // 演練憑證：目前與上一把（輪替）；空 = 不開演練登入（SPEC §3）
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

// ServiceName 是本遊戲在服務連線裡的名稱（等於 games/<id>）：身分是 <ServiceName>.<專案>.internal。
const ServiceName = "baccarat"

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
	if c.Conn, err = loadConn(get); err != nil {
		return c, err
	}
	// 同一區塊的座位上限（table.md §3 SEATS_PER_BLOCK）：正式環境不給、用規格值（0）；本機演練與多 bot 都從同一個位址連，用它調高。
	// 上界（全桌座位數）由 app 檢查：座位數定義在牌桌。
	if v := get("MR_SEATS_PER_BLOCK", ""); v != "" {
		if c.SeatsPerBlock, err = strconv.Atoi(v); err != nil || c.SeatsPerBlock < 1 {
			return c, fmt.Errorf("MR_SEATS_PER_BLOCK 要是正整數: %w", ErrInvalid)
		}
	}
	c.AllowedOrigins = list(get("MR_ALLOWED_ORIGINS", ""))
	if err = checkOrigins(c.AllowedOrigins); err != nil {
		return c, fmt.Errorf("MR_ALLOWED_ORIGINS: %w", err)
	}
	// 部署在 edge-caddy 後面時，只有它送來的 X-Real-IP 才採用（驗收 E4）。
	if c.TrustedProxies, err = parseProxies(list(get("MR_TRUSTED_PROXIES", ""))); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	if err := checkInternalAddr(c.AdminAddr); err != nil {
		return c, fmt.Errorf("MR_ADMIN_ADDR %q 的主機只收本機或私有網段的 IP 字面值，或 localhost: %w", c.AdminAddr, err)
	}
	if c.Stage = get("MR_STAGE", ""); !stages[c.Stage] {
		return c, fmt.Errorf("MR_STAGE %q 不是認得的環境（next、prod 或不設）: %w", c.Stage, ErrInvalid)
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
	// 演練憑證（platform/opsmetrics/SPEC.md §3）：有才開演練登入，和統計監聽無關。
	drillKeys, drillErr := keyPair(get, "MR_DRILL_KEY")
	if drillErr != nil {
		return c, drillErr
	}
	c.DrillKeys = drillKeys
	// 部署版本（營運後台 D 線 2026-12-11）：統計的 build_version、Describe 與 Welcome.server_build 共用這一個值。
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
	// 演練憑證和營運金鑰、登入密鑰互不相同：同一把外洩時，演練登入、統計查詢與簽登入憑證會一起被打開。
	if sharesKey(c.DrillKeys, append(append([][]byte{}, c.OpsKeys...), c.JWTSecret)) {
		return c, fmt.Errorf("MR_DRILL_KEY、MR_DRILL_KEY_PREVIOUS 不得與 MR_OPS_KEY、MR_OPS_KEY_PREVIOUS、MR_JWT_SECRET 相同: %w", ErrInvalid)
	}
	return c, nil
}

// sharesKey 回報 a 裡有沒有一把和 b 裡的某一把相同。
func sharesKey(a, b [][]byte) bool {
	for _, x := range a {
		for _, y := range b {
			if bytes.Equal(x, y) {
				return true
			}
		}
	}
	return false
}

// SvcBundleFile 是服務連線憑據的檔案（podman secret 以檔案掛進來；ADR-0006）。
const SvcBundleFile = "/run/secrets/svc"

// stages 是認得的環境階段（MR_STAGE；和營運後台同一組）。不設時 GM 當成正式環境。
var stages = map[string]bool{"": true, StageNext: true, StageProd: true}

// 環境階段：只有預備站開 GM 監聽（ADR-0006 決策 5）。
const (
	StageNext = "next"
	StageProd = "prod"
)

// gmSkipped 是給了 MR_GM_PORT 卻不開的原因（啟動時記一筆警告）。
var gmSkipped = map[string]string{
	"":        "沒設 MR_STAGE：當成正式環境，不開 GM 監聽（只有 MR_STAGE=next 才開）",
	StageProd: "MR_STAGE=prod：正式環境不開 GM 監聽",
}

// slots 是部署的兩個位子（單元的 %i）。
var slots = map[string]bool{"a": true, "b": true}

// buildPattern 是部署版本的格式（platform/opsmetrics/SPEC.md §3 的 build_version）。
var buildPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// loadStats 讀營運統計的監聽（RULES.md「營運統計」、platform/opsmetrics/SPEC.md §2、ADR-0006）：沒有 MR_STATS_PORT 就不開。
// 有的話要配營運金鑰（收目前與上一把，輪替），連線設定見 loadLink。埠不和公開埠、管理埠相同。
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
	n, perr := strconv.ParseUint(port, 10, 16)
	if perr != nil || n == 0 {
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

// loadGM 讀 GM 監聽（RULES.md「GM 調整」、ADR-0006 決策 2、5、6）：沒有 MR_GM_PORT 不開；只有預備站（MR_STAGE=next）才開，
// 正式環境與沒設 MR_STAGE 給了也不開，其他 GM 設定都不看（決策 5：三道各自擋的其中一道，正式範本本來就沒有這些變數）。
// 沒設當正式，和 GM 服務的預設一致：漏設環境時是關，不是開。
// 上限有預設值，設定超過寫死的天花板就啟動失敗（決策 6）；埠不和公開埠、管理埠、統計埠相同。連線設定見 loadLink。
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
	for _, f := range []struct {
		key string
		def int64
		dst *int64
	}{
		{"MR_GM_CAP_PER_ADJUST", gmapi.DefaultPerAdjust, &c.GMCapPerAdjust},
		{"MR_GM_CAP_PER_HOUR", gmapi.DefaultPerWindow, &c.GMCapPerWindow},
	} {
		v := get(f.key, "")
		if v == "" {
			*f.dst = f.def
			continue
		}
		if *f.dst, err = strconv.ParseInt(v, 10, 64); err != nil {
			return fmt.Errorf("%s %q 要是整數: %w", f.key, v, ErrInvalid)
		}
	}
	if err := gmapi.CheckCaps(c.GMCapPerAdjust, c.GMCapPerWindow); err != nil {
		return fmt.Errorf("MR_GM_CAP_PER_ADJUST、MR_GM_CAP_PER_HOUR: %w: %w", err, ErrInvalid)
	}
	c.GMPort = uint16(n)
	return nil
}

// portTaken 回報埠號 n 是不是公開埠或管理埠。比埠號、不比字串（#195 快審）：「08080」與「8080」、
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
// 用同一份憑據（固定讀 SvcBundleFile）、同一個身分 baccarat.<專案>.internal。edge 網段、專案與位子都要給。
func (c *Config) loadLink(get func(k, def string) string) error {
	var err error
	edge := get("MR_EDGE_NET", "")
	if c.EdgeNet, err = netip.ParsePrefix(edge); err != nil || !c.EdgeNet.Addr().Is4() || c.EdgeNet.Bits() < 24 || c.EdgeNet.Masked() != c.EdgeNet {
		return fmt.Errorf("MR_EDGE_NET %q 要是 /24 或更窄的 IPv4 網段: %w", edge, ErrInvalid)
	}
	if c.Project = get("MR_PROJECT", ""); c.Project == "" {
		return fmt.Errorf("MR_STATS_PORT、MR_GM_PORT 要配 MR_PROJECT: %w", ErrMissing)
	}
	// 專案名稱要能組成服務身分 <服務>.<專案>.internal（自己與營運後台都是）；在這裡驗，不等到讀憑據時才失敗。
	if _, err := svclink.ParseIdentity(ServiceName + "." + c.Project + ".internal"); err != nil {
		return fmt.Errorf("MR_PROJECT %q 組不成服務身分: %w", c.Project, ErrInvalid)
	}
	if c.Slot = get("MR_SLOT", ""); !slots[c.Slot] {
		return fmt.Errorf("MR_SLOT %q 只能是 a 或 b: %w", c.Slot, ErrInvalid)
	}
	c.SvcBundle = SvcBundleFile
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
		{"MR_CONN_PER_SOURCE", "16", &l.PerSource},
		{"MR_CONN_PENDING", "1024", &l.Pending},
		{"MR_CONN_MAX_SOURCES", "128", &l.MaxSources},
		{"MR_CONN_BLOCK_PENDING", "128", &l.BlockPending},
		{"MR_CONN_BLOCK_SOURCES", "16", &l.BlockSources},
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

// checkInternalAddr 檢查管理埠的位址：主機只收 IP 字面值或 localhost，而且要是本機或私有網段。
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

// InternalHost 是管理埠與受信任的反向代理可以用的位址：本機或私有網段（IPv4 對映的位址先還原）。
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

// notOurs 是一定不是我們網站的來源：.invalid 是保留給「不存在」的頂級網域（RFC 2606）。允許來源清單裡的樣式比對得到它，
// 就等於任何網站都能開 WebSocket 連進來（#114 的 P-08）。websocket 套件用 path.Match 比對、不分大小寫；樣式含 "://" 時
// 比的是「協定://主機」，否則只比主機（含埠號），所以兩種寫法、有沒有埠號都試。
var notOurs = []string{"not-ours.invalid", "not-ours.invalid:1", "https://not-ours.invalid", "http://not-ours.invalid:1"}

// checkOrigins 擋下會放行任何網站的樣式（例如 *、*.*、*://*）與寫錯的樣式：寫錯的樣式要到有人跨來源連線時才失敗，
// 而且每一條都失敗。套件的說明也寫明不要用 * 放行所有來源。
func checkOrigins(patterns []string) error {
	for _, p := range patterns {
		for _, probe := range notOurs {
			ok, err := path.Match(strings.ToLower(p), probe)
			if err != nil {
				return fmt.Errorf("樣式 %q 寫錯了: %w", p, ErrInvalid)
			}
			if ok {
				return fmt.Errorf("樣式 %q 連 %s 都放行，等於任何網站都能連進來: %w", p, probe, ErrInvalid)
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

func ms(s string) (time.Duration, error) {
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, ErrInvalid
	}
	return time.Duration(v) * time.Millisecond, nil
}

// Masked 回傳可以印進日誌的設定（祕密遮罩）。
func (c Config) Masked() []any {
	var perBlock any = c.SeatsPerBlock
	if c.SeatsPerBlock == 0 {
		perBlock = "規格值" // 沒給：用牌桌的 SEATS_PER_BLOCK（table.md §3）
	}
	origins := "只允許同源"
	if len(c.AllowedOrigins) > 0 {
		origins = strings.Join(c.AllowedOrigins, ",")
	}
	return []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "web_dir", c.WebDir, "test_mode", c.TestMode, "allowed_origins", origins,
		"guest_per_min", c.GuestPerMin, "jwt_secret", "***",
		"conn_per_source", c.Conn.PerSource, "conn_pending", c.Conn.Pending, "conn_max_sources", c.Conn.MaxSources,
		"conn_block_pending", c.Conn.BlockPending, "conn_block_sources", c.Conn.BlockSources, "seats_per_block", perBlock,
		"trusted_proxies", fmt.Sprint(c.TrustedProxies), "stats_port", c.StatsPort, "edge_net", c.EdgeNet.String(), "project", c.Project, "slot", c.Slot,
		"ops_keys", len(c.OpsKeys), "stage", c.Stage, "gm_port", c.GMPort, "gm_cap_per_adjust", c.GMCapPerAdjust, "gm_cap_per_hour", c.GMCapPerWindow,
		"build_version", c.BuildVersion, "drill_keys", len(c.DrillKeys),
	}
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

// keyPair 讀一組可以輪替的金鑰：name 是目前那把，name_PREVIOUS 是上一把；每把至少 minKeyBytes 位元組。
// 只給上一把是設定錯誤。錯誤訊息只寫變數名稱，不帶金鑰。
func keyPair(get func(k, def string) string, name string) ([][]byte, error) {
	cur, prev := get(name, ""), get(name+"_PREVIOUS", "")
	if cur == "" && prev != "" {
		return nil, fmt.Errorf("給了 %s_PREVIOUS 卻沒有 %s: %w", name, name, ErrMissing)
	}
	var out [][]byte
	for _, k := range []string{cur, prev} {
		if k != "" {
			if len(k) < minKeyBytes {
				return nil, fmt.Errorf("%s 與 %s_PREVIOUS 至少 %d 位元組: %w", name, name, minKeyBytes, ErrInvalid)
			}
			out = append(out, []byte(k))
		}
	}
	return out, nil
}
