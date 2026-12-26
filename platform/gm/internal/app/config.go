package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// Config 是 GM 服務的全部設定，從 MR_ 前綴的環境變數讀（名字與遊戲的服務相同，部署包照同一套給）。
type Config struct {
	Addr            string // 公開埠：API（之後加上頁面）
	AdminAddr       string // 管理埠：/metrics，只綁本機或私有網段
	ShutdownTimeout time.Duration
	TrustedProxies  []netip.Addr
	Env             api.Env // MR_STAGE（和營運後台同一個變數）：next 是預備站；沒設是正式：寫入關閉、沒有示範登入
	// Mode 是 MR_GM_MODE：這一份收哪一種身分（ADR-0007 第 4 題，驗收 g-gm-split-modes）。official 只收正式帳號、只列接上的遊戲；
	// demo 只收示範身分，正式帳號、稽核紀錄的資料夾、憑據與遊戲的埠一個都不收（部署成自己的服務 gm-demo，進入點鎖成 demo）。
	// 沒設是只正式（驗收 b-gm-demo-service DS1）；both 是兩種並存，B5 上線之後拆掉。
	Mode          api.Mode
	LedgerTimeout time.Duration // 等遊戲帳本回應的上限
	ChainCheck    time.Duration // MR_GM_CHAIN_CHECK_MS：多久驗一次整條稽核鏈（P-23）
	// Accounts 是 MR_GM_ACCOUNTS：正式帳號設定檔（YAML）的絕對路徑，部署以秘密掛進來。只在預備環境收（ADR-0005 決策 6）。
	Accounts string
	// StateDir 是 MR_STATE_DIR（和營運後台同一個變數）：正式帳號的稽核紀錄放在這個資料夾（部署掛的卷），絕對路徑。
	// 沒設就放在記憶體，重新啟動就清空。
	StateDir string

	// 接遊戲的帳本（ADR-0006：經 svclink 呼叫遊戲的 GM 監聽）。遊戲清單（games.yaml）上每個遊戲服務各讀一個埠 MR_GM_<服務>_PORT；
	// 沒設埠的服務，它的每一本帳都記在替身。正式環境不接（ADR-0006 決策 5）。
	Ports   map[string]uint16 // 遊戲服務 → GM 監聽的埠；只有設了埠的服務
	Project string            // MR_PROJECT：部署的專案名，組出固定身分 <名稱>.<專案>.internal 與位子別名 <專案>-<遊戲>-a、-b
	EdgeNet netip.Prefix      // MR_EDGE_NET：edge 網段；位子別名只接受解析到這個網段裡的位址
	Bundle  string            // MR_SVC_BUNDLE：GM 的用戶端憑據檔，預設 /run/secrets/svc
	// Resolve 把位子別名解析成位址；零值查名稱解析（IPv4）。只給測試換，Load 不設。
	Resolve func(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error)
}

// ErrConfig 是設定不合規定。
var ErrConfig = errors.New("GM 服務的設定不合規定")

