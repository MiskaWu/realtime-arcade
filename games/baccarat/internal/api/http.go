package api

import (
	"io/fs"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strings"
)

// realIPHeader 由 edge-caddy 一律覆寫成它算出的來源位址（部署包站台設定的 header_up）。
const realIPHeader = "X-Real-IP"

// clientIP 是限流與連線上限用的來源位址：TCP 對端；對端是受信任的代理時，改用它覆寫的 X-Real-IP。
// 位址怎麼歸成來源（IPv6 取 /64）由 platform/sourcelimit 決定；對端位址解不開時回零值，模組把它們歸成同一個來源。
// 標頭缺少、重複或不是位址時退回對端：寧可把代理後面的人算成同一個來源，也不讓人自報位址。
// X-Forwarded-For 一律不看（用戶端自己就能填；經 Cloudflare 時最右邊是 Cloudflare 的位址）。
func (s *Server) clientIP(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	peer := ap.Addr().Unmap().WithZone("")
	if !slices.Contains(s.cfg.Proxies, peer) {
		return peer
	}
	vals := r.Header.Values(realIPHeader)
	if len(vals) == 1 {
		if fwd, err := netip.ParseAddr(strings.TrimSpace(vals[0])); err == nil {
			return fwd.Unmap().WithZone("")
		}
	}
	// 多半是站台設定漏了 header_up：全站訪客會被算成同一個來源而互相擋掉，只看得到一堆 429，所以留警告。
	// 只有受信任的代理走得到這裡，外部灌不了日誌。
	s.cfg.Logger.WarnContext(r.Context(), "受信任的代理沒帶有效的 X-Real-IP，改用對端位址限流", "peer", peer.String(), "values", len(vals))
	return peer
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

// otherListeners 是別的監聽的路徑第一段：管理埠的 /debug/、/metrics，GM 監聽的 /gm/（protocol §8）。誤打到公開埠時回 404，不回首頁。
// 比清理過的路徑的第一段，不比字串開頭：清理會去掉結尾斜線，「/gm」「/gm/」「/metrics/x」都算，「/gmail」不算。
var otherListeners = map[string]bool{"debug": true, "metrics": true, "gm": true}

// firstSegment 是清理過的路徑（以「/」開頭）的第一段。
func firstSegment(p string) string {
	seg, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	return seg
}

// staticHandler 提供 games/baccarat/web/dist：檔案存在就送檔；沒有副檔名的路徑回 index.html（前端路由）；其餘 404。
// 第一段是 v1（API）或 otherListeners 的路徑不會退回首頁，避免公開埠誤回首頁。
// root 由呼叫端以 os.OpenRoot 開好（Config.Web）：「..」與指到目錄外的符號連結都打不開，
// 讀不到 dist 以外是 root 的性質，不靠這裡檢查路徑。root 為 nil 時不提供靜態檔。
// apiNotFound 是 /v1/ 底下未知路徑的回應。
func staticHandler(root fs.FS, apiNotFound http.Handler) http.Handler {
	var files http.Handler
	if root != nil {
		files = http.FileServerFS(root)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ServeMux 依原始路徑比對，「/v1%2fx」不會進 /v1/ 的路由；這裡用解碼後的路徑再分一次。
		p := path.Clean("/" + r.URL.Path)
		seg := firstSegment(p)
		if seg == "v1" {
			apiNotFound.ServeHTTP(w, r)
			return
		}
		if root == nil || otherListeners[seg] {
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
