package api

import (
	"io/fs"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// limiter 是每個 key 一個權杖桶（容量 n，每 per 補滿）；表太大時清掉已補滿的項目。
type limiter struct {
	mu      sync.Mutex
	n       float64
	per     time.Duration
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newLimiter(n int, per time.Duration) *limiter {
	return &limiter{n: float64(n), per: per, buckets: map[string]*bucket{}}
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= 10_000 {
			l.prune(now)
		}
		b = &bucket{tokens: l.n, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.n, b.tokens+l.n*now.Sub(b.last).Seconds()/l.per.Seconds())
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// exhausted 回報 key 現在是不是沒有額度了；不消耗（失敗才用 allow 扣）。
func (l *limiter) exhausted(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	return ok && min(l.n, b.tokens+l.n*now.Sub(b.last).Seconds()/l.per.Seconds()) < 1
}

func (l *limiter) prune(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.last) >= l.per {
			delete(l.buckets, k)
		}
	}
}

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up）。
const realIPHeader = "X-Real-IP"

// clientIP 是限流用的來源位址：TCP 對端；對端是受信任的代理時，改用它覆寫的 X-Real-IP（驗收 E4）。
// 標頭缺少、重複或不是位址時退回對端：寧可把代理後面的人算成同一個來源，也不讓人自報位址。
// X-Forwarded-For 一律不看（用戶端自己就能填；經 Cloudflare 時最右邊是 Cloudflare 的位址）。
func (s *Server) clientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peer := ap.Addr().Unmap().WithZone("")
	if !slices.Contains(s.cfg.Proxies, peer) {
		return peer.String()
	}
	vals := r.Header.Values(realIPHeader)
	if len(vals) == 1 {
		if fwd, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return fwd.Unmap().WithZone("").String()
		}
	}
	// 多半是站台設定漏了 header_up：全站訪客會被算成同一個來源而互相擋掉，只看得到一堆 429，所以留警告。
	// 只有受信任的代理走得到這裡，外部灌不了日誌。
	s.cfg.Logger.WarnContext(r.Context(), "受信任的代理沒帶有效的 X-Real-IP，改用對端位址限流", "peer", peer.String(), "values", len(vals))
	return peer.String()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// noFallbackSegments 是公開埠上不退回首頁的路段：路段本身與底下任何路徑一律 404，不管什麼方法（L-906）。
// 比對整理過的整個路段：path.Clean 會拿掉尾端斜線，「/debug」「/debug/」「/debug/x」必須一視同仁，
// 開頭剛好相同的前端路由（「/debugger」）不受影響。/arcadeops 是統計端點與用戶端回報（platform/opsmetrics/SPEC.md §2）：
// 統計端點只在統計監聽，用戶端回報在 platform/opsmetrics 就緒前不收。新增保留路段是加一筆。
var noFallbackSegments = []string{"/debug", "/metrics", "/arcadeops"}

func isNoFallback(p string) bool {
	for _, seg := range noFallbackSegments {
		if p == seg || strings.HasPrefix(p, seg+"/") {
			return true
		}
	}
	return false
}

// staticHandler 提供 games/slots/web/dist：檔案存在就送檔；沒有副檔名的路徑回 index.html（前端路由）；其餘 404。
// /v1/ 回 API 的 404 本文、noFallbackSegments 回 404，都不會退回首頁。
// root 由呼叫端以 os.OpenRoot 開好（Config.Web）：「..」與指到目錄外的符號連結都打不開，
// 讀不到 dist 以外是 root 的性質，不靠這裡檢查路徑。root 為 nil 時不提供靜態檔。
// apiNotFound 是 /v1/ 底下未知路徑的回應（ApiError 本文）。
func staticHandler(root fs.FS, apiNotFound http.Handler) http.Handler {
	var files http.Handler
	if root != nil {
		files = http.FileServerFS(root)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ServeMux 依原始路徑比對，「/v1%2fx」不會進 /v1/ 的路由；這裡用解碼後的路徑再分一次。
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, "/v1/") {
			apiNotFound.ServeHTTP(w, r)
			return
		}
		if root == nil || isNoFallback(p) {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if st, err := fs.Stat(root, strings.TrimPrefix(p, "/")); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, root, "index.html")
	})
}
