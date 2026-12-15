package app

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 每來源上限（protocol.md §5）：照設定建立，計數接成指標（拒絕依原因、擠掉依範圍分開，登入被擋與表裡的來源數也看得到）。
func TestSourceLimits(t *testing.T) {
	t.Parallel()
	cfg := config.Config{GuestPerMin: 1, Conn: config.ConnLimits{PerSource: 1, Pending: 4, MaxSources: 4, BlockPending: 4, BlockSources: 4}}
	reg := prometheus.NewRegistry()
	conns, guests, err := newSourceLimits(cfg, reg)
	if err != nil {
		t.Fatal(err)
	}
	src := netip.MustParseAddr("198.51.100.7")
	tk, err := conns.Acquire(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.Release()
	if _, err = conns.Acquire(src); !errors.Is(err, sourcelimit.ErrPerSource) {
		t.Fatalf("同一來源的第二條：%v，要 ErrPerSource（PerSource 沒照設定）", err)
	}
	now := time.Now()
	guests.Allow(src, now)
	if guests.Allow(src, now) {
		t.Fatal("登入第二次應被擋（Burst 沒照 GuestPerMin）")
	}

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			var name strings.Builder
			name.WriteString(mf.GetName())
			for _, l := range m.GetLabel() {
				name.WriteString("{" + l.GetName() + "=" + l.GetValue() + "}")
			}
			got[name.String()] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
		}
	}
	want := map[string]float64{
		"mr_sourcelimit_sources":                              0,
		"mr_sourcelimit_blocks":                               1,
		"mr_sourcelimit_conns":                                1,
		"mr_sourcelimit_pending":                              1,
		"mr_sourcelimit_rejected_total{reason=per_source}":    1,
		"mr_sourcelimit_rejected_total{reason=block_sources}": 0,
		"mr_sourcelimit_rejected_total{reason=sources}":       0,
		"mr_sourcelimit_rejected_total{reason=conns}":         0,
		"mr_sourcelimit_evicted_total{scope=block}":           0,
		"mr_sourcelimit_evicted_total{scope=global}":          0,
		"mr_guest_login_sources":                              1,
		"mr_guest_login_limited_total":                        1,
		"mr_guest_login_dropped_total":                        0,
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %v（有沒有：%v），要 %v", k, g, ok, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("指標有 %d 個，要 %d 個：%v", len(got), len(want), got)
	}
}

// 設定不合理時（例如 GuestPerMin 是 0）建立失敗，啟動跟著失敗。
func TestSourceLimitsRejectBadConfig(t *testing.T) {
	t.Parallel()
	cfg := config.Config{GuestPerMin: 0, Conn: config.ConnLimits{PerSource: 1, Pending: 4, MaxSources: 4, BlockPending: 4, BlockSources: 4}}
	if _, _, err := newSourceLimits(cfg, prometheus.NewRegistry()); err == nil {
		t.Fatal("登入次數是 0 應建立失敗")
	}
}
