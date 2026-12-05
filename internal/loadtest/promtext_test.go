package loadtest

import (
	"math"
	"strings"
	"testing"
)

const sample = `# HELP mr_tick_duration_seconds x
# TYPE mr_tick_duration_seconds histogram
mr_tick_duration_seconds_bucket{le="0.001"} 50
mr_tick_duration_seconds_bucket{le="0.002"} 90
mr_tick_duration_seconds_bucket{le="0.004"} 100
mr_tick_duration_seconds_bucket{le="+Inf"} 100
mr_tick_duration_seconds_sum 0.15
mr_tick_duration_seconds_count 100
mr_frame_bytes_sum{type="frame"} 1000
mr_frame_bytes_sum{type="snapshot"} 500
mr_rooms_active 3
`

func TestParseAndQuantile(t *testing.T) {
	after, err := ParseText(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := after.Get("mr_rooms_active"); got != 3 {
		t.Errorf("gauge = %v", got)
	}
	if got := after.Sum("mr_frame_bytes_sum"); got != 1500 {
		t.Errorf("跨標籤加總 = %v，應為 1500", got)
	}
	before := Scrape{}
	cases := []struct{ q, want float64 }{
		{0.5, 0.001},   // 第 50 筆剛好在第一桶上界
		{0.7, 0.0015},  // 第 70 筆：0.001 + 0.001 × 20/40
		{0.95, 0.003},  // 第 95 筆：0.002 + 0.002 × 5/10
		{0.99, 0.0038}, // 第 99 筆：0.002 + 0.002 × 9/10
		{1.0, 0.004},
	}
	for _, c := range cases {
		if got := Quantile(c.q, before, after, "mr_tick_duration_seconds", ""); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("p%v = %v，應為 %v", c.q*100, got, c.want)
		}
	}
	// 增量：兩次抓取相同時沒有新樣本。
	if got := Quantile(0.99, after, after, "mr_tick_duration_seconds", ""); !math.IsNaN(got) {
		t.Errorf("沒有新樣本應回 NaN，實際 %v", got)
	}
}
