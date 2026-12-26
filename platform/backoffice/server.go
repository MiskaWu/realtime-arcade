package backoffice

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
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
	base     string
	now      func() time.Time
	view     atomic.Pointer[View]
	notAfter atomic.Pointer[string] // 內部連線憑據的到期日（UTC 的日期）；沒載入憑據時是 nil
	tmpl     *template.Template
	static   map[string]staticFile // 鍵是相對 base 的路徑，例如 static/style.css
	rate     *sourcelimit.Rate
	retry    string // 被擋時的 Retry-After（秒）：補回一個權杖最多要等的時間
	trusted  []netip.Addr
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
	static, err := loadStatic()
	if err != nil {
		return nil, err
	}
	// 限流的鍵和 platform/sourcelimit 同一套：IPv4 一個位址、IPv6 一段 /64 算一個來源；表有筆數上限。
	// 每分鐘 PerMinute 個 = 每 Burst×60/PerMinute 秒補滿 Burst 個。
	rl, err := sourcelimit.NewRate(sourcelimit.RateConfig{
		Burst: rate.Burst, Per: time.Minute * time.Duration(rate.Burst) / time.Duration(rate.PerMinute), MaxKeys: maxRateKeys,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: 限流: %w", ErrConfig, err)
	}
	return &Server{
		base: basePath, now: now, tmpl: tmpl, static: static, trusted: trusted,
		rate: rl, retry: strconv.Itoa(int(math.Ceil(60 / float64(rate.PerMinute)))), Logger: slog.New(slog.DiscardHandler),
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

// HeaderLinkNotAfter 是健康回應裡內部連線憑據的到期日（UTC 的日期，2006-01-02）。排程 scripts/svc-cert-expiry.sh
// 從公開網址讀它，剩 14 天以內就開 issue 提醒換發（驗收 d-cert-expiry CE2、CE4）。只給日期，不給憑證的其他內容。
const HeaderLinkNotAfter = "Svclink-Not-After"

// SetLinkNotAfter 記下營運後台自己的內部連線憑據的到期時刻（svclink.Bundle.Expiry：葉憑證與 CA 較早的那個），
// 健康回應帶它的 UTC 日期。零值是沒載入憑據（示範模式、一款都沒打開），健康回應不帶這個標頭。
func (s *Server) SetLinkNotAfter(t time.Time) {
	if t.IsZero() {
		s.notAfter.Store(nil)
		return
	}
	d := t.UTC().Format(time.DateOnly)
	s.notAfter.Store(&d)
}

// health 是健康回應（根路徑的 /readyz、/healthz 與 <base>healthz 共用）：200、內文 ok，載入了憑據時多帶到期日。
// 不受限流；安全標頭由呼叫端設。
func (s *Server) health(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if d := s.notAfter.Load(); d != nil {
		w.Header().Set(HeaderLinkNotAfter, *d)
	}
	_, _ = w.Write([]byte("ok\n"))
}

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
		s.health(w)
		return
	}
	if !s.rate.Allow(s.clientAddr(r), s.now()) {
		w.Header().Set("Retry-After", s.retry)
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

// maxRateKeys 是限流表的筆數上限（同時在用的來源數）；滿了由 sourcelimit 擠掉已經補滿或最久沒動的。
const maxRateKeys = 10_000

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up X-Real-IP {client_ip}，check.sh 擋其他寫法）。
const realIPHeader = "X-Real-IP"

// clientAddr 是限流用的來源位址：連線位址；連線來自受信任的代理時，改用它覆寫的 X-Real-IP。
// 標頭缺少、重複或不是單一位址時退回連線位址：寧可把代理後面的人算成同一個來源，也不讓人自報位址。
// X-Forwarded-For 一律不看（訪客自己就能填；經 Cloudflare 時最右邊是 Cloudflare 的位址）。
// 連線位址解不開時回零值，sourcelimit 把它們歸成同一個來源。位址怎麼歸成來源（IPv6 的 /64）由 sourcelimit.Key 決定。
// 和搶記憶體 internal/api 的 clientIP 同一套規則（部署約定見 deploy/README.md）。
func (s *Server) clientAddr(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	peer := ap.Addr().Unmap().WithZone("")
	if !slices.Contains(s.trusted, peer) {
		return peer
	}
	if vals := r.Header.Values(realIPHeader); len(vals) == 1 {
		if a, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return a
		}
	}
	// 多半是站台設定漏了 header_up：全站訪客會被算成同一個來源而互相擋掉，所以留警告。只有受信任的代理走得到這裡，外部灌不了日誌。
	s.Logger.WarnContext(r.Context(), "受信任的代理沒帶有效的 X-Real-IP，改用連線位址限流", "peer", peer.String())
	return peer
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

// headWriter 照常送標頭與狀態碼，丟掉本文（HEAD）。
type headWriter struct{ http.ResponseWriter }

func (h headWriter) Write(p []byte) (int, error) { return len(p), nil }
