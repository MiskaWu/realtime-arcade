package sourcelimit_test

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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

// refund 是參考實作的退回：沒有紀錄就什麼都不做；有紀錄先照時間補，再加一個，不超過 Burst。
func (x *refRate) refund(a netip.Addr, now time.Time) {
	b, ok := x.b[sourcelimit.Key(a)]
	if !ok {
		return
	}
	if el := now.Sub(b.last); el > 0 {
		b.tokens = min(x.burst, b.tokens+x.burst*el.Seconds()/x.per.Seconds())
		b.last = now
	}
	b.tokens = min(x.burst, b.tokens+1)
}

// 驗收 S14：Refund 退回剛扣的一個（README「登入限流」）：只計失敗的用法一律先 Allow、成功才 Refund。
// 沒有紀錄的來源不建紀錄、不計數；同一個 /64 共用；退回之後不超過 Burst；不改擋下的次數。
func TestRateRefund(t *testing.T) {
	t.Parallel()
	r := newRate(t, sourcelimit.RateConfig{Burst: 2, Per: time.Minute, MaxKeys: 10})
	r.Refund(v6a, t0)
	if s := r.Stats(); s != (sourcelimit.RateStats{}) {
		t.Fatalf("退回沒有紀錄的來源就建了紀錄或計數：%+v", s)
	}
	run(t, r, try{v6a, 0, true}, try{v6aSame, 0, true}, try{v6a, 0, false}) // 同一個 /64 用完
	r.Refund(v6aSame, t0)
	run(t, r, try{v6a, 0, true}, try{v6a, 0, false}) // 退回一個就只多一個
	r.Refund(v6a, t0)
	r.Refund(v6a, t0)
	r.Refund(v6a, t0)
	run(t, r, try{v6a, 0, true}, try{v6a, 0, true}, try{v6a, 0, false}) // 退再多次也不超過 Burst
	run(t, r, try{v6b, 0, true})                                        // 別的 /64 不受影響
	if s := r.Stats(); s.Keys != 2 || s.Limited != 3 {
		t.Fatalf("Stats() = %+v，應為 2 個來源、擋下 3 次（Refund 不改計數）", s)
	}
}

// 驗收 S14（L-104、L-504、L-809、L-908）：先 Allow 再比對、成功才 Refund，同時送來的請求也不會讓比對次數超過 Burst；
// 比對成功的都退回時，連續成功多少次都放行。比對時停 1 毫秒（synctest 的假時鐘），讓並行的請求都有機會走到比對。
func TestRateConsumeFirstHoldsUnderConcurrency(t *testing.T) {
	const burst = 10
	attempt := func(r *sourcelimit.Rate, ok bool, tried *atomic.Int32) bool {
		if !r.Allow(v4a, t0) {
			return false
		}
		tried.Add(1)
		time.Sleep(time.Millisecond) // 比對
		if ok {
			r.Refund(v4a, t0)
		}
		return ok
	}
	synctest.Test(t, func(t *testing.T) {
		r := newRate(t, sourcelimit.RateConfig{Burst: burst, Per: time.Minute, MaxKeys: 10})
		var tried atomic.Int32
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { attempt(r, false, &tried) })
		}
		wg.Wait()
		if n := tried.Load(); n != burst {
			t.Errorf("同時送 50 個會失敗的請求：拿去比對 %d 次，應為 %d 次", n, burst)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		r := newRate(t, sourcelimit.RateConfig{Burst: burst, Per: time.Minute, MaxKeys: 10})
		var tried atomic.Int32
		for k := range 3 * burst {
			if !attempt(r, true, &tried) {
				t.Fatalf("第 %d 次成功的請求被擋：成功的要退回", k+1)
			}
		}
	})
}

// Rate 刻意只有會扣的 Allow、退回的 Refund 與 Stats（L-104）：只看不扣的查詢讓「先看、失敗才扣」寫得出來，
// 兩次取鎖之間的空檔讓同時送來的請求都在扣之前通過（L-504、L-809、L-908，三款各修過一次）。要加方法先讀 L-104。
func TestRateOffersNoPeek(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[*sourcelimit.Rate]()
	got := make([]string, 0, typ.NumMethod())
	for i := range typ.NumMethod() {
		got = append(got, typ.Method(i).Name)
	}
	if want := []string{"Allow", "Refund", "Stats"}; !slices.Equal(got, want) {
		t.Errorf("Rate 的方法是 %v，應為 %v：不提供只看不扣的查詢（L-104）", got, want)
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
			// 偶爾退回一個隨機的來源（含沒有紀錄的）：和參考實作同樣補、同樣不超過 Burst、不建紀錄（之後的 Allow 與 Stats 照舊比對）
			if rnd.IntN(4) == 0 {
				q := pool[rnd.IntN(len(pool))]
				r.Refund(q, now)
				ref.refund(q, now)
				if s := r.Stats(); s.Keys != len(ref.b) {
					t.Fatalf("種子 %d 第 %d 步：退回 %s 之後表有 %d 筆，應為 %d 筆", seed, step, q, s.Keys, len(ref.b))
				}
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
