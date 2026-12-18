package backoffice

import (
	"net/http"
	"strings"
)

// EdgeHandler 是部署在 edge 後面的接法：edge 把網址前綴（base 去掉結尾斜線，例如 /backoffice）剝掉再轉進來，
// 這裡補回去再交給公開頁，頁面裡的連結才會帶著前綴。直接連服務、沒剝前綴的請求照原樣交給公開頁。
// 根路徑的 /readyz、/healthz 給部署單元的健康檢查，回 200、不受限流（部署包的健康檢查寫死打這兩個）；
// edge 轉進來的 /backoffice/healthz 剝掉前綴後也是根路徑的 /healthz。回應和公開頁的健康回應同一個（帶憑據的到期日）。
func EdgeHandler(base string, srv *Server) http.Handler {
	prefix := strings.TrimSuffix(base, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/readyz" || p == "/healthz" {
			setSecurityHeaders(w.Header())
			if r.Method == http.MethodHead {
				w = headWriter{w}
			}
			srv.health(w)
			return
		}
		if p != prefix && !strings.HasPrefix(p, base) {
			r2 := new(http.Request)
			*r2 = *r
			u := *r.URL
			u.Path, u.RawPath = prefix+p, ""
			r2.URL = &u
			r = r2
		}
		srv.ServeHTTP(w, r)
	})
}
