//go:build integration

package app

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// edgeAddr 是部署平台的 edge-caddy：受信任的代理，只有它送來的 X-Real-IP 才採用（驗收 E4）。
const edgeAddr = "172.30.0.2"

// upgrade 從 realIP（經 edge 代報）連 /v1/ws；被拒時回 HTTP 狀態碼。
func (s *server) upgrade(t *testing.T, realIP string) (*client, int, error) {
	t.Helper()
	h := http.Header{}
	h.Set("X-Real-IP", realIP)
	ws, res, err := websocket.Dial(t.Context(), strings.Replace(s.base, "http", "ws", 1)+"/v1/ws", &websocket.DialOptions{HTTPHeader: h})
	code := 0
	if res != nil {
		code = res.StatusCode
		if res.Body != nil {
			_ = res.Body.Close()
		}
	}
	if err != nil {
		return nil, code, err //nolint:wrapcheck // 測試輔助
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &client{t: t, ws: ws}, code, nil
}

// enterFrom 從 realIP 連上、送 Hello、等到 Welcome。
func (s *server) enterFrom(t *testing.T, realIP string) *client {
	t.Helper()
	c, code, err := s.upgrade(t, realIP)
	if err != nil {
		t.Fatalf("%s 連不上：%d %v", realIP, code, err)
	}
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: s.login(t), TitleId: title}}})
	if c.recv().GetWelcome() == nil {
		t.Fatalf("%s 沒有收到 Welcome", realIP)
	}
	return c
}

// eventually 在 5 秒內等 ok 成立（連線的處理在伺服器的 goroutine 裡，計數晚一點才到）。
func eventually(t *testing.T, what string, get func() sourcelimit.ConnStats, ok func(sourcelimit.ConnStats) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := get()
		if ok(s) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s：%+v", what, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// 驗收 CS6、CS7：每來源的連線上限（game-rules §16，#114 P-01；platform/sourcelimit）：經受信任的代理帶 X-Real-IP，
// 在連線還活著的時候量。同一來源超過 PerSource 的那條在升級之前就被拒（429），別的來源照常進場；
// 同一個區塊的未完成握手超過 BlockPending 時，最舊的那條被直接關掉（不是等到握手逾時）；
// 進場後不再算未完成握手，全部斷線後計數歸零（處理者等連線結束才回來，計數才不會提早歸零）。
func TestSourceLimitWithLiveConnections(t *testing.T) {
	cfg := l3Config()
	cfg.Conn = config.ConnLimits{PerSource: 2, Pending: 8, MaxSources: 8, BlockPending: 2, BlockSources: 8}
	cfg.TrustedProxies = []netip.Addr{netip.MustParseAddr(edgeAddr)}
	s := startWith(t, cfg, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RemoteAddr = edgeAddr + ":40000" // 所有請求都經 edge 轉來
			h.ServeHTTP(w, r)
		})
	})
	stats := s.app.limits.conns.Stats

	// 同一來源：兩條進場；第三條在升級之前就被拒，別的來源照常進場
	in := []*client{s.enterFrom(t, "198.51.100.7"), s.enterFrom(t, "198.51.100.7")}
	if _, code, err := s.upgrade(t, "198.51.100.7"); err == nil || code != http.StatusTooManyRequests {
		t.Fatalf("同一來源的第三條連線：狀態 %d、錯誤 %v，要在升級之前回 429", code, err)
	}
	in = append(in, s.enterFrom(t, "203.0.113.9"))
	eventually(t, "三條在場的連線要 2 個來源、0 條未完成握手、3 條連線、同一來源被拒 1 次", stats, func(st sourcelimit.ConnStats) bool {
		return st.Sources == 2 && st.Pending == 0 && st.Conns == 3 && st.RejectedPerSource == 1
	})

	// 同一個區塊（192.0.2.0/24）的三個來源各開一條、都不送 Hello：第三條進來時擠掉最舊的那條
	var pending []*client
	for i, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
		c, code, err := s.upgrade(t, ip)
		if err != nil {
			t.Fatalf("%s 連不上：%d %v", ip, code, err)
		}
		pending = append(pending, c)
		eventually(t, "未完成握手的連線還沒算進來", stats, func(st sourcelimit.ConnStats) bool { return st.Pending == min(i+1, 2) })
	}
	start := time.Now()
	if code := pending[0].closed(); code == wsconn.CloseUnauthenticated || time.Since(start) >= wsconn.HelloTimeout {
		t.Fatalf("被擠掉的那條關線碼 %d、等了 %v：要直接被關掉，不是等到握手逾時（%v）", code, time.Since(start), wsconn.HelloTimeout)
	}
	if st := stats(); st.Pending != 2 || st.EvictedBlockPending != 1 {
		t.Fatalf("區塊的未完成握手：%+v，要剩 2 條、擠掉 1 次", st)
	}

	// 全部斷線：沒送 Hello 的等握手逾時，在場的自己關；處理者都回來之後計數歸零
	for _, c := range in {
		_ = c.ws.Close(websocket.StatusNormalClosure, "")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*wsconn.HelloTimeout)
	defer cancel()
	for _, c := range pending[1:] {
		for {
			if _, _, err := c.ws.Read(ctx); err != nil {
				break
			}
		}
	}
	eventually(t, "全部斷線之後要全部歸零", stats, func(st sourcelimit.ConnStats) bool {
		return st.Sources == 0 && st.Blocks == 0 && st.Conns == 0 && st.Pending == 0
	})
}
