package main

import (
	"net/http"
	"strings"
)

// base 是 GM 後台的網址前綴；edge 把 /gm 剝掉再轉進來。
const base = "/gm/"

// csp 不准任何腳本、表單與外部資源，只准同源的樣式表與圖（頁首插圖）；頁面沒有內嵌樣式。
const csp = "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// consoleCSP 是有登入區塊的頁面（本機與預備環境）：多准同源的腳本檔（主控台腳本）與同源的連線（GM 的 API），
// 仍不准內嵌腳本、eval 與表單送出（登入由腳本送，表單本身送不出去）。
const consoleCSP = "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// newHandler 回唯讀的處理者：只收 GET、HEAD。
//   - 根路徑（與帶前綴）的 /readyz、/healthz 回 200，給部署單元的健康檢查。draining 回真（收到停止訊號、正在排空）時
//     /readyz 回 503，/healthz 與頁面照常，和遊戲伺服器的約定相同（docs/backend.md §8 第 1 步）。正式環境接示範頁自己的
//     排空旗標；本機與預備環境根路徑的健康檢查歸 GM 服務，這裡接服務的排空狀態，帶前綴直連的 /gm/readyz 才回一樣的答案。
//   - edge 剝掉 /gm 前綴轉進來的請求，這裡補回去；直接連服務、帶著前綴的請求照原樣。
//   - /gm/ 是頁面、/gm/static/style.css 是樣式表、/gm/static/office-header.webp 是頁首插圖、/gm 轉到 /gm/，其他一律 404。
//   - 有登入區塊的頁面另有 /gm/static/console.js（主控台腳本），所有回應帶 consoleCSP；正式環境的頁面沒有這條路徑。
func newHandler(p *page, draining func() bool) http.Handler {
	prefix := strings.TrimSuffix(base, "/")
	policy := csp
	if p.console {
		policy = consoleCSP
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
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
			if !p.console {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			_, _ = w.Write(consoleJS)
		default:
			http.NotFound(w, r)
		}
	})
}
