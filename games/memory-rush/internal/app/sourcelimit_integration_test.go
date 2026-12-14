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

// limitRig 是每來源上限的 L3 場景：所有請求都經受信任的代理（edge）轉來、帶 X-Real-IP，四個座位已經配好房間。
type limitRig struct {
	t     *testing.T
	app   *App
	srv   *httptest.Server
	cli   *botclient.Client
	seats []*seat
}

// newLimitRig 照 conn 建 App、起伺服器、配好四個座位；要在 synctest 的泡泡裡呼叫。
func newLimitRig(t *testing.T, conn config.ConnLimits) *limitRig {
	t.Helper()
	cfg := testConfig()
	cfg.GuestPerMin = 100
	cfg.Conn = conn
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
	return &limitRig{t: t, app: a, srv: srv, cli: h.cli, seats: h.joinAll("甲一", "甲二", "乙", "丙")}
}

// dial 從 ip 連進 s 的房間；hello 為真時送 Hello 並等到 Welcome。被拒時回 HTTP 狀態碼。
func (r *limitRig) dial(s *seat, ip string, hello bool) (*websocket.Conn, int) {
	t := r.t
	t.Helper()
	u, err := r.cli.WSURL(s.join.GetWsUrl())
	if err != nil {
		t.Fatal(err)
	}
	ws, resp, err := websocket.Dial(t.Context(), u, &websocket.DialOptions{ //nolint:bodyclose // 由 websocket 套件管理
		HTTPClient: r.srv.Client(), HTTPHeader: http.Header{"X-Real-Ip": {ip}},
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
		r.hello(ws, s)
		readUntil(t, ws, func(m *pb.ServerMessage) bool { return m.GetWelcome() != nil })
	}
	return ws, http.StatusSwitchingProtocols
}

// hello 在 ws 上送 s 的 Hello。
func (r *limitRig) hello(ws *websocket.Conn, s *seat) {
	r.t.Helper()
	if err := botclient.Send(r.t.Context(), ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{
		ProtocolVersion: botclient.ProtocolVersion, RoomToken: s.join.GetRoomToken(), ClientBuild: "l3",
	}}}); err != nil {
		r.t.Fatal(err)
	}
}

// stat 讀 mr_sourcelimit_<name>{label}。
func (r *limitRig) stat(name, label string) float64 {
	r.t.Helper()
	return metricValue(r.t, r.app, "mr_sourcelimit_"+name, label)
}

// 每來源的連線上限（protocol.md §5，#114 P-01；platform/sourcelimit）：經受信任的代理帶 X-Real-IP，在連線還活著的時候量。
// 同一來源超過 PerSource 的那條在升級之前就被拒（429），別的來源照常進房；同一個區塊的未完成握手超過 BlockPending 時，
// 最舊的那條被直接關掉，在那之前收不到任何下行、也不是等到握手逾時；握手完成後不再算未完成握手，全部斷線後計數歸零。
func TestSourceLimitWithLiveConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLimitRig(t, config.ConnLimits{PerSource: 2, Pending: 8, MaxSources: 8, BlockPending: 2, BlockSources: 8})
		seats := r.seats

		// 同一來源：兩條完成握手；第三條在升級之前就被拒，別的來源照常進房
		a1, _ := r.dial(seats[0], "198.51.100.7", true)
		a2, _ := r.dial(seats[1], "198.51.100.7", true)
		if _, code := r.dial(seats[2], "198.51.100.7", true); code != http.StatusTooManyRequests {
			t.Fatalf("同一來源的第三條連線：狀態 %d，要在升級之前回 429", code)
		}
		b, _ := r.dial(seats[2], "203.0.113.9", true)
		synctest.Wait()
		if s, p, c, rj := r.stat("sources", ""), r.stat("pending", ""), r.stat("conns", ""), r.stat("rejected_total", "reason=per_source"); s != 2 || p != 0 || c != 3 || rj != 1 {
			t.Fatalf("三條完成握手的連線：來源 %v、未完成握手 %v、連線 %v、同一來源被拒 %v，要 2、0、3、1", s, p, c, rj)
		}

		// 同一個區塊（192.0.2.0/24）的三個來源各開一條、都不送 Hello：第三條進來時擠掉最舊的那條
		p0, _ := r.dial(seats[3], "192.0.2.1", false)
		p1, _ := r.dial(seats[3], "192.0.2.2", false)
		p2, _ := r.dial(seats[3], "192.0.2.3", false)
		typ, _, err := p0.Read(t.Context())
		if err == nil || websocket.CloseStatus(err) == 4001 {
			t.Fatalf("被擠掉的那條收到訊息（型別 %v）或等到握手逾時（%v）：要在送出任何東西之前就被直接關掉", typ, err)
		}
		synctest.Wait()
		if p, e := r.stat("pending", ""), r.stat("evicted_total", "scope=block"); p != 2 || e != 1 {
			t.Fatalf("區塊的未完成握手：剩 %v 條、擠掉 %v 次，要 2、1", p, e)
		}

		// 全部斷線：處理者都回來之後計數歸零
		for _, ws := range []*websocket.Conn{a1, a2, b, p1, p2} {
			_ = ws.CloseNow()
		}
		synctest.Wait()
		if s, bl, c, p := r.stat("sources", ""), r.stat("blocks", ""), r.stat("conns", ""), r.stat("pending", ""); s != 0 || bl != 0 || c != 0 || p != 0 {
			t.Fatalf("全部斷線之後：來源 %v、區塊 %v、連線 %v、未完成握手 %v，要全部歸零", s, bl, c, p)
		}
	})
}

// 握手完成時才被拒（protocol.md §3）：連上時來源數還沒滿，送 Hello 之前別的來源先完成握手把它占滿，
// 驗過 Hello 那一刻就被拒、直接斷線（1006），不入座、不收到 Welcome，計入 mr_ws_close_total{code="1006"}
// （伺服器主動關線的分佈裡看得到這一類；原因另見 mr_sourcelimit_rejected_total{reason="sources"}）。
func TestEstablishRejectedIsCountedAsClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLimitRig(t, config.ConnLimits{PerSource: 2, Pending: 8, MaxSources: 1, BlockPending: 8, BlockSources: 1})
		late, _ := r.dial(r.seats[0], "198.51.100.7", false) // 來源數 0：升級放行，還沒送 Hello
		r.dial(r.seats[1], "203.0.113.9", true)              // 別的來源完成握手：來源數滿了
		synctest.Wait()
		r.hello(late, r.seats[0])
		if typ, _, err := late.Read(t.Context()); err == nil || websocket.CloseStatus(err) != -1 {
			t.Fatalf("來源數已滿時送 Hello：收到訊息（型別 %v）或關線碼 %d（%v），要直接斷線", typ, websocket.CloseStatus(err), err)
		}
		synctest.Wait()
		if s, rj := r.stat("sources", ""), r.stat("rejected_total", "reason=sources"); s != 1 || rj != 1 {
			t.Fatalf("握手完成時被拒：來源 %v、來源數已滿被拒 %v，要 1、1", s, rj)
		}
		if got := metricValue(t, r.app, "mr_ws_close_total", "code=1006"); got != 1 {
			t.Errorf("mr_ws_close_total{code=\"1006\"} 是 %v，要 1", got)
		}
	})
}
