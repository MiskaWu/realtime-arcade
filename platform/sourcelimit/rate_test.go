package sourcelimit_test

import (
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

var t0 = time.Unix(1_800_000_000, 0)

func newRate(t *testing.T, cfg sourcelimit.RateConfig) *sourcelimit.Rate {
	t.Helper()
	r, err := sourcelimit.NewRate(cfg)
	if err != nil {
		t.Fatalf("NewRate(%+v) = %v", cfg, err)
	}
	return r
}

type try struct {
	addr netip.Addr
	at   time.Duration // 距 t0
	want bool
}

func run(t *testing.T, r *sourcelimit.Rate, tries ...try) {
	t.Helper()
	for i, x := range tries {
		if got := r.Allow(x.addr, t0.Add(x.at)); got != x.want {
			t.Fatalf("第 %d 次 Allow(%s, t0%+v) = %v，應為 %v", i, x.addr, x.at, got, x.want)
		}
	}
}

func TestNewRateRejectsBadConfig(t *testing.T) {
	t.Parallel()
	for _, cfg := range []sourcelimit.RateConfig{
		{},
		{Burst: 0, Per: time.Minute, MaxKeys: 1},
		{Burst: 1, Per: 0, MaxKeys: 1},
		{Burst: 1, Per: time.Minute, MaxKeys: 0},
		{Burst: -1, Per: time.Minute, MaxKeys: 1},
		{Burst: 1, Per: -time.Minute, MaxKeys: 1},
		{Burst: 1, Per: time.Minute, MaxKeys: -1},
	} {
		if r, err := sourcelimit.NewRate(cfg); !errors.Is(err, sourcelimit.ErrConfig) || r != nil {
			t.Errorf("NewRate(%+v) = %v, %v，應為 nil, ErrConfig", cfg, r, err)
		}
	}
}

// 權杖桶：一開始有 Burst 個，每 Per 補滿 Burst 個（連續地補）。
func TestRateBurstThenRefill(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 3, Per: time.Minute, MaxKeys: 10})
	run(t, r,
		try{v4a, 0, true}, try{v4a, 0, true}, try{v4a, 0, true}, try{v4a, 0, false},
		try{v4a, 19 * time.Second, false}, // 補了 0.95 個
		try{v4a, 21 * time.Second, true},  // 補到 1.05 個
		try{v4a, 21 * time.Second, false},
		try{v4a, 2 * time.Minute, true}, try{v4a, 2 * time.Minute, true}, try{v4a, 2 * time.Minute, true}, // 最多補到 Burst
		try{v4a, 2 * time.Minute, false},
	)
	if s := r.Stats(); s.Keys != 1 || s.Limited != 4 || s.Dropped != 0 {
		t.Fatalf("Stats() = %+v，應為 1 個來源、拒絕 4 次", s)
	}
}

// #114 P-02：IPv6 以 /64 為鍵，換位址繞不過。
func TestRateKeysBySource(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 1, Per: time.Minute, MaxKeys: 10})
	run(t, r,
		try{v4a, 0, true}, try{v4aMap, 0, false},
		try{v6a, 0, true}, try{v6aSame, 0, false},
		try{v6b, 0, true},
		try{invalid, 0, true}, try{netip.Addr{}, 0, false},
	)
}

// 時鐘倒退：不多給（倒退不補），也不少給（之後照原本的時間補）。
func TestRateClockBackwards(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 1, Per: time.Minute, MaxKeys: 10})
	run(t, r,
		try{v4a, 0, true},
		try{v4a, -time.Hour, false},
		try{v4a, 59 * time.Second, false},
		try{v4a, 61 * time.Second, true},
	)
}

