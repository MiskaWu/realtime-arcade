package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gmlookup"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// gmPerSource 是 GM 監聽每個來源同時的連線上限（ADR-0006 決策 8；GM 伺服器一個執行個體）。
const gmPerSource = 8

// newGMLink 組 GM 監聽（protocol.md §9、ADR-0006 決策 2、8、9）：platform/svclink 的雙向憑證監聽，自己是 memory-rush.<專案>.internal，
// 只收 gm.<專案>.internal、控制範圍。和統計監聽同一份憑據、各自一個 svclink.Server：各自的連線計數，灌一個擠不到另一個。
// 路由只有 gmlookup 的兩條讀取（沒有寫入）。還沒開始收連線：Serve 才 Start。
func newGMLink(cfg config.Config, h *gmlookup.Handler, addr netip.AddrPort, now func() time.Time, logger *slog.Logger) (*svclink.Server, error) {
	self, err := svclink.ParseIdentity(opsstats.GameID + "." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("本遊戲在服務連線裡的身分（MR_PROJECT）: %w", err)
	}
	caller, err := svclink.ParseIdentity("gm." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("GM 的身分（MR_PROJECT）: %w", err)
	}
	pem, err := os.ReadFile(cfg.SvcBundle)
	if err != nil {
		return nil, fmt.Errorf("讀服務連線憑據: %w", err)
	}
	bundle, err := svclink.LoadBundle(pem, self, svclink.RoleServer, now())
	if err != nil {
		return nil, fmt.Errorf("載入服務連線憑據: %w", err)
	}
	srv, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: bundle, Addr: addr, Edge: cfg.EdgeNet, Caller: caller, Scope: svclink.ScopeControl(),
		Slot: cfg.Slot, PerSource: gmPerSource, Now: now, Logger: logger,
	}, h.Routes()...)
	if err != nil {
		return nil, fmt.Errorf("建立 GM 監聽: %w", err)
	}
	return srv, nil
}

// newGM 組 GM 的查詢與監聽；監聽綁在自己在 edge 網段的位址。查詢讀的是伺服器原本的儲存（連線池），不另開資料庫帳號。
func (a *App) newGM(cfg config.Config, logger *slog.Logger) error {
	edge, err := a.edgeLookup(cfg.EdgeNet)
	if err != nil {
		return fmt.Errorf("找 edge 網段裡自己的位址: %w", err)
	}
	h, err := gmlookup.New(gmlookup.Config{Reader: a.store, PerHour: cfg.GMLookupsPerHour, Now: a.clock.Now, Logger: logger})
	if err != nil {
		return fmt.Errorf("GM 查詢: %w", err)
	}
	link, err := newGMLink(cfg, h, netip.AddrPortFrom(edge, cfg.GMPort), a.clock.Now, logger)
	if err != nil {
		return err
	}
	a.gm, a.gmLink = h, link
	return nil
}

// GMHandler 是 GM 監聽背後的兩條讀取路由；沒開 GM 監聽時是 nil。L3 在 synctest 裡不能開真的監聽，直接打它。
func (a *App) GMHandler() http.Handler {
	if a.gm == nil {
		return nil
	}
	return a.gm
}

// closeGM 關 GM 監聽（沒開就什麼都不做）：收到停機訊號時最先關，在排空房間之前。
func (a *App) closeGM(ctx context.Context) error {
	if a.gmLink == nil {
		return nil
	}
	if err := a.gmLink.Shutdown(ctx); err != nil {
		return fmt.Errorf("關 GM 監聽: %w", err)
	}
	a.logger.InfoContext(ctx, "GM 監聽已關")
	return nil
}
