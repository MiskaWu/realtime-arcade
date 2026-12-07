// Package loadtest 是 L5 壓測：逐步加房、從管理埠的 /metrics 量 tick 耗時與抖動，輸出帶環境的結果檔（verification.md §L5）。
package loadtest

import (
	"bufio"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Scrape 是一次 /metrics 抓取：序列名稱（含標籤）→ 值。
type Scrape map[string]float64

// ParseText 解析 Prometheus 文字格式；只取「名稱{標籤} 值」的樣本行，忽略註解與時間戳。
func ParseText(r io.Reader) (Scrape, error) {
	s := Scrape{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line[strings.LastIndexByte(line, '}')+1:])
		key := line
		if i := strings.LastIndexByte(line, '}'); i >= 0 {
			key = line[:i+1]
		} else if len(fields) > 0 {
			key = strings.Fields(line)[0]
			fields = strings.Fields(line)[1:]
		}
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			continue
		}
		s[key] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err //nolint:wrapcheck // 讀取錯誤原樣回報
	}
	return s, nil
}

// Sum 加總名稱相同（不論標籤）的序列；名稱須完全相符。
func (s Scrape) Sum(name string) float64 {
	var t float64
	for k, v := range s {
		if k == name || strings.HasPrefix(k, name+"{") {
			t += v
		}
	}
	return t
}

// Get 取單一序列（找不到為 0）。
func (s Scrape) Get(key string) float64 { return s[key] }

type bucket struct {
	le    float64
	count float64
}

// buckets 取直方圖的累積桶（只取標籤恰為 le 的序列，或帶 extra 標籤者）。
func (s Scrape) buckets(name, extra string) []bucket {
	prefix := name + "_bucket{"
	if extra != "" {
		prefix += extra + ","
	}
	var bs []bucket
	for k, v := range s {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		le, ok := strings.CutPrefix(rest, `le="`)
		if !ok {
			continue
		}
		le = strings.TrimSuffix(le, `"}`)
		f := math.Inf(1)
		if le != "+Inf" {
			var err error
			if f, err = strconv.ParseFloat(le, 64); err != nil {
				continue
			}
		}
		bs = append(bs, bucket{le: f, count: v})
	}
	sort.Slice(bs, func(i, j int) bool { return bs[i].le < bs[j].le })
	return bs
}

// Quantile 以兩次抓取之間的增量估直方圖分位數（桶內線性內插，同 PromQL histogram_quantile）。
// 沒有新樣本時回 NaN。
func Quantile(q float64, before, after Scrape, name, extra string) float64 {
	b1, b0 := after.buckets(name, extra), before.buckets(name, extra)
	prev := map[float64]float64{}
	for _, b := range b0 {
		prev[b.le] = b.count
	}
	delta := make([]bucket, len(b1))
	for i, b := range b1 {
		delta[i] = bucket{le: b.le, count: b.count - prev[b.le]}
	}
	if len(delta) == 0 || delta[len(delta)-1].count <= 0 {
		return math.NaN()
	}
	total := delta[len(delta)-1].count
	rank := q * total
	lower, lowerCount := 0.0, 0.0
	for _, b := range delta {
		if b.count >= rank {
			if math.IsInf(b.le, 1) {
				return lower // 落在最後一個有限桶之上：回報該桶上界（保守地低估，結果檔另記樣本數）
			}
			if b.count == lowerCount {
				return b.le
			}
			return lower + (b.le-lower)*(rank-lowerCount)/(b.count-lowerCount)
		}
		lower, lowerCount = b.le, b.count
	}
	return lower
}
