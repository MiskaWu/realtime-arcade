package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 限流（每分鐘）。示範登入不用密碼，任何人都能拿到權杖，所以寫入另有全體的上限，擋住大量灌資料。
// 查局紀錄另有每個帳號每小時的上限（LookupsPerHour）。
const (
	SessionsPerMinute     = 10  // 同一個來源登入
	ReadsPerMinute        = 300 // 同一個來源讀取（含權杖錯誤的請求）
	WritesPerMinute       = 30  // 同一個來源寫入
	WritesGlobalPerMinute = 600 // 所有來源合計的寫入
)

// LookupsPerHour 是每個帳號每小時查局紀錄的次數（ADR-0005 決策 11）：清單的每一頁、每一局的明細各算一次。
// 超過回 429，不進服務，所以不寫稽核紀錄、不問遊戲。遊戲那邊另有自己的上限（ADR-0006 決策 6）。
const LookupsPerHour = 60

// maxSourceKeys 是每個來源的限流表的筆數上限（同時在用的來源數）；滿了由 sourcelimit 擠掉已經補滿或最久沒動的。
const maxSourceKeys = 10_000

// sourceRate 是以來源為鍵的限流，用 platform/sourcelimit（和三款遊戲、營運後台同一套）：
// IPv4 一個位址、IPv6 一段 /64 算一個來源，表有筆數上限。以來源為鍵的限流一律走這裡。
type sourceRate struct {
	rate   *sourcelimit.Rate
	refill time.Duration // 補回一個權杖要多久（429 的 Retry-After）
}

func newSourceRate(n int, per time.Duration) (sourceRate, error) {
	r, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: n, Per: per, MaxKeys: maxSourceKeys})
	if err != nil {
		return sourceRate{}, fmt.Errorf("每個來源的限流: %w", err)
	}
	return sourceRate{rate: r, refill: per / time.Duration(n)}, nil
}

// limiter 是鍵為帳號或固定值（全體）的權杖桶：容量 n，每 per 補滿（平均每 per/n 補一個）。
// 鍵只來自部署注入的帳號、四位示範身分與固定的全體鍵，筆數有限，所以不設上限；來源位址不能當它的鍵（用 sourceRate）。
type limiter struct {
	mu      sync.Mutex
	n       float64
	per     time.Duration
	buckets map[string]*bucket
	limited uint64 // 擋下的次數
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(n int, per time.Duration) *limiter {
	return &limiter{n: float64(n), per: per, buckets: map[string]*bucket{}}
}

// refill 是補回一個權杖要多久（429 的 Retry-After）。
func (l *limiter) refill() time.Duration { return l.per / time.Duration(l.n) }

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.n, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.n, b.tokens+l.n*float64(now.Sub(b.last))/float64(l.per))
	b.last = now
	if b.tokens < 1 {
		l.limited++
		return false
	}
	b.tokens--
	return true
}

func (l *limiter) limitedCount() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limited
}

// LimitStats 是五種限流目前的統計，管理埠的 /metrics 照它輸出（驗收 g-gm-limit-metrics）。
// 以來源為鍵的三種帶表的筆數、擋下次數與表滿擠掉的次數（sourcelimit.RateStats）；以全體、帳號為鍵的兩種只有擋下次數。
type LimitStats struct {
	Reads, Logins, Writes sourcelimit.RateStats
	WritesGlobal, Lookups uint64
}

// LimitStats 回五種限流目前的統計。
func (a *API) LimitStats() LimitStats {
	return LimitStats{
		Reads: a.reads.rate.Stats(), Logins: a.logins.rate.Stats(), Writes: a.writes.rate.Stats(),
		WritesGlobal: a.global.limitedCount(), Lookups: a.lookups.limitedCount(),
	}
}

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up）。
const realIPHeader = "X-Real-IP"

// clientIP 是請求的來源：對端是受信任的代理時讀 X-Real-IP（只收剛好一個、解析得了的值），否則就是對端位址。
// X-Forwarded-For 一律不看：它由用戶端自己填，換標頭就能繞過限流。
// 對端位址解不開時回零值，sourcelimit 把它們歸成同一個來源；位址怎麼歸成來源（IPv6 的 /64）由 sourcelimit.Key 決定。
func clientIP(ctx context.Context, log *slog.Logger, r *http.Request, proxies []netip.Addr) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := peer.Addr().Unmap().WithZone("")
	if !slices.Contains(proxies, ip) {
		return ip
	}
	if vals := r.Header.Values(realIPHeader); len(vals) == 1 {
		if addr, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return addr.Unmap().WithZone("")
		}
	}
	log.WarnContext(ctx, "受信任的代理沒有帶有效的來源位址", "proxy", ip.String())
	return ip
}
