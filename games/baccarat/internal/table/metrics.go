package table

import "github.com/prometheus/client_golang/prometheus"

// Metrics 是牌桌與連線的指標；標籤不放玩家或局號。
type Metrics struct {
	Players      prometheus.Gauge
	Connections  prometheus.Gauge
	CloseTotal   *prometheus.CounterVec
	WriteTimeout prometheus.Counter
	SourceFull   prometheus.Counter // 同一來源在這桌的座位滿了而擋下的入座（table.md §1）；和桌滿分開計，兩者都以 4005 關線
}

// NewMetrics 建立並註冊指標；reg 為 nil 時不註冊（測試用）。
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		Players:      prometheus.NewGauge(prometheus.GaugeOpts{Name: "baccarat_table_players", Help: "桌上的玩家數"}),
		Connections:  prometheus.NewGauge(prometheus.GaugeOpts{Name: "baccarat_ws_connections", Help: "WebSocket 連線數"}),
		CloseTotal:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "baccarat_ws_close_total", Help: "伺服器主動關線"}, []string{"code"}),
		WriteTimeout: prometheus.NewCounter(prometheus.CounterOpts{Name: "baccarat_ws_write_timeout_total", Help: "寫入逾時"}),
		SourceFull:   prometheus.NewCounter(prometheus.CounterOpts{Name: "baccarat_table_source_full_total", Help: "同一來源在這桌的座位滿了而擋下的入座"}),
	}
	if reg != nil {
		reg.MustRegister(m.Players, m.Connections, m.CloseTotal, m.WriteTimeout, m.SourceFull)
	}
	return m
}
