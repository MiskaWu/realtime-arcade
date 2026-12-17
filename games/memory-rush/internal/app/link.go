package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// openLinks 組兩個內部監聽（還沒開始收連線：Serve 才 Start）。
//   - 統計（platform/opsmetrics/SPEC.md §2、ADR-0006）：有 MR_STATS_PORT 才開（接上營運後台的環境），沒有就不開、啟動照常。
//   - GM（protocol.md §9、ADR-0006 決策 5）：有 MR_GM_PORT、而且 MR_STAGE=next 才開（讀設定時已判斷）；給了卻不開時記原因。
//
// 組不起來就回錯誤、伺服器不啟動：設定錯在部署當下就會發現，舊版照常服務。唯一的例外是憑據過期（svclink.ErrExpired）：
// 那是部署之後才發生的，下一次重啟不能把玩家擋在外面，所以監聽不開、記一筆 Error、照常啟動（驗收 m-link-expired）。
func (a *App) openLinks(ctx context.Context, cfg config.Config, build string, logger *slog.Logger) error {
	var expired error
	if cfg.StatsPort != 0 {
		err := a.newStats(cfg, build, a.clock, logger)
		if err != nil && !errors.Is(err, svclink.ErrExpired) {
			return err
		}
		expired = err
	} else {
		logger.WarnContext(ctx, "沒有設定 MR_STATS_PORT，統計監聽不開")
	}
	switch {
	case cfg.GMPort != 0:
		err := a.newGM(cfg, logger.With("link", "gm"))
		if err != nil && !errors.Is(err, svclink.ErrExpired) {
			return err
		}
		expired = errors.Join(expired, err)
	case cfg.GMSkipped != "":
		logger.WarnContext(ctx, "給了 MR_GM_PORT 但不開 GM 監聽", "reason", cfg.GMSkipped)
	}
	if expired != nil {
		logger.ErrorContext(ctx, "內部連線的憑據過期：內部監聽不開，照常收玩家；要整組重發並重新部署",
			"stats_port", cfg.StatsPort, "gm_port", cfg.GMPort, "err", expired)
	}
	return nil
}
