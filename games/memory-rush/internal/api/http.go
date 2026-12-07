package api

import (
	"io/fs"
	"net"
	"net/http"
	"path"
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

func (l *limiter) prune(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.last) >= l.per {
			delete(l.buckets, k)
		}
	}
}

// clientIP 只用 TCP 對端位址；不信任 X-Forwarded-For（部署到反向代理後再依平台標頭調整，見 roadmap「之後」）。
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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

// staticHandler 提供 games/memory-rush/web/dist：檔案存在就送檔；沒有副檔名的路徑回 index.html（前端路由）；其餘 404。
// /v1/、/debug/、/metrics 不會退回首頁，避免公開埠誤回首頁（backend.md §7）。
// root 由呼叫端以 os.OpenRoot 開好（Config.Web）：「..」與指到目錄外的符號連結都打不開，
// 讀不到 dist 以外是 root 的性質，不靠這裡檢查路徑。root 為 nil 時不提供靜態檔。
// apiNotFound 是 /v1/ 底下未知路徑的回應（protocol §6 的 Error 本文）。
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
		if root == nil || strings.HasPrefix(p, "/debug/") || p == "/metrics" {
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
