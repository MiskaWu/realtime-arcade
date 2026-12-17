package app

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// statsPerSource 是統計監聽每個來源同時的連線上限（ADR-0006；營運後台一個執行個體）。
const statsPerSource = 8

// EdgeLookup 找自己在 edge 網段的位址。預設是 svclink.EdgeAddr（讀網路介面）。
type EdgeLookup func(netip.Prefix) (netip.Addr, error)

// Option 調整 New 的組裝（測試用）。
type Option func(*App)

// WithEdgeLookup 換掉找 edge 位址的方法（測試用：開發機上沒有 edge 網段）。
func WithEdgeLookup(f EdgeLookup) Option { return func(a *App) { a.edgeLookup = f } }

// newStatsLink 組統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）：platform/svclink 的雙向憑證監聽，
// 自己是 slots.<專案>.internal，只收 backoffice.<專案>.internal、backoffice 範圍；路由是 opsmetrics 外殼
// （營運金鑰、範圍檢查、同時查詢的名額），背後是 b。還沒開始收連線：Serve 才 Start。
func newStatsLink(cfg config.Config, b opsmetrics.Backend, addr netip.AddrPort, now func() time.Time, logger *slog.Logger) (*svclink.Server, error) {
	caller, err := svclink.ParseIdentity("backoffice." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("營運後台的身分（MR_PROJECT）: %w", err)
	}
	keys, err := opsmetrics.NewKeys(cfg.OpsKeys...)
	if err != nil {
		return nil, fmt.Errorf("營運金鑰: %w", err)
	}
	bundle, err := loadBundle(cfg, now) // 最後才讀：過期會被放過（excuseExpired），前面設錯的先攔下來
	if err != nil {
		return nil, err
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

// excuseExpired 只放過「憑據過期」：記下來、那個監聽留 nil，伺服器照常收玩家。憑據 90 天到期，到期後容器一重啟就走到這裡，
// 不該連玩家一起擋在外面。其他錯誤（設定缺漏、憑據檔壞掉、身分不對）在部署當下就會發生，原樣回傳，伺服器不啟動。
func (a *App) excuseExpired(err error) error {
	if errors.Is(err, svclink.ErrExpired) {
		a.linkExpiry = err
		return nil
	}
	return err
}

// loadBundle 讀服務連線憑據（統計與 GM 的監聽共用一份，各自載入）：自己的身分是 slots.<專案>.internal、伺服器角色。
func loadBundle(cfg config.Config, now func() time.Time) (*svclink.Bundle, error) {
	self, err := svclink.ParseIdentity(opsstats.GameID + "." + cfg.Project + ".internal")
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
