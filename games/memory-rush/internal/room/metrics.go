package room

import (
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// Metrics 是房間與連線的指標（backend.md §7）；標籤不放 room_id、player_id。
type Metrics struct {
	RoomsActive  prometheus.Gauge
	Connections  prometheus.Gauge
	TickDuration prometheus.Histogram
	TickLateness prometheus.Histogram
	FrameBytes   *prometheus.HistogramVec
	FireTotal    *prometheus.CounterVec
	CloseTotal   *prometheus.CounterVec
	SlowConsumer prometheus.Counter
	WriteTimeout prometheus.Counter
	InputDropped prometheus.Counter
	RateLimited  prometheus.Counter
	RTPRatio     prometheus.Gauge

	// 全服累計，跨房間共用；只為算 RTPRatio（game-rules.md §1：分母只計命中的押注）。
	paid, wagered atomic.Uint64
}

// NewMetrics 建立並註冊指標；reg 為 nil 時不註冊（測試用）。
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		RoomsActive:  prometheus.NewGauge(prometheus.GaugeOpts{Name: "mr_rooms_active", Help: "進行中的房間數"}),
		Connections:  prometheus.NewGauge(prometheus.GaugeOpts{Name: "mr_ws_connections", Help: "WebSocket 連線數"}),
		TickDuration: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "mr_tick_duration_seconds", Help: "sim.Step + 編碼 + 扇出", Buckets: prometheus.ExponentialBuckets(0.00002, 2, 14)}),
		TickLateness: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "mr_tick_lateness_seconds", Help: "實際 tick 時刻與排程差", Buckets: prometheus.ExponentialBuckets(0.0001, 2, 14)}),
		FrameBytes:   prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "mr_frame_bytes", Help: "下行訊息大小", Buckets: prometheus.ExponentialBuckets(8, 2, 12)}, []string{"type"}),
		FireTotal:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "mr_fire_total", Help: "開火結果"}, []string{"result"}),
		CloseTotal:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "mr_ws_close_total", Help: "伺服器主動關線"}, []string{"code"}),
		SlowConsumer: prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_ws_slow_consumer_total", Help: "寫佇列滿被踢"}),
		WriteTimeout: prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_ws_write_timeout_total", Help: "寫入逾時"}),
		InputDropped: prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_room_input_dropped_total", Help: "房間輸入佇列滿"}),
		RateLimited:  prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_ws_rate_limited_total", Help: "連線超速"}),
		RTPRatio:     prometheus.NewGauge(prometheus.GaugeOpts{Name: "mr_rtp_ratio", Help: "全服累計派彩／已結算押注"}),
	}
	if reg != nil {
		reg.MustRegister(m.RoomsActive, m.Connections, m.TickDuration, m.TickLateness, m.FrameBytes, m.FireTotal,
			m.CloseTotal, m.SlowConsumer, m.WriteTimeout, m.InputDropped, m.RateLimited, m.RTPRatio)
	}
	return m
}

// SettleHit 記一次命中：押注進分母，派彩（未擊殺或假貨為 0）進分子。
func (m *Metrics) SettleHit(bet uint8, payout uint64) {
	w := m.wagered.Add(uint64(bet))
	p := m.paid.Add(payout)
	if w > 0 {
		m.RTPRatio.Set(float64(p) / float64(w))
	}
}
