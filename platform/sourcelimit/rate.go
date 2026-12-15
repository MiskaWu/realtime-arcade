package sourcelimit

import (
	"fmt"
	"net/netip"
	"sync"
	"time"
)

// evictSample 是表滿時抽看幾筆來挑要擠掉的：固定的小數字，表再大每次也只看這麼多筆，灌不出 CPU 負擔。
const evictSample = 8

// RateConfig 是每個來源的速率上限（權杖桶）：一開始有 Burst 個，每 Per 連續地補滿 Burst 個。全部要是正數。
type RateConfig struct {
	Burst   int
	Per     time.Duration
	MaxKeys int // 表的筆數上限
}

// RateStats 是目前的筆數與累計次數，給指標用。
type RateStats struct {
	Keys    int    // 表裡的來源數
	Limited uint64 // 被擋下的次數
	Dropped uint64 // 表滿時擠掉「還沒補滿」的來源的次數：大於零代表同一段時間內有超過 MaxKeys 個來源在用，多半是有人在灌
}

// Rate 是每個來源一個權杖桶。可以同時從多個 goroutine 呼叫。
type Rate struct {
	burst   float64
	per     float64 // 秒
	maxKeys int
	mu      sync.Mutex
	buckets map[netip.Prefix]bucket
	st      RateStats
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewRate 建立空的速率表；有任何一個值不是正數回 ErrConfig。
func NewRate(cfg RateConfig) (*Rate, error) {
	if cfg.Burst < 1 || cfg.Per <= 0 || cfg.MaxKeys < 1 {
		return nil, fmt.Errorf("%w：%+v", ErrConfig, cfg)
	}
	return &Rate{
		burst: float64(cfg.Burst), per: cfg.Per.Seconds(), maxKeys: cfg.MaxKeys,
		buckets: make(map[netip.Prefix]bucket, min(cfg.MaxKeys, 1024)),
	}, nil
}

// Allow 回報來自 addr 的這一次是否放行；放行就用掉一個。now 由呼叫端給（遊戲的時鐘）。
// 時鐘倒退時不補也不扣，之後照最晚看過的時間繼續補。
func (r *Rate) Allow(addr netip.Addr, now time.Time) bool {
	key := Key(addr)
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.buckets[key]
	if ok {
		b = r.refill(b, now)
	} else {
		if len(r.buckets) >= r.maxKeys {
			r.evict(now)
		}
		b = bucket{tokens: r.burst, last: now}
	}
	allowed := b.tokens >= 1
	if allowed {
		b.tokens--
	} else {
		r.st.Limited++
	}
	r.buckets[key] = b
	return allowed
}

// Refund 退回 Allow 扣掉的一個：給「只計失敗、用完之後連成功的也擋」的用法（例如演練登入的失敗次數），
// 一律先 Allow（查和扣在同一次取鎖完成）、比對成功才 Refund。先照時間補，再加一個，不超過 Burst；
// 沒有紀錄的來源（被擠掉了）什麼都不做、不建紀錄；不改計數。
// 刻意不提供只看不扣的查詢：「先看、失敗才扣」在兩次取鎖之間有空檔，同時送來的請求都會在扣之前通過（L-104）。
func (r *Rate) Refund(addr netip.Addr, now time.Time) {
	key := Key(addr)
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.buckets[key]
	if !ok {
		return
	}
	b = r.refill(b, now)
	b.tokens = min(r.burst, b.tokens+1)
	r.buckets[key] = b
}

// Stats 回傳目前的筆數與累計次數。
func (r *Rate) Stats() RateStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.st
	s.Keys = len(r.buckets)
	return s
}

func (r *Rate) refill(b bucket, now time.Time) bucket {
	if el := now.Sub(b.last); el > 0 {
		b.tokens = min(r.burst, b.tokens+r.burst*el.Seconds()/r.per)
		b.last = now
	}
	return b
}

// evict 擠掉一筆騰出位置。抽看最多 evictSample 筆（map 每次走訪的起點是亂的）：
// 有已經補滿的就擠它，等於沒有紀錄、不改變任何結果；都沒有才擠抽樣裡最久沒動的一筆並計數。
func (r *Rate) evict(now time.Time) {
	var (
		victim netip.Prefix
		oldest time.Time
		seen   int
	)
	for k, b := range r.buckets {
		if r.refill(b, now).tokens >= r.burst {
			delete(r.buckets, k)
			return
		}
		if seen == 0 || b.last.Before(oldest) {
			victim, oldest = k, b.last
		}
		if seen++; seen == evictSample {
			break
		}
	}
	delete(r.buckets, victim)
	r.st.Dropped++
}
