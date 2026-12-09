package sourcelimit

import (
	"errors"
	"net/http"
	"net/netip"
)

// Middleware 在升級成 WebSocket 之前就擋：同一個來源超量回 429，未完成握手或來源數滿了回 503，都不呼叫 next。
// 放行時把票放進請求的 context（FromContext 取得），next 回來時（含 panic）釋放。
// source 決定請求的來源位址，用遊戲自己的 clientIP（只在對端是受信任的代理時讀 X-Real-IP）。
// next 必須等連線結束才回來（三款的 WebSocket 處理者都是在同一個 goroutine 讀到連線結束）。
func (c *Conns) Middleware(source func(*http.Request) netip.Addr, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t, err := c.Acquire(source(r))
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrPerSource) {
				status = http.StatusTooManyRequests
			}
			http.Error(w, http.StatusText(status), status)
			return
		}
		defer t.Release()
		next.ServeHTTP(w, r.WithContext(WithTicket(r.Context(), t)))
	})
}