// 表滿時先擠掉已經補滿的來源（等於沒有紀錄），抽樣裡都沒有補滿的，才擠掉最久沒動的一筆並計數。
// 表只有 4 筆、小於抽樣數，所以抽樣涵蓋整張表，結果是確定的。
func TestRateEvictsIdleFirst(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 2, Per: time.Minute, MaxKeys: 4})
	a := v4a
	others := []netip.Addr{v4b, v4c, v6a} // 各用掉一個，t0+61s 時已經補滿
	fresh := []netip.Addr{v6b, invalid, netip.MustParseAddr("198.51.100.1")}
	for _, o := range others {
		run(t, r, try{o, 0, true})
	}
	run(t, r, try{a, 30 * time.Second, true}, try{a, 30 * time.Second, true}, try{a, 30 * time.Second, false})
	for _, f := range fresh { // 擠掉的是三個已補滿的
		run(t, r, try{f, 61 * time.Second, true})
	}
	if s := r.Stats(); s.Keys != 4 || s.Dropped != 0 {
		t.Fatalf("擠掉已補滿的來源後 Stats() = %+v，應為 4 筆、沒有擠掉還在用的", s)
	}
	// a 在 t0+62s 只補到 1.07 個：還記得它用過，所以第二次被拒（被擠掉的話會是新的 2 個）
	run(t, r, try{a, 62 * time.Second, true}, try{a, 62 * time.Second, false})
	// 表裡都是還在用的：擠掉最久沒動的（fresh 那三個在 61s，a 在 62s），a 留著
	run(t, r, try{netip.MustParseAddr("198.51.100.2"), 62 * time.Second, true})
	if s := r.Stats(); s.Keys != 4 || s.Dropped != 1 {
		t.Fatalf("擠掉還在用的來源後 Stats() = %+v，應為 4 筆、擠掉 1 筆", s)
	}
	run(t, r, try{a, 62 * time.Second, false})
}

// 沒有上界的參考實作（和遊戲原本的 limiter 同一套算法）。
type refRate struct {
	burst float64
	per   time.Duration
	b     map[netip.Prefix]*refBucket
}

type refBucket struct {
	tokens float64
	last   time.Time
}

func (x *refRate) allow(a netip.Addr, now time.Time) bool {
	k := sourcelimit.Key(a)
	b, ok := x.b[k]
	if !ok {
		b = &refBucket{tokens: x.burst, last: now}
		x.b[k] = b
	}
	if el := now.Sub(b.last); el > 0 {
		b.tokens = min(x.burst, b.tokens+x.burst*el.Seconds()/x.per.Seconds())
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// spent 是參考實作的「現在沒有額度」：沒有紀錄就是有額度；不改任何狀態。
func (x *refRate) spent(a netip.Addr, now time.Time) bool {
	b, ok := x.b[sourcelimit.Key(a)]
	if !ok {
		return false
	}
	tokens := b.tokens
	if el := now.Sub(b.last); el > 0 {
		tokens = min(x.burst, tokens+x.burst*el.Seconds()/x.per.Seconds())
	}
	return tokens < 1
}

// Exhausted 只看不扣（README「登入限流」）：沒有紀錄的來源不建紀錄、不算擋下；用完 Burst 之後為真，補回一個之後為假；
// 同一個 /64 共用；時鐘倒退不補。給「失敗才扣、到了連對的也擋」的用法（老虎機的演練登入）。
func TestRateExhausted(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 2, Per: time.Minute, MaxKeys: 10})
	check := func(a netip.Addr, at time.Duration, want bool) {
		t.Helper()
		if got := r.Exhausted(a, t0.Add(at)); got != want {
			t.Fatalf("Exhausted(%s, t0%+v) = %v，應為 %v", a, at, got, want)
		}
	}
	check(v6a, 0, false)
	if s := r.Stats(); s != (sourcelimit.RateStats{}) {
		t.Fatalf("只查沒有紀錄的來源就建了紀錄或計數：%+v", s)
	}
	run(t, r, try{v6a, 0, true})
	check(v6a, 0, false)
	check(v6a, 0, false)             // 查幾次都不扣
	run(t, r, try{v6aSame, 0, true}) // 同一個 /64
	check(v6a, 0, true)
	check(v6aSame, 0, true)
	check(v6b, 0, false)
	check(v6a, -time.Hour, true) // 倒退不補
	check(v6a, 29*time.Second, true)
	check(v6a, 31*time.Second, false) // 每分鐘 2 個，30 秒補回一個
	run(t, r, try{v6a, 31 * time.Second, true}, try{v6a, 31 * time.Second, false})
	if s := r.Stats(); s.Keys != 1 || s.Limited != 1 {
		t.Fatalf("Stats() = %+v，應為 1 個來源、擋下 1 次（Exhausted 不算擋下）", s)
	}
}

