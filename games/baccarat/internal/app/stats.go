package app

import (
	"fmt"
	"log/slog"
	"net/netip"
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
func newStatsLink(cfg config.Config, bundle *svclink.Bundle, b opsmetrics.Backend, addr netip.AddrPort, now func() time.Time, logger *slog.Logger) (*svclink.Server, error) {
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

// startStats 開統計監聽，綁在 edge（自己在 edge 網段的位址），回傳實際綁到的位址。
func (a *App) startStats(bundle *svclink.Bundle, edge netip.Addr) (string, error) {
	link, err := newStatsLink(a.cfg, bundle, a.statsSvc, netip.AddrPortFrom(edge, a.cfg.StatsPort), a.clock.Now, a.logger)
	if err != nil {
		return "", err
	}
	addr, err := link.Start()
	if err != nil {
		return "", fmt.Errorf("收連線: %w", err)
	}
	a.statsLink = link
	return addr.String(), nil
}