// Load 以 lookup（通常是 os.LookupEnv）讀設定並驗證；不認得的值報錯，不猜。
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(k, def string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return def
	}
	if tableErr != nil {
		return Config{}, tableErr
	}
	c := Config{
		Addr: get("MR_ADDR", "127.0.0.1:8080"), AdminAddr: get("MR_ADMIN_ADDR", "127.0.0.1:9090"),
		Project: get("MR_PROJECT", ""), Bundle: get("MR_SVC_BUNDLE", "/run/secrets/svc"), Accounts: get("MR_GM_ACCOUNTS", ""),
		StateDir: get("MR_STATE_DIR", ""),
	}
	// MR_GM_ENV 是改讀 MR_STAGE 之前的變數：還留著表示單元沒照新的設定寫。照舊啟動會安靜地當成正式站（只有示範身分）跑，起不來比較看得出來
	if v, ok := lookup("MR_GM_ENV"); ok && v != "" {
		return c, fmt.Errorf("MR_GM_ENV 已經不用，環境改設 MR_STAGE（next 或 prod）：%w", ErrConfig)
	}
	var err error
	if c.Env, err = api.ParseEnv(get("MR_STAGE", "")); err != nil {
		return c, fmt.Errorf("MR_STAGE：%w：%w", ErrConfig, err)
	}
	if c.Mode, err = api.ParseMode(get("MR_GM_MODE", "")); err != nil {
		return c, fmt.Errorf("MR_GM_MODE：%w：%w", ErrConfig, err)
	}
	// 只示範的一份手上不放任何鑰匙（ADR-0007 第 4 題）：給了就起不來，不是安靜地不用。
	if _, bundle := lookup("MR_SVC_BUNDLE"); c.Mode == api.ModeDemo && (c.Accounts != "" || c.StateDir != "" || bundle) {
		return c, fmt.Errorf("MR_GM_MODE=demo 不收正式帳號（MR_GM_ACCOUNTS）、稽核紀錄的資料夾（MR_STATE_DIR）與憑據（MR_SVC_BUNDLE）：%w", ErrConfig)
	}
	if c.Accounts != "" && (c.Env.DemoOnly() || !filepath.IsAbs(c.Accounts)) {
		return c, fmt.Errorf("MR_GM_ACCOUNTS 只在 MR_STAGE=next（預備站與本機）收、要是絕對路徑：%w", ErrConfig)
	}
	if c.StateDir != "" && !filepath.IsAbs(c.StateDir) {
		return c, fmt.Errorf("MR_STATE_DIR %q 要是絕對路徑：%w", c.StateDir, ErrConfig)
	}
	if c.ShutdownTimeout, err = ms(get("MR_SHUTDOWN_TIMEOUT_MS", "30000")); err != nil {
		return c, fmt.Errorf("MR_SHUTDOWN_TIMEOUT_MS：%w", err)
	}
	if c.LedgerTimeout, err = ms(get("MR_GM_LEDGER_TIMEOUT_MS", "5000")); err != nil || c.LedgerTimeout == 0 || c.LedgerTimeout >= c.ShutdownTimeout {
		return c, fmt.Errorf("MR_GM_LEDGER_TIMEOUT_MS 要大於 0、小於停止寬限：%w", ErrConfig)
	}
	if c.TrustedProxies, err = proxies(get("MR_TRUSTED_PROXIES", "")); err != nil {
		return c, fmt.Errorf("MR_TRUSTED_PROXIES：%w", err)
	}
	if !privateAddr(c.AdminAddr) {
		return c, fmt.Errorf("MR_ADMIN_ADDR %q 只能綁本機或私有網段：%w", c.AdminAddr, ErrConfig)
	}
	if c.ChainCheck, err = ms(get("MR_GM_CHAIN_CHECK_MS", "60000")); err != nil || c.ChainCheck < time.Second {
		return c, fmt.Errorf("MR_GM_CHAIN_CHECK_MS 至少 1000：%w", ErrConfig)
	}
	c.Ports = map[string]uint16{}
	for _, svc := range services(table) {
		var p uint16
		if p, err = port(get(portVar(svc), "")); err != nil {
			return c, fmt.Errorf("%s：%w", portVar(svc), err)
		}
		if p != 0 {
			c.Ports[svc] = p
		}
	}
	if len(c.Ports) == 0 {
		return c, nil
	}
	if c.Mode == api.ModeDemo {
		return c, fmt.Errorf("MR_GM_MODE=demo 不接遊戲（沒有任何 MR_GM_<服務>_PORT）：%w", ErrConfig)
	}
	if c.Env.DemoOnly() {
		return c, fmt.Errorf("正式環境只有示範身分，不接遊戲的帳本（ADR-0005 決策 5、ADR-0006 決策 5）：%w", ErrConfig)
	}
	if _, idErr := svclink.ParseIdentity(string(identity("gm", c.Project))); idErr != nil {
		return c, fmt.Errorf("MR_PROJECT %q：%w：%w", c.Project, ErrConfig, idErr)
	}
	if c.EdgeNet, err = edge(get("MR_EDGE_NET", "")); err != nil {
		return c, fmt.Errorf("MR_EDGE_NET：%w", err)
	}
	if !filepath.IsAbs(c.Bundle) {
		return c, fmt.Errorf("MR_SVC_BUNDLE %q 要是絕對路徑：%w", c.Bundle, ErrConfig)
	}
	return c, nil
}

// Masked 是可以寫進日誌的設定（沒有秘密：憑據只記路徑）。每個遊戲服務記一個 <服務>_port，沒設是 0。
func (c Config) Masked() []any {
	out := []any{
		"addr", c.Addr, "admin_addr", c.AdminAddr, "env", string(c.Env), "mode", string(c.Mode), "trusted_proxies", fmt.Sprint(c.TrustedProxies), "project", c.Project,
	}
	for _, svc := range services(table) {
		out = append(out, svc+"_port", c.Ports[svc])
	}
	return append(out, "edge_net", c.EdgeNet.String(), "bundle", c.Bundle, "accounts", c.Accounts, "state_dir", c.StateDir)
}

// identity 是固定身分 <名稱>.<專案>.internal（ADR-0006 決策 2）。
func identity(name, project string) svclink.Identity {
	return svclink.Identity(name + "." + project + ".internal")
}

// edge 只收 IPv4 /24 或更窄、寫成網段起點的網段（同遊戲端 svclink.ServerConfig.Edge），而且要是私有或本機網段。
func edge(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() || (!p.Addr().IsPrivate() && !p.Addr().IsLoopback()) || p.Bits() < 24 || p.Masked() != p {
		return netip.Prefix{}, fmt.Errorf("%q 不是私有或本機、/24 以內、對齊的 IPv4 網段：%w", s, ErrConfig)
	}
	return p, nil
}

func port(s string) (uint16, error) {
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("%q 不是 1 到 65535 的埠：%w", s, ErrConfig)
	}
	return uint16(v), nil
}

// privateAddr：管理埠不得綁全部介面（省略主機、0.0.0.0、::）或公網位址；主機名照用（部署平台的內網名稱）。
func privateAddr(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil || h == "" {
		return false
	}
	ip, err := netip.ParseAddr(h)
	return err != nil || ip.IsLoopback() || ip.IsPrivate()
}

// proxies 只收單一位址，而且要是本機或私有網段；不收主機名與網段（理由同百家樂的設定，docs/backend.md §3）。
func proxies(s string) ([]netip.Addr, error) {
	var out []netip.Addr
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil || a.Zone() != "" || (!a.Unmap().IsLoopback() && !a.Unmap().IsPrivate()) {
			return nil, fmt.Errorf("%q 不是本機或私有網段的單一位址：%w", item, ErrConfig)
		}
		out = append(out, a.Unmap())
	}
	return out, nil
}

func ms(s string) (time.Duration, error) {
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%q 不是毫秒數：%w", s, ErrConfig)
	}
	return time.Duration(v) * time.Millisecond, nil
}
