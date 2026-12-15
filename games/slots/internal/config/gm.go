package config

import (
	"fmt"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
)

// gmSkippedProd 是給了 MR_GM_PORT 卻不開的原因（啟動時記一筆警告）。
const gmSkippedProd = "MR_STAGE 不是 next（正式環境，或沒設當成正式）：不開 GM 監聽"

// loadGM 讀 GM 監聽（game-rules §18、ADR-0006 決策 2、5、6）：沒有 MR_GM_PORT 不開；只有預備站（MR_STAGE=next）才開，
// 正式環境與沒設 MR_STAGE 給了也不開，其他 GM 設定都不看（決策 5：三道各自擋的其中一道，正式範本本來就沒有這些變數）。
// 沒設當正式，和 GM 服務的預設一致：漏設環境時是關，不是開。
// 上限有預設值，設定超過寫死的天花板就啟動失敗（決策 6）；埠不和公開埠、統計埠相同（比埠號）。連線設定見 loadLink。
func (c *Config) loadGM(get func(k, def string) string) error {
	port := get("MR_GM_PORT", "")
	if port == "" {
		return nil
	}
	if c.Stage != engine.StageNext { // 只有預備站開（ADR-0006 決策 5）；沒設 MR_STAGE 在 Load 已當成 prod
		c.GMSkipped = gmSkippedProd
		return nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return fmt.Errorf("MR_GM_PORT %q 要是 1 到 65535: %w", port, ErrInvalid)
	}
	if p, _ := addrPort(c.Addr); uint16(n) == p || uint16(n) == c.StatsPort { // Load 已確認 MR_ADDR 的埠是數字
		return fmt.Errorf("MR_GM_PORT 不得與 MR_ADDR、MR_STATS_PORT 的埠相同: %w", ErrInvalid)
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
