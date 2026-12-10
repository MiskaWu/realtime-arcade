package backoffice

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed static/style.css templates/page.html
var assets embed.FS

// Server 是公開頁：只收 GET、HEAD，回應一律從快取（最近一次的 View）給，限流（驗收 F4）。
// 訪客的輸入只有白名單裡的時間範圍，不會轉給遊戲（SPEC §11「查詢形狀用白名單」）。
type Server struct {
	base    string
	now     func() time.Time
	view    atomic.Pointer[View]
	tmpl    *template.Template
	css     []byte
	limiter *limiter
	trusted []netip.Addr
	// Logger 預設丟掉所有紀錄；進入點換成真正的 logger。
	Logger *slog.Logger
}

// NewServer 建立公開頁。trusted 是受信任的反向代理（部署時是 edge-caddy 的固定位址）；空的表示不在代理後面，一律用連線位址限流。
func NewServer(basePath string, rate RateConfig, trusted []netip.Addr, now func() time.Time) (*Server, error) {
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
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		return nil, fmt.Errorf("讀取樣式表: %w", err)
	}
	return &Server{
		base: basePath, now: now, tmpl: tmpl, css: css, trusted: trusted,
		limiter: newLimiter(rate, now), Logger: slog.New(slog.DiscardHandler),
	}, nil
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
	switch rel {
	case "":
		s.page(w, r)
	case "static/style.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(s.css)
	default:
		http.NotFound(w, r)
	}
}

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up X-Real-IP {client_ip}，check.sh 擋其他寫法）。
const realIPHeader = "X-Real-IP"

// clientKey 是限流用的來源：連線位址；連線來自受信任的代理時，改用它覆寫的 X-Real-IP。
// 標頭缺少、重複或不是單一位址時退回連線位址：寧可把代理後面的人算成同一個來源，也不讓人自報位址。
// X-Forwarded-For 一律不看（訪客自己就能填；經 Cloudflare 時最右邊是 Cloudflare 的位址）。
// 和搶記憶體 internal/api 的 clientIP 同一套規則（部署約定見 deploy/README.md）。
func (s *Server) clientKey(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peer := ap.Addr().Unmap().WithZone("")
	if !slices.Contains(s.trusted, peer) {
		return peer.String()
	}
	if vals := r.Header.Values(realIPHeader); len(vals) == 1 {
		if a, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return a.Unmap().WithZone("").String()
		}
	}
	// 多半是站台設定漏了 header_up：全站訪客會被算成同一個來源而互相擋掉，所以留警告。只有受信任的代理走得到這裡，外部灌不了日誌。
	s.Logger.WarnContext(r.Context(), "受信任的代理沒帶有效的 X-Real-IP，改用連線位址限流", "peer", peer.String())
	return peer.String()
}

// ParseTrustedProxies 解析逗號分隔的受信任代理（MR_TRUSTED_PROXIES 與設定檔的 trusted_proxies 共用）。
// 每一項都要是單一的本機或私有位址：寫成名稱、網段、公網位址或帶 zone 都拒收（和部署包 check.sh 的約定一致）。空字串是不在代理後面。
func ParseTrustedProxies(s string) ([]netip.Addr, error) {
	var out []netip.Addr
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("%w: 受信任的代理 %q 不是單一位址", ErrConfig, item)
		}
		if a = a.Unmap(); !a.IsLoopback() && !a.IsPrivate() {
			return nil, fmt.Errorf("%w: 受信任的代理 %q 不是本機或私有網段的位址", ErrConfig, item)
		}
		out = append(out, a)
	}
	return out, nil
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
