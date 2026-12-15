package main

import (
	"net/http"
	"strings"
)

// base 是 GM 後台的網址前綴；edge 把 /gm 剝掉再轉進來。
const base = "/gm/"

// csp 只准同源的腳本檔（主控台腳本）、同源的連線（GM 的 API）、同源的樣式表與圖（頁首插圖）；
// 不准內嵌腳本與樣式、eval、表單送出（登入由腳本送，表單本身送不出去）、外部資源與被嵌進別的頁面。
const csp = "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// newHandler 回頁面與靜態檔的處理者（API 以外的路徑）：只收 GET、HEAD。
//   - 帶前綴的 /gm/readyz、/gm/healthz 給直接連服務的健康檢查；根路徑的歸 GM 服務。draining 是服務的排空狀態：
//     收到停止訊號後 /gm/readyz 回 503，/gm/healthz 與頁面照常，和遊戲伺服器的約定相同（docs/backend.md §8 第 1 步）。
//   - edge 剝掉 /gm 前綴轉進來的請求，這裡補回去；直接連服務、帶著前綴的請求照原樣。
//   - /gm/ 是頁面、/gm/static/style.css 是樣式表、/gm/static/office-header.webp 是頁首插圖、/gm/static/console.js 是主控台腳本、
//     /gm 轉到 /gm/，其他一律 404。所有回應帶 csp。
func newHandler(p *page, draining func() bool) http.Handler {
	prefix := strings.TrimSuffix(base, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "只能讀取", http.StatusMethodNotAllowed)
			return
		}
		path := r.URL.Path
		if path != prefix && !strings.HasPrefix(path, base) {
			path = prefix + path
		}
		switch path {
		case base + "readyz":
			h.Set("Content-Type", "text/plain; charset=utf-8")
			if draining() {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("draining\n"))
				return
			}
			_, _ = w.Write([]byte("ok\n"))
		case base + "healthz":
			h.Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("ok\n"))
		case prefix:
			http.Redirect(w, r, base, http.StatusPermanentRedirect)
		case base:
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			_, _ = w.Write(p.html)
		case base + "static/style.css":
			h.Set("Content-Type", "text/css; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			_, _ = w.Write(styleCSS)
		case base + "static/office-header.webp":
			h.Set("Content-Type", "image/webp")
			h.Set("Cache-Control", "public, max-age=300")
			_, _ = w.Write(headerWebp)
		case base + "static/console.js":
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			_, _ = w.Write(consoleJS)
		default:
			http.NotFound(w, r)
		}
	})
}
