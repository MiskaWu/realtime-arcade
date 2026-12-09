package table

import "github.com/prometheus/client_golang/prometheus"

// Metrics 是牌桌與連線的指標；標籤不放玩家或局號。
type Metrics struct {
	Players      prometheus.Gauge
	Connections  prometheus.Gauge
	CloseTotal   *prometheus.CounterVec
	WriteTimeout prometheus.Counter
}

// NewMetrics 建立並註冊指標；reg 為 nil 時不註冊（測試用）。
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		Players:      prometheus.NewGauge(prometheus.GaugeOpts{Name: "baccarat_table_players", Help: "桌上的玩家數"}),
		Connections:  prometheus.NewGauge(prometheus.GaugeOpts{Name: "baccarat_ws_connections", Help: "WebSocket 連線數"}),
		CloseTotal:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "baccarat_ws_close_total", Help: "伺服器主動關線"}, []string{"code"}),
		WriteTimeout: prometheus.NewCounter(prometheus.CounterOpts{Name: "baccarat_ws_write_timeout_total", Help: "寫入逾時"}),
	}
	if reg != nil {
		reg.MustRegister(m.Players, m.Connections, m.CloseTotal, m.WriteTimeout)
	}
	return m
}
