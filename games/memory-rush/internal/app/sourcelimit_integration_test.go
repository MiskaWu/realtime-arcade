//go:build integration

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// looseConn 是 L3 的每來源連線上限：所有用戶端都從同一個位址連，放寬到不會擋（P-01 的測試另外收緊）。
var looseConn = config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}

// edgeAddr 是部署平台的 edge-caddy：受信任的代理，只有它送來的 X-Real-IP 才採用（驗收 E4）。
const edgeAddr = "172.30.0.2"

// metricValue 讀註冊表裡某個指標的值；labels 是 "名稱=值"（空字串表示沒有標籤）。
func metricValue(t *testing.T, a *App, name, label string) float64 {
	t.Helper()
	mfs, err := a.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() != name {
			continue
		}
		for _, m := range mf.GetMetric() {
			l := ""
			for _, p := range m.GetLabel() {
				l = p.GetName() + "=" + p.GetValue()
			}
			if l == label {
				return m.GetGauge().GetValue() + m.GetCounter().GetValue()
			}
		}
	}
	t.Fatalf("沒有指標 %s{%s}", name, label)
	return 0
}

// 每來源的連線上限（protocol.md §5，#114 P-01；platform/sourcelimit）：經受信任的代理帶 X-Real-IP，在連線還活著的時候量。
// 同一來源超過 PerSource 的那條在升級之前就被拒（429），別的來源照常進房；同一個區塊的未完成握手超過 BlockPending 時，
// 最舊的那條被直接關掉，在那之前收不到任何下行、也不是等到握手逾時；握手完成後不再算未完成握手，全部斷線後計數歸零。
func TestSourceLimitWithLiveConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := testConfig()
		cfg.GuestPerMin = 100
		cfg.Conn = config.ConnLimits{PerSource: 2, Pending: 8, MaxSources: 8, BlockPending: 2, BlockSources: 8}
		cfg.TrustedProxies = []netip.Addr{netip.MustParseAddr(edgeAddr)}
		a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
		if err != nil {
			t.Fatal(err)
		}
		a.Start(t.Context())
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RemoteAddr = edgeAddr + ":40000" // 所有請求都經 edge 轉來
			a.Handler().ServeHTTP(w, r)
		}))
		h := &harness{t: t, app: a, srv: srv, cli: &botclient.Client{Base: srv.URL, HTTP: srv.Client(), DialHTTP: srv.Client()}}
		t.Cleanup(func() {
			if err := a.Shutdown(context.Background()); err != nil {
				t.Errorf("shutdown: %v", err)
			}
			a.Close()
		})
		seats := h.joinAll("甲一", "甲二", "乙", "丙")
		// dial 從 ip 連進房間；hello 為真時送 Hello。被拒時回 HTTP 狀態碼。
		dial := func(s *seat, ip string, hello bool) (*websocket.Conn, int) {
			t.Helper()
			u, err := h.cli.WSURL(s.join.GetWsUrl())
			if err != nil {
				t.Fatal(err)
			}
			ws, resp, err := websocket.Dial(t.Context(), u, &websocket.DialOptions{ //nolint:bodyclose // 由 websocket 套件管理
				HTTPClient: srv.Client(), HTTPHeader: http.Header{"X-Real-Ip": {ip}},
			})
			if err != nil {
				if resp == nil {
					t.Fatal(err)
				}
				return nil, resp.StatusCode
			}
			t.Cleanup(func() { _ = ws.CloseNow() })
			ws.SetReadLimit(64 << 10)
			if hello {
				if err := botclient.Send(t.Context(), ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{
					ProtocolVersion: botclient.ProtocolVersion, RoomToken: s.join.GetRoomToken(), ClientBuild: "l3",
				}}}); err != nil {
					t.Fatal(err)
				}
				readUntil(t, ws, func(m *pb.ServerMessage) bool { return m.GetWelcome() != nil })
			}
			return ws, http.StatusSwitchingProtocols
		}
		stat := func(name, label string) float64 { t.Helper(); return metricValue(t, a, "mr_sourcelimit_"+name, label) }

		// 同一來源：兩條完成握手；第三條在升級之前就被拒，別的來源照常進房
		a1, _ := dial(seats[0], "198.51.100.7", true)
		a2, _ := dial(seats[1], "198.51.100.7", true)
		if _, code := dial(seats[2], "198.51.100.7", true); code != http.StatusTooManyRequests {
			t.Fatalf("同一來源的第三條連線：狀態 %d，要在升級之前回 429", code)
		}
		b, _ := dial(seats[2], "203.0.113.9", true)
		synctest.Wait()
		if s, p, c, r := stat("sources", ""), stat("pending", ""), stat("conns", ""), stat("rejected_total", "reason=per_source"); s != 2 || p != 0 || c != 3 || r != 1 {
			t.Fatalf("三條完成握手的連線：來源 %v、未完成握手 %v、連線 %v、同一來源被拒 %v，要 2、0、3、1", s, p, c, r)
		}

		// 同一個區塊（192.0.2.0/24）的三個來源各開一條、都不送 Hello：第三條進來時擠掉最舊的那條
		p0, _ := dial(seats[3], "192.0.2.1", false)
		p1, _ := dial(seats[3], "192.0.2.2", false)
		p2, _ := dial(seats[3], "192.0.2.3", false)
		typ, _, err := p0.Read(t.Context())
		if err == nil || websocket.CloseStatus(err) == 4001 {
			t.Fatalf("被擠掉的那條收到訊息（型別 %v）或等到握手逾時（%v）：要在送出任何東西之前就被直接關掉", typ, err)
		}
		synctest.Wait()
		if p, e := stat("pending", ""), stat("evicted_total", "scope=block"); p != 2 || e != 1 {
			t.Fatalf("區塊的未完成握手：剩 %v 條、擠掉 %v 次，要 2、1", p, e)
		}

		// 全部斷線：處理者都回來之後計數歸零
		for _, ws := range []*websocket.Conn{a1, a2, b, p1, p2} {
			_ = ws.CloseNow()
		}
		synctest.Wait()
		if s, bl, c, p := stat("sources", ""), stat("blocks", ""), stat("conns", ""), stat("pending", ""); s != 0 || bl != 0 || c != 0 || p != 0 {
			t.Fatalf("全部斷線之後：來源 %v、區塊 %v、連線 %v、未完成握手 %v，要全部歸零", s, bl, c, p)
		}
	})
}
