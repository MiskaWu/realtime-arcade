package app

import (
	"fmt"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// guestSources 是訪客登入限流表最多記幾個來源（platform/sourcelimit README 的建議值；量過 1 萬筆約 2 MiB）。
const guestSources = 10_000

// newSourceLimits 建立 /v1/ws 的每來源連線上限與訪客登入的每來源限流（protocol.md §4、§5；#114 P-01、P-02），
// 計數接成指標：拒絕依原因、擠掉依範圍分開。rejected_total{reason="block_sources"} 變多表示有人灌，
// 或某個區塊（/24、/48）的人多到該調高上限。
func newSourceLimits(cfg config.Config, reg prometheus.Registerer) (*sourcelimit.Conns, *sourcelimit.Rate, error) {
	conns, err := sourcelimit.NewConns(sourcelimit.ConnConfig(cfg.Conn))
	if err != nil {
		return nil, nil, fmt.Errorf("建立每來源的連線上限: %w", err)
	}
	guests, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: cfg.GuestPerMin, Per: time.Minute, MaxKeys: guestSources})
	if err != nil {
		return nil, nil, fmt.Errorf("建立訪客登入的限流: %w", err)
	}
	gauge := func(name, help string, get func(sourcelimit.ConnStats) int) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 { return float64(get(conns.Stats())) })
	}
	count := func(name, help string, labels prometheus.Labels, get func(sourcelimit.ConnStats) uint64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help, ConstLabels: labels},
			func() float64 { return float64(get(conns.Stats())) })
	}
	const rejected, evicted = "mr_sourcelimit_rejected_total", "mr_sourcelimit_evicted_total"
	const rejectedHelp, evictedHelp = "每來源上限拒絕的連線（升級之前或握手完成時）", "還沒完成握手就被擠掉的連線"
	reg.MustRegister(
		gauge("mr_sourcelimit_sources", "有完成握手的連線的來源數", func(s sourcelimit.ConnStats) int { return s.Sources }),
		gauge("mr_sourcelimit_blocks", "有連線的區塊數", func(s sourcelimit.ConnStats) int { return s.Blocks }),
		gauge("mr_sourcelimit_conns", "連線數（含被擠掉或被拒、還沒釋放的）", func(s sourcelimit.ConnStats) int { return s.Conns }),
		gauge("mr_sourcelimit_pending", "還沒完成握手的連線數", func(s sourcelimit.ConnStats) int { return s.Pending }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "per_source"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedPerSource }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "block_sources"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedBlockSources }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "sources"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedSources }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "conns"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedConns }),
		count(evicted, evictedHelp, prometheus.Labels{"scope": "block"}, func(s sourcelimit.ConnStats) uint64 { return s.EvictedBlockPending }),
		count(evicted, evictedHelp, prometheus.Labels{"scope": "global"}, func(s sourcelimit.ConnStats) uint64 { return s.EvictedPending }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "mr_guest_login_sources", Help: "訪客登入限流表裡的來源數"},
			func() float64 { return float64(guests.Stats().Keys) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "mr_guest_login_limited_total", Help: "訪客登入被限流擋下的次數"},
			func() float64 { return float64(guests.Stats().Limited) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "mr_guest_login_dropped_total", Help: "限流表滿了、擠掉還沒補滿的來源的次數"},
			func() float64 { return float64(guests.Stats().Dropped) }),
	)
	return conns, guests, nil
}
