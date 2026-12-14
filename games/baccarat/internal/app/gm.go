package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// gmPerSource 是 GM 監聽每個來源同時的連線上限（ADR-0006 決策 8；GM 伺服器一個執行個體）。
const gmPerSource = 8

// newGMLink 組 GM 監聽（ADR-0006 決策 2、7、8）：platform/svclink 的雙向憑證監聽，自己是 baccarat.<專案>.internal，
// 只收 gm.<專案>.internal、控制範圍。和統計監聽同一份憑據、各自一個 svclink.Server：各自的連線計數，灌一個擠不到另一個。
// 路由是 gmapi：調整是寫入（冪等鍵、預期的位子與開機編號由 svclink 先驗），查餘額是讀取。還沒開始收連線：呼叫端 Start。
func newGMLink(cfg config.Config, h *gmapi.Handler, addr netip.AddrPort, now func() time.Time, logger *slog.Logger) (*svclink.Server, error) {
	bundle, err := loadBundle(cfg, now)
	if err != nil {
		return nil, err
	}
	caller, err := svclink.ParseIdentity("gm." + cfg.Project + ".internal")
	if err != nil {
		return nil, fmt.Errorf("GM 的身分（MR_PROJECT）: %w", err)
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

// startGM 開 GM 監聽，回傳實際綁到的位址。沒設定 MR_GM_PORT（或正式環境）時什麼都不做。
func (a *App) startGM() (string, error) {
	if a.gm == nil {
		return "", nil
	}
	link, addr, err := a.startLink(a.cfg.GMPort, func(ap netip.AddrPort) (*svclink.Server, error) {
		return newGMLink(a.cfg, a.gm, ap, a.clock.Now, a.logger.With("link", "gm"))
	})
	if err != nil {
		return "", fmt.Errorf("開 GM 監聽: %w", err)
	}
	a.gmLink = link
	return addr, nil
}

// GMHandler 是 GM 監聽背後的兩個端點；沒開 GM 監聽時是 nil。L3 在 synctest 裡不能開真的監聽，直接打它。
func (a *App) GMHandler() http.Handler {
	if a.gm == nil {
		return nil
	}
	return a.gm
}

// closeGM 關 GM 監聽（沒開就什麼都不做）。
func (a *App) closeGM(ctx context.Context) error {
	if a.gmLink == nil {
		return nil
	}
	if err := a.gmLink.Shutdown(ctx); err != nil {
		return fmt.Errorf("關 GM 監聽: %w", err)
	}
	return nil
}
