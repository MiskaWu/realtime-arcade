package backoffice

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed static/*.css static/*.webp templates/page.html
var assets embed.FS

// staticTypes 是公開頁送得出去的靜態檔種類：static/ 底下的檔照副檔名決定型別，都可以快取 5 分鐘。
// 新增一種要在這裡加一列，CSP 也要放行（目前 style-src 'self'、img-src 'self'）。
var staticTypes = map[string]string{".css": "text/css; charset=utf-8", ".webp": "image/webp"}

type staticFile struct {
	body  []byte
	ctype string
}

// Server 是公開頁：只收 GET、HEAD，回應一律從快取（最近一次的 View）給，限流（驗收 F4）。
// 訪客的輸入只有白名單裡的時間範圍，不會轉給遊戲（SPEC §11「查詢形狀用白名單」）。
type Server struct {
	base    string
	now     func() time.Time
	view    atomic.Pointer[View]
	tmpl    *template.Template
	static  map[string]staticFile // 鍵是相對 base 的路徑，例如 static/style.css
	limiter *limiter
	hops    int
	// Logger 預設丟掉所有紀錄；進入點換成真正的 logger。
	Logger *slog.Logger
}

// NewServer 建立公開頁。trustedHops 是前面有幾層會附加 X-Forwarded-For 的反向代理（0 表示直接用連線位址）。
func NewServer(basePath string, rate RateConfig, trustedHops int, now func() time.Time) (*Server, error) {
	if !strings.HasPrefix(basePath, "/") || !strings.HasSuffix(basePath, "/") {
		return nil, fmt.Errorf("%w: base_path %q 要以斜線開頭與結尾", ErrConfig, basePath)
	}
	if rate.PerMinute <= 0 || rate.Burst <= 0 {
		return nil, fmt.Errorf("%w: 限流的 per_minute、burst 要大於 0", ErrConfig)
	}
	tmpl, err := template.New("page.html").Funcs(template.FuncMap{}).ParseFS(assets, "templates/page.html")
	if err != nil {
		return nil, fmt.Errorf("解析樣板: %w", err)
	}
	static, err := loadStatic()
	if err != nil {
		return nil, err
	}
	return &Server{
		base: basePath, now: now, tmpl: tmpl, static: static, hops: trustedHops,
		limiter: newLimiter(rate, now), Logger: slog.New(slog.DiscardHandler),
	}, nil
}

// loadStatic 讀出嵌入的 static/ 底下每個檔；副檔名不在 staticTypes 的檔視為設定錯誤，啟動就失敗。
func loadStatic() (map[string]staticFile, error) {
	entries, err := fs.ReadDir(assets, "static")
	if err != nil {
		return nil, fmt.Errorf("列出靜態檔: %w", err)
	}
	out := make(map[string]staticFile, len(entries))
	for _, e := range entries {
		name := "static/" + e.Name()
		ctype, ok := staticTypes[path.Ext(name)]
		if !ok {
			return nil, fmt.Errorf("%w: 靜態檔 %s 的種類沒有登記", ErrConfig, name)
		}
		body, err := assets.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("讀取靜態檔 %s: %w", name, err)
		}
		out[name] = staticFile{body: body, ctype: ctype}
	}
	return out, nil
}

// SetView 換上新的刷新結果。
func (s *Server) SetView(v *View) { s.view.Store(v) }

const csp = "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w.Header())
	if r.URL.Path == strings.TrimSuffix(s.base, "/") {
		http.Redirect(w, r, s.base, http.StatusPermanentRedirect)
		return
	}
	rel, ok := strings.CutPrefix(r.URL.Path, s.base)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "只能讀取", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodHead {
		w = headWriter{w}
	}
	if rel == "healthz" { // 健康檢查不受限流
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
		return
	}
	if wait, ok := s.limiter.allow(s.clientKey(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		http.Error(w, "請求太頻繁，請稍後再試", http.StatusTooManyRequests)
		return
	}
	switch f, ok := s.static[rel]; {
	case rel == "":
		s.page(w, r)
	case ok:
		w.Header().Set("Content-Type", f.ctype)
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(f.body)
	default:
		http.NotFound(w, r)
	}
}

// clientKey 是限流用的來源：有反向代理時取代理附加的那一個值（最左邊的由訪客自己填，不能信）。
func (s *Server) clientKey(r *http.Request) string {
	if s.hops > 0 {
		var parts []string
		for _, h := range r.Header.Values("X-Forwarded-For") {
			for p := range strings.SplitSeq(h, ",") {
				parts = append(parts, strings.TrimSpace(p))
			}
		}
		if i := len(parts) - s.hops; i >= 0 && i < len(parts) && parts[i] != "" {
			return parts[i]
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rk := Range24h
	for k, vs := range q {
		if k != "range" || len(vs) != 1 || !slices.Contains(Ranges, RangeKey(vs[0])) {
			http.Error(w, "不支援的參數；時間範圍只能是 24h、7d、all", http.StatusBadRequest)
			return
		}
		rk = RangeKey(vs[0])
	}
	v := s.view.Load()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if v == nil {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<!doctype html><meta charset=\"utf-8\"><title>營運後台</title><p>資料準備中，請幾秒後重新整理。</p>\n"))
		return
	}
	var buf bytes.Buffer
	if err := s.tmpl.Execute(&buf, buildPage(v, rk, s.base)); err != nil {
		s.Logger.ErrorContext(r.Context(), "產生頁面失敗", "err", err)
		http.Error(w, "產生頁面失敗", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	_, _ = w.Write(buf.Bytes())
}

// limiter 是每個來源一個權杖桶。
type limiter struct {
	mu      sync.Mutex
	perSec  float64
	burst   float64
	now     func() time.Time
	buckets map[string]*tokenBucket
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

const maxLimiterKeys = 10_000

func newLimiter(rate RateConfig, now func() time.Time) *limiter {
	return &limiter{perSec: float64(rate.PerMinute) / 60, burst: float64(rate.Burst), now: now, buckets: map[string]*tokenBucket{}}
}

func (l *limiter) allow(key string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= maxLimiterKeys {
			l.sweep(now)
		}
		b = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.perSec)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return 0, true
	}
	return time.Duration((1 - b.tokens) / l.perSec * float64(time.Second)), false
}

// sweep 丟掉已經回滿的桶；還是太多就全部清掉（寧可短暫放寬，也不讓記憶體無上限）。
func (l *limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) >= maxLimiterKeys {
		clear(l.buckets)
	}
}

// headWriter 照常送標頭與狀態碼，丟掉本文（HEAD）。
type headWriter struct{ http.ResponseWriter }

func (h headWriter) Write(p []byte) (int, error) { return len(p), nil }
