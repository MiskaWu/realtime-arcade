package sourcelimit

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"
)

// errEvicted 是被擠掉之後才要接管連線時，Hijack 回的錯誤。
var errEvicted = errors.New("這條連線還沒完成握手就被擠掉了")

// Middleware 在升級成 WebSocket 之前就擋：同一個來源或同一個區塊超量回 429，全站的來源數滿了回 503，都不呼叫 next。
// 放行時把票放進請求的 context（FromContext 取得），next 回來時（含 panic）釋放。
// 這條連線還沒完成握手就被擠掉時，Middleware 把 WebSocket 函式庫接管走的連線關掉，處理者讀 Hello 會馬上失敗；
// 還沒接管的話，之後接管會失敗。
// source 決定請求的來源位址，用遊戲自己的 clientIP（只在對端是受信任的代理時讀 X-Real-IP）。
// next 必須等連線結束才回來（三款的 WebSocket 處理者都是在同一個 goroutine 讀到連線結束）。
func (c *Conns) Middleware(source func(*http.Request) netip.Addr, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ew := &evictable{ResponseWriter: w}
		t, err := c.acquire(source(r), ew.evict)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrPerSource) || errors.Is(err, ErrBlockSources) {
				status = http.StatusTooManyRequests
			}
			http.Error(w, http.StatusText(status), status)
			return
		}
		defer t.Release()
		next.ServeHTTP(ew, r.WithContext(WithTicket(r.Context(), t)))
	})
}

// evictable 包住 ResponseWriter，記下接管走的連線，被擠掉時關掉它。
// WebSocket 函式庫（coder/websocket）找 http.Hijacker 時會先問外層、再 Unwrap，所以一定經過這裡的 Hijack。
type evictable struct {
	http.ResponseWriter
	mu      sync.Mutex
	conn    net.Conn
	evicted bool
}

func (w *evictable) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *evictable) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // 原樣交還底層的錯誤（例如 http.ErrNotSupported），呼叫端照常比對
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.evicted {
		_ = conn.Close()
		return nil, nil, errEvicted
	}
	w.conn = conn
	return conn, rw, nil
}

func (w *evictable) evict() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.evicted = true
	if w.conn != nil {
		_ = w.conn.Close() // 處理者那邊的讀寫馬上失敗，照斷線收尾並釋放
	}
}