// 表裝得下全部來源時，有上界的版本和參考實作逐次結果相同（上界與擠掉的機制不改變正常情況的結果）。
func TestRateMatchesReference(t *testing.T) {
	t.Parallel()
	distinct := map[netip.Prefix]bool{}
	for _, a := range pool {
		distinct[sourcelimit.Key(a)] = true
	}
	for _, seed := range seeds(16) {
		rnd := newRNG(seed, 0x7a7e)
		cfg := sourcelimit.RateConfig{
			Burst: 1 + rnd.IntN(5), Per: time.Duration(1+rnd.IntN(120)) * time.Second, MaxKeys: len(distinct) + rnd.IntN(3),
		}
		r, err := sourcelimit.NewRate(cfg)
		if err != nil {
			t.Fatalf("種子 %d：%v", seed, err)
		}
		ref := &refRate{burst: float64(cfg.Burst), per: cfg.Per, b: map[netip.Prefix]*refBucket{}}
		now := t0
		var limited uint64
		for step := range 5_000 {
			switch rnd.IntN(10) {
			case 0: // 偶爾倒退
				now = now.Add(-time.Duration(rnd.Int64N(int64(cfg.Per))))
			default:
				now = now.Add(time.Duration(rnd.Int64N(int64(cfg.Per) / 2)))
			}
			// 每一步先查一個隨機的來源：結果和參考實作相同，而且不建紀錄、不扣、不計數（之後的 Allow 與 Stats 照舊比對）
			if q := pool[rnd.IntN(len(pool))]; r.Exhausted(q, now) != ref.spent(q, now) {
				t.Fatalf("種子 %d 第 %d 步 Exhausted(%s)：得到 %v；設定 %+v", seed, step, q, !ref.spent(q, now), cfg)
			}
			if s := r.Stats(); s.Keys != len(ref.b) {
				t.Fatalf("種子 %d 第 %d 步：查過之後表有 %d 筆，應為 %d 筆", seed, step, s.Keys, len(ref.b))
			}
			a := pool[rnd.IntN(len(pool))]
			want := ref.allow(a, now)
			if !want {
				limited++
			}
			if got := r.Allow(a, now); got != want {
				t.Fatalf("種子 %d 第 %d 步 Allow(%s)：得到 %v，參考實作 %v；設定 %+v", seed, step, a, got, want, cfg)
			}
		}
		if s := r.Stats(); s.Keys != len(ref.b) || s.Limited != limited || s.Dropped != 0 {
			t.Fatalf("種子 %d：Stats() = %+v，應為 %d 個來源、拒絕 %d 次、沒有擠掉", seed, s, len(ref.b), limited)
		}
	}
}

// 多個 goroutine 同時呼叫（要配 -race）。
// 表裝得下全部來源時：同一個時間點搶同一個來源，放行的次數剛好是 Burst，不會重複花用。
// 表裝不下時：筆數不超過上限。被擠掉的來源回來會拿到新的 Burst 個，這是表有上界的代價（README「登入限流」）。
func TestRateConcurrent(t *testing.T) {
	t.Parallel()
	const burst = 50
	var others []netip.Addr // 和 v4a 不同來源的位址：同時讓表忙著
	for _, a := range pool {
		if sourcelimit.Key(a) != sourcelimit.Key(v4a) {
			others = append(others, a)
		}
	}
	for _, maxKeys := range []int{len(pool), 3} {
		r := newRate(t, sourcelimit.RateConfig{Burst: burst, Per: time.Hour, MaxKeys: maxKeys})
		var ok atomic.Int64
		var wg sync.WaitGroup
		for g := range 16 {
			wg.Go(func() {
				for i := range 100 {
					if r.Allow(v4a, t0) {
						ok.Add(1)
					}
					r.Allow(others[(g+i)%len(others)], t0.Add(time.Duration(i)*time.Millisecond))
				}
			})
		}
		wg.Wait()
		s := r.Stats()
		if s.Keys > maxKeys {
			t.Fatalf("表上限 %d：表有 %d 筆", maxKeys, s.Keys)
		}
		if n := ok.Load(); maxKeys >= len(pool) && (n != burst || s.Dropped != 0) {
			t.Fatalf("表裝得下全部來源：同一個來源在同一個時間點放行了 %d 次、擠掉 %d 筆，應為 %d 次、0 筆", n, s.Dropped, burst)
		}
	}
}
