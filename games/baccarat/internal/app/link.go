package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// startLinks 開設定了的內部監聽（統計與 GM），回傳要寫進啟動日誌的實際位址。兩個都沒設定時什麼都不做。
// 兩個監聽用同一份憑據，所以只讀一次、只判斷一次：憑據過期時兩個都不開、記一筆 Error，照常收玩家（protocol.md §8「憑據過期」）。
// 只放寬過期；其他錯誤照樣回，呼叫端不開始服務。GM 監聽開不起來時，已經開的統計監聽由呼叫端關（closeStats）。
// 憑據與網路介面在這裡才讀（不在 New）：L3 在 synctest 的假時鐘裡只用監聽背後的查詢，憑證的有效期對不上那個時刻。
func (a *App) startLinks(ctx context.Context) ([]any, error) {
	if a.statsSvc == nil && a.gm == nil {
		return nil, nil
	}
	// 先找位址再看憑據：憑據過期也不能蓋掉網段設錯。
	edge, err := a.edgeLookup(a.cfg.EdgeNet)
	if err != nil {
		return nil, fmt.Errorf("找 edge 網段裡自己的位址: %w", err)
	}
	bundle, err := loadBundle(a.cfg, a.clock.Now)
	if errors.Is(err, svclink.ErrExpired) {
		a.logger.ErrorContext(ctx, "內部連線的憑據過期：照常收玩家，統計與 GM 的監聽不開，換憑據並重新部署才恢復", "err", err)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var attrs []any
	if a.statsSvc != nil {
		addr, err := a.startStats(bundle, edge) //nolint:contextcheck // svclink 的監聽不收 context：生命週期由關機時的 closeStats 結束
		if err != nil {
			return nil, fmt.Errorf("開統計監聽: %w", err)
		}
		attrs = append(attrs, "stats", addr)
	}
	if a.gm != nil {
		addr, err := a.startGM(bundle, edge) //nolint:contextcheck // 同統計監聽：生命週期由關機時的 closeGM 結束
		if err != nil {
			return nil, fmt.Errorf("開 GM 監聽: %w", err)
		}
		attrs = append(attrs, "gm", addr)
	}
	return attrs, nil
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
