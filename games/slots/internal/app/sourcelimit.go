package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 每來源上限的固定值（game-rules §16）。連線的五個上限與訪客登入的次數是設定（MR_CONN_*、MR_GUEST_PER_MIN）。
const (
	limitSources     = 10_000      // 訪客登入與演練登入失敗的限流表最多記幾個來源（量過 1 萬筆約 2 MiB）
	drillFailsPerMin = 10          // 演練登入每個來源每分鐘可以失敗幾次（platform/opsmetrics/SPEC.md §3）
	reportEvery      = time.Minute // 計數多久對一次日誌
)

// sourceLimits 是公開埠的每來源上限（#114 P-01、P-02、P-03；platform/sourcelimit）：
// /v1/ws 的連線、訪客登入、演練登入的失敗次數，鍵都是同一種來源（IPv4 位址、IPv6 一個 /64）。
type sourceLimits struct {
	conns      *sourcelimit.Conns
	guests     *sourcelimit.Rate
	drillFails *sourcelimit.Rate
}

// newSourceLimits 照設定建立；設定不合理回 sourcelimit.ErrConfig，伺服器不啟動。
func newSourceLimits(cfg config.Config) (sourceLimits, error) {
	conns, err := sourcelimit.NewConns(sourcelimit.ConnConfig(cfg.Conn))
	if err != nil {
		return sourceLimits{}, fmt.Errorf("建立每來源的連線上限: %w", err)
	}
	guests, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: cfg.GuestPerMin, Per: time.Minute, MaxKeys: limitSources})
	if err != nil {
		return sourceLimits{}, fmt.Errorf("建立訪客登入的限流: %w", err)
	}
	drillFails, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: drillFailsPerMin, Per: time.Minute, MaxKeys: limitSources})
	if err != nil {
		return sourceLimits{}, fmt.Errorf("建立演練登入的失敗上限: %w", err)
	}
	return sourceLimits{conns: conns, guests: guests, drillFails: drillFails}, nil
}

// limitCounts 是對日誌用的計數。
type limitCounts struct {
	conns              sourcelimit.ConnStats
	guests, drillFails sourcelimit.RateStats
}

func (l sourceLimits) counts() limitCounts {
	return limitCounts{conns: l.conns.Stats(), guests: l.guests.Stats(), drillFails: l.drillFails.Stats()}
}

// grew 回報有沒有新的拒絕、擠掉、登入被擋或表滿擠掉。演練登入每個請求先扣，到了上限之後被擋的也算在 Limited。
func (c limitCounts) grew(prev limitCounts) bool {
	n, p := c.conns, prev.conns
	return n.RejectedPerSource > p.RejectedPerSource || n.RejectedBlockSources > p.RejectedBlockSources ||
		n.RejectedSources > p.RejectedSources || n.RejectedConns > p.RejectedConns ||
		n.EvictedBlockPending > p.EvictedBlockPending || n.EvictedPending > p.EvictedPending ||
		c.guests.Limited > prev.guests.Limited || c.guests.Dropped > prev.guests.Dropped ||
		c.drillFails.Limited > prev.drillFails.Limited || c.drillFails.Dropped > prev.drillFails.Dropped
}

// report 在 grew 時把全部計數印成一行警告（老虎機沒有指標端點，platform/sourcelimit README 第 6 步），回傳這次的計數。
// rejected_block_sources 變多表示有人灌，或某個區塊（/24、/48）的人多到該調高上限。平常沒變就不印。
func (l sourceLimits) report(ctx context.Context, logger *slog.Logger, prev limitCounts) limitCounts {
	c := l.counts()
	if !c.grew(prev) {
		return c
	}
	s := c.conns
	logger.WarnContext(ctx, "每來源上限擋下了連線或登入",
		"sources", s.Sources, "blocks", s.Blocks, "conns", s.Conns, "pending", s.Pending,
		"rejected_per_source", s.RejectedPerSource, "rejected_block_sources", s.RejectedBlockSources,
		"rejected_sources", s.RejectedSources, "rejected_conns", s.RejectedConns,
		"evicted_block", s.EvictedBlockPending, "evicted_global", s.EvictedPending,
		"guest_sources", c.guests.Keys, "guest_limited", c.guests.Limited, "guest_dropped", c.guests.Dropped,
		"drill_fail_sources", c.drillFails.Keys, "drill_fail_limited", c.drillFails.Limited, "drill_fail_dropped", c.drillFails.Dropped,
	)
	return c
}

// watch 每 tick 對一次計數，到 ctx 取消為止。
func (l sourceLimits) watch(ctx context.Context, logger *slog.Logger, tick <-chan time.Time) {
	var prev limitCounts
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			prev = l.report(ctx, logger, prev)
		}
	}
}
