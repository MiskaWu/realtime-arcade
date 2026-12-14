package app

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// statsPerSource 是統計監聽每個來源同時的連線上限（ADR-0006；營運後台一個執行個體）。
const statsPerSource = 8

// EdgeLookup 找自己在 edge 網段的位址。預設是 svclink.EdgeAddr（讀網路介面）。
type EdgeLookup func(netip.Prefix) (netip.Addr, error)

// Option 調整 New 組出來的伺服器。
type Option func(*App)

// WithEdgeLookup 換掉找 edge 位址的方法（測試用：開發機上沒有 edge 網段）。
func WithEdgeLookup(f EdgeLookup) Option { return func(a *App) { a.edgeLookup = f } }

// newStatsLink 組統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）：platform/svclink 的雙向憑證監聽，
// 自己是 baccarat.<專案>.internal，只收 backoffice.<專案>.internal、backoffice 範圍；路由是 opsmetrics 外殼
// （營運金鑰、範圍檢查、同時查詢的名額），背後是 b。還沒開始收連線：呼叫端 Start。
func newStatsLink(cfg config.Config, b opsmetrics.Backend, addr netip.AddrPort, now func() time.Time, logger *slog.Logger) (*svclink.Server, error) {
	bundle, err := loadBundle(cfg, now)
	if err != nil {
		return nil, err
	}
	caller, err := svclink.ParseIdentity("backoffice." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("營運後台的身分（MR_PROJECT）: %w", err)
	}
	keys, err := opsmetrics.NewKeys(cfg.OpsKeys...)
	if err != nil {
		return nil, fmt.Errorf("營運金鑰: %w", err)
	}
	srv, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: bundle, Addr: addr, Edge: cfg.EdgeNet, Caller: caller, Scope: svclink.ScopeBackoffice(),
		Slot: cfg.Slot, PerSource: statsPerSource, Now: now, Logger: logger,
	}, opsmetrics.NewShell(b, logger).Routes(keys)...)
	if err != nil {
		return nil, fmt.Errorf("建立統計監聽: %w", err)
	}
	return srv, nil
}

// startStats 讀憑據、找自己在 edge 網段的位址、開統計監聽，回傳實際綁到的位址。沒設定 MR_STATS_PORT 時什麼都不做。
// 憑據與網路介面在這裡才讀（不在 New）：L3 在 synctest 的假時鐘裡只用監聽背後的查詢，憑證的有效期對不上那個時刻。
func (a *App) startStats() (string, error) {
	if a.statsSvc == nil {
		return "", nil
	}
	link, addr, err := a.startLink(a.cfg.StatsPort, func(ap netip.AddrPort) (*svclink.Server, error) {
		return newStatsLink(a.cfg, a.statsSvc, ap, a.clock.Now, a.logger)
	})
	if err != nil {
		return "", fmt.Errorf("開統計監聽: %w", err)
	}
	a.statsLink = link
	return addr, nil
}

// startLink 找自己在 edge 網段的位址，用 build 組出綁在那裡、埠號 port 的 svclink 監聽並開始收連線，回傳監聽與實際綁到的位址。
func (a *App) startLink(port uint16, build func(netip.AddrPort) (*svclink.Server, error)) (*svclink.Server, string, error) {
	edge, err := a.edgeLookup(a.cfg.EdgeNet)
	if err != nil {
		return nil, "", fmt.Errorf("找 edge 網段裡自己的位址: %w", err)
	}
	link, err := build(netip.AddrPortFrom(edge, port))
	if err != nil {
		return nil, "", err
	}
	addr, err := link.Start()
	if err != nil {
		return nil, "", fmt.Errorf("收連線: %w", err)
	}
	return link, addr.String(), nil
}

// loadBundle 讀服務連線憑據（SvcBundleFile）：統計與 GM 的監聽用同一份、同一個身分 baccarat.<專案>.internal。
func loadBundle(cfg config.Config, now func() time.Time) (*svclink.Bundle, error) {
	self, err := svclink.ParseIdentity(config.ServiceName + "." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("本遊戲在服務連線裡的身分（MR_PROJECT）: %w", err)
	}
	pem, err := os.ReadFile(cfg.SvcBundle)
	if err != nil {
		return nil, fmt.Errorf("讀服務連線憑據: %w", err)
	}
	bundle, err := svclink.LoadBundle(pem, self, svclink.RoleServer, now())
	if err != nil {
		return nil, fmt.Errorf("載入服務連線憑據: %w", err)
	}
	return bundle, nil
}
