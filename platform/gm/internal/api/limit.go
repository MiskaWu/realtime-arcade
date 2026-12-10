package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// 限流（每分鐘）。示範登入不用密碼，任何人都能拿到權杖，所以寫入另有全體的上限，擋住大量灌資料。
const (
	SessionsPerMinute     = 10  // 同一個來源登入
	ReadsPerMinute        = 300 // 同一個來源讀取（含權杖錯誤的請求）
	WritesPerMinute       = 30  // 同一個來源寫入
	WritesGlobalPerMinute = 600 // 所有來源合計的寫入
)

// maxBuckets 是限流表的上限：滿了先清掉已補滿的桶。
const maxBuckets = 10_000

// limiter 是每個 key 一個權杖桶：容量 n，每分鐘補滿。
type limiter struct {
	mu      sync.Mutex
	n       float64
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(n int) *limiter { return &limiter{n: float64(n), buckets: map[string]*bucket{}} }

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= maxBuckets {
			for k, v := range l.buckets {
				if now.Sub(v.last) >= time.Minute {
					delete(l.buckets, k)
				}
			}
		}
		b = &bucket{tokens: l.n, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.n, b.tokens+l.n*now.Sub(b.last).Minutes())
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up）。
const realIPHeader = "X-Real-IP"

// clientIP 是請求的來源：對端是受信任的代理時讀 X-Real-IP（只收剛好一個、解析得了的值），否則就是對端位址。
// X-Forwarded-For 一律不看：它由用戶端自己填，換標頭就能繞過限流。
func clientIP(ctx context.Context, log *slog.Logger, r *http.Request, proxies []netip.Addr) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := peer.Addr().Unmap()
	if !slices.Contains(proxies, ip) {
		return ip.String()
	}
	if vals := r.Header.Values(realIPHeader); len(vals) == 1 {
		if addr, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return addr.Unmap().String()
		}
	}
	log.WarnContext(ctx, "受信任的代理沒有帶有效的來源位址", "proxy", ip.String())
	return ip.String()
}
