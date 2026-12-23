package app

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// registry 是管理埠 /metrics 的指標：Go 與程序的基本指標，加上五種限流的計數（驗收 g-gm-limit-metrics）。
// 每個 App 一份註冊表（三款遊戲同一個做法），同一個程序裡建好幾個 App（測試）也不會重複註冊。
// 命名照三款遊戲接 sourcelimit 的慣例：以來源為鍵的三種各有來源數、擋下次數、表滿擠掉的次數，以全體、帳號為鍵的兩種只有擋下次數。
func registry(h *api.API) *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	source := func(name, what string, get func(api.LimitStats) sourcelimit.RateStats) []prometheus.Collector {
		return []prometheus.Collector{
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "gm_" + name + "_sources", Help: what + "的限流表裡的來源數"},
				func() float64 { return float64(get(h.LimitStats()).Keys) }),
			prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "gm_" + name + "_limited_total", Help: what + "被限流擋下的次數"},
				func() float64 { return float64(get(h.LimitStats()).Limited) }),
			prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "gm_" + name + "_dropped_total", Help: what + "的限流表滿了、擠掉還沒補滿的來源的次數"},
				func() float64 { return float64(get(h.LimitStats()).Dropped) }),
		}
	}
	reg.MustRegister(source("read", "每個來源的請求", func(s api.LimitStats) sourcelimit.RateStats { return s.Reads })...)
	reg.MustRegister(source("login", "每個來源的登入", func(s api.LimitStats) sourcelimit.RateStats { return s.Logins })...)
	reg.MustRegister(source("write", "每個來源的寫入", func(s api.LimitStats) sourcelimit.RateStats { return s.Writes })...)
	reg.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "gm_write_global_limited_total", Help: "全部來源合計的寫入被限流擋下的次數"},
			func() float64 { return float64(h.LimitStats().WritesGlobal) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "gm_lookup_limited_total", Help: "每個帳號查局紀錄被限流擋下的次數"},
			func() float64 { return float64(h.LimitStats().Lookups) }),
	)
	return reg
}
