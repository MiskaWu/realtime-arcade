package backoffice

import (
	"fmt"
	"time"
)

// 分桶依台北時間對齊（UTC+8，無日光節約；SPEC §4）。
const (
	minuteMs        = int64(60_000)
	hourMs          = 60 * minuteMs
	dayMs           = 24 * hourMs
	allRangeLimitMs = 366 * dayMs // BUCKET_ALL 一次最多 366 天（SPEC §4）
)

var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

func floorMinute(ms int64) int64 {
	return ms - ((ms%minuteMs)+minuteMs)%minuteMs
}

func ceilMinute(ms int64) int64 {
	f := floorMinute(ms)
	if f == ms {
		return ms
	}
	return f + minuteMs
}

// dayStart 回傳台北時間某一天 00:00 的毫秒。
func dayStart(day string) (int64, error) {
	t, err := time.ParseInLocation(time.DateOnly, day, taipei)
	if err != nil {
		return 0, fmt.Errorf("日期 %q 不是 YYYY-MM-DD: %w", day, err)
	}
	return t.UnixMilli(), nil
}

// chunks 把 [from, to) 切成每段不超過 limit 的區間（端點都對齊分鐘時，每段也對齊）。
func chunks(from, to, limit int64) [][2]int64 {
	var out [][2]int64
	for s := from; s < to; s += limit {
		out = append(out, [2]int64{s, min(s+limit, to)})
	}
	return out
}
