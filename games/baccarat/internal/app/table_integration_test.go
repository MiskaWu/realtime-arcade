//go:build integration

package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

// prefix 是部署時的網址前綴：edge-caddy 剝掉它再轉給伺服器，前綴以外一律 404。
const prefix = "/baccarat"

// rig 在 synctest bubble 內起完整伺服器，掛在前綴底下。
type rig struct {
	t    *testing.T
	app  *App
	srv  *httptest.Server
	down bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigWrapped(t, nil)
}

// looseConn 是 L3 的每來源連線上限：所有用戶端都從同一個位址連，放寬到不會擋（P-01 的測試另外收緊，見 TestSourceLimitWithLiveConnections）。
var looseConn = config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}

// rigConfig 是 L3 的伺服器設定。
func rigConfig() config.Config {
	return config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: 40 * time.Second, Conn: looseConn,
		SeatsPerSource: table.Seats, // 同上：同一來源的座位上限放寬到整桌（座位上限的測試另外收緊，見 TestSeatsPerSourceWithLiveConnections）
	}
}

// newRigWrapped 同 newRig，公開埠的處理器先經過 wrap（nil 表示不包）。
func newRigWrapped(t *testing.T, wrap func(http.Handler) http.Handler) *rig {
	t.Helper()
	return newRigWith(t, rigConfig(), wrap)
}

// newRigWith 同 newRigWrapped，設定用 cfg。
func newRigWith(t *testing.T, cfg config.Config, wrap func(http.Handler) http.Handler) *rig {
	t.Helper()
	a, err := New(t.Context(), cfg, slog.New(slog.DiscardHandler), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	a.Start(t.Context())
	h := a.Handler()
	if wrap != nil {
		h = wrap(h)
	}
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, h))
	r := &rig{t: t, app: a, srv: httptest.NewTestServer(t, mux)}
	r.srv.Client() // 第一次呼叫才啟動並填 URL
	t.Cleanup(r.shutdown)
	return r
}

func (r *rig) shutdown() {
	if r.down {
		return
	}
	r.down = true
	if err := r.app.Shutdown(context.Background()); err != nil {
		r.t.Errorf("關機：%v", err)
	}
}

func (r *rig) get(path string) int {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), http.MethodGet, r.srv.URL+path, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (r *rig) login(name string) *pb.GuestLoginResponse {
	r.t.Helper()
	body, err := proto.Marshal(&pb.GuestLoginRequest{DisplayName: name})
	if err != nil {
		r.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(r.t.Context(), http.MethodPost, r.srv.URL+prefix+"/v1/auth/guest", bytes.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	var out pb.GuestLoginResponse
	if err != nil || resp.StatusCode != http.StatusOK || proto.Unmarshal(b, &out) != nil {
		r.t.Fatalf("登入：%d %v", resp.StatusCode, err)
	}
	if strings.HasPrefix(out.GetWsUrl(), "/") {
		r.t.Fatalf("ws_url %q 以 / 開頭，掛在前綴底下會連到網站根目錄", out.GetWsUrl())
	}
	return &out
}

// client 是一條連線；訊息由讀取的 goroutine 放進 msgs，結束時記下關線碼。
type client struct {
	t     *testing.T
	ws    *websocket.Conn
	msgs  chan *pb.ServerMessage
	close websocket.StatusCode
}

// dial 連上並送出 Hello。
func (r *rig) dial(l *pb.GuestLoginResponse) *client {
	r.t.Helper()
	c := r.connect(l)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: l.GetAccessToken()}}})
	return c
}

// connect 只連上、不送 Hello。
func (r *rig) connect(l *pb.GuestLoginResponse) *client {
	r.t.Helper()
	return r.connectFrom(l, "")
}

// upgrade 升級成 WebSocket；realIP 非空時帶 X-Real-IP（只有受信任的代理送來的才採用）。被拒時回 HTTP 狀態碼。
func (r *rig) upgrade(l *pb.GuestLoginResponse, realIP string) (*websocket.Conn, int, error) {
	r.t.Helper()
	h := http.Header{}
	if realIP != "" {
		h.Set("X-Real-IP", realIP)
	}
	ws, resp, err := websocket.Dial(r.t.Context(), strings.Replace(r.srv.URL, "http", "ws", 1)+prefix+"/"+l.GetWsUrl(), //nolint:bodyclose // 由 websocket 套件管理
		&websocket.DialOptions{HTTPClient: r.srv.Client(), HTTPHeader: h})
	code := 0
	if resp != nil {
		code = resp.StatusCode
	}
	return ws, code, err
}

// connectFrom 同 connect，帶 X-Real-IP（空字串表示不帶）。
func (r *rig) connectFrom(l *pb.GuestLoginResponse, realIP string) *client {
	r.t.Helper()
	ws, _, err := r.upgrade(l, realIP)
	if err != nil {
		r.t.Fatal(err)
	}
	c := &client{t: r.t, ws: ws, msgs: make(chan *pb.ServerMessage, 256)}
	go func() {
		defer close(c.msgs)
		for {
			_, b, err := ws.Read(r.t.Context())
			if err != nil {
				c.close = websocket.CloseStatus(err)
				return
			}
			var m pb.ServerMessage
			if err := proto.Unmarshal(b, &m); err != nil {
				r.t.Errorf("解不開下行訊息：%v", err)
				return
			}
			c.msgs <- &m
		}
	}()
	return c
}

func (c *client) send(m *pb.ClientMessage) {
	c.t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.ws.Write(c.t.Context(), websocket.MessageBinary, b); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) bet(round string, area pb.Area, amount uint32) *pb.PlaceBet {
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	b := &pb.PlaceBet{RoundId: round, BetId: id, Area: area, Amount: amount}
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{PlaceBet: b}})
	return b
}

// closed 讀到連線結束，回關線碼。
func (c *client) closed() websocket.StatusCode {
	for range c.msgs { // 讀完為止
	}
	return c.close
}

// wait 等某一種訊息，期間每 5 秒送 Ping；連線結束或 30 秒沒等到就失敗。
func wait[T any](c *client, pick func(*pb.ServerMessage) *T) *T {
	c.t.Helper()
	ping := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	limit := time.After(30 * time.Second)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.t.Fatalf("等訊息時連線斷了：%d", c.close)
			}
			if v := pick(m); v != nil {
				return v
			}
		case <-ping.C:
			c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
		case <-limit:
			c.t.Fatal("等不到訊息")
		}
	}
}

// 從前綴底下登入、押注、看到結算；中途斷線重連，注還在、結果照樣收到。
func TestPlayOneRoundUnderPathPrefix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		if got := r.get("/healthz"); got != http.StatusNotFound {
			t.Fatalf("前綴以外應該 404：%d", got)
		}
		if a, b := r.get(prefix+"/healthz"), r.get(prefix+"/readyz"); a != http.StatusOK || b != http.StatusOK {
			t.Fatalf("前綴底下的健康檢查：%d %d", a, b)
		}
		l := r.login("阿明")
		c := r.dial(l)
		if s := wait(c, (*pb.ServerMessage).GetTableSnapshot); s.GetDisplayName() != "阿明" || s.GetBalance() != l.GetBalance() {
			t.Fatalf("快照：%v", s)
		}
		opened := wait(c, (*pb.ServerMessage).GetRoundOpened)
		b := c.bet(opened.GetRoundId(), pb.Area_AREA_BANKER, 100)
		if acc := wait(c, (*pb.ServerMessage).GetBetAccepted); !bytes.Equal(acc.GetBet().GetBetId(), b.GetBetId()) || acc.GetBalance() != 9900 {
			t.Fatalf("接受：%v", acc)
		}

		// 重新整理：同一個 token 連回來。
		_ = c.ws.CloseNow()
		c = r.dial(l)
		s := wait(c, (*pb.ServerMessage).GetTableSnapshot)
		if s.GetRoundId() != opened.GetRoundId() || len(s.GetMyBets()) != 1 || s.GetBalance() != 9900 {
			t.Fatalf("重連的快照：%v", s)
		}
		// 沒收到回覆而重送：不重複扣。
		c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{PlaceBet: b}})
		if acc := wait(c, (*pb.ServerMessage).GetBetAccepted); !acc.GetResent() || acc.GetBalance() != 9900 {
			t.Fatalf("重送：%v", acc)
		}

		dealt := wait(c, (*pb.ServerMessage).GetDealt)
		mine := wait(c, (*pb.ServerMessage).GetMyResult)
		if sum := sha256.Sum256(mine.GetSeed()); !bytes.Equal(sum[:], opened.GetSeedCommit()) {
			t.Fatal("公開的種子和承諾對不上")
		}
		seed := prf.Seed(mine.GetSeed())
		res := sim.Resolve(sim.Deal(&seed))
		st, err := sim.Settle(rules.AreaBanker, 100, res.Outcome)
		if err != nil {
			t.Fatal(err)
		}
		if dealt.GetWinner() != pb.Area(res.Outcome) || int64(mine.GetBalance()) != 9900+st.Return() {
			t.Fatalf("結果 %v，餘額 %d，應為 %d", dealt.GetWinner(), mine.GetBalance(), 9900+st.Return())
		}
		if next := wait(c, (*pb.ServerMessage).GetRoundOpened); next.GetRoundId() == opened.GetRoundId() {
			t.Fatal("沒有開新的一局")
		}
	})
}

func TestConnectionRules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		l := r.login("A")
		if got := r.dial(&pb.GuestLoginResponse{WsUrl: l.GetWsUrl(), AccessToken: l.GetAccessToken() + "x"}).closed(); got != 4001 {
			t.Errorf("token 不對應以 4001 關線：%d", got)
		}
		// 同一把密鑰簽、但用途不是登入或簽發者是別款遊戲的憑證，一律 4001（platform/session 的用途與簽發者檢查）。
		for _, c := range []struct{ name, issuer, kind string }{{"用途不是登入", "baccarat", "room"}, {"別款遊戲簽的", "slots", session.KindAccess}} {
			signer, err := session.New(c.issuer, r.app.cfg.JWTSecret)
			if err != nil {
				t.Fatal(err)
			}
			tok, err := signer.Sign(&session.Claims{Kind: c.kind, Sub: "intruder"}, time.Now(), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.dial(&pb.GuestLoginResponse{WsUrl: l.GetWsUrl(), AccessToken: tok}).closed(); got != 4001 {
				t.Errorf("%s的憑證應以 4001 關線：%d", c.name, got)
			}
		}
		first := r.dial(l)
		wait(first, (*pb.ServerMessage).GetTableSnapshot)
		second := r.dial(l)
		if got := first.closed(); got != 4009 {
			t.Errorf("被同一位玩家的新連線取代應以 4009 關線：%d", got)
		}
		wait(second, (*pb.ServerMessage).GetTableSnapshot)
		second.send(&pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{PlaceBet: &pb.PlaceBet{BetId: []byte("short")}}})
		if got := second.closed(); got != 4003 {
			t.Errorf("bet_id 長度不對應以 4003 關線：%d", got)
		}
		idle := r.dial(l)
		if got := idle.closed(); got != websocket.StatusGoingAway {
			t.Errorf("閒置應以 1001 關線：%d", got)
		}
		spam := r.dial(l)
		wait(spam, (*pb.ServerMessage).GetTableSnapshot)
		go func() {
			b, _ := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
			for spam.ws.Write(t.Context(), websocket.MessageBinary, b) == nil { //nolint:revive // 寫到被關為止
			}
		}()
		if got := spam.closed(); got != 4006 {
			t.Errorf("送太快應以 4006 關線：%d", got)
		}
	})
}

// slowConn 讓伺服器每寫一次都要花 10 ms（bubble 裡的假時間）。假時間只在 bubble 裡所有 goroutine 都卡住時才前進，
// 所以 Shutdown 若不等連線送完，一定在最後一局的結果寫出去之前就返回：測試不靠排程運氣。
type slowConn struct{ net.Conn }

func (c slowConn) Write(b []byte) (int, error) {
	time.Sleep(10 * time.Millisecond)
	n, err := c.Conn.Write(b)
	if err != nil {
		return n, fmt.Errorf("slowConn: %w", err)
	}
	return n, nil
}

// slowWrites 把升級後的 WebSocket 換成 slowConn：websocket 套件經由 Hijack 拿到的 bufio.Writer 寫出。
type slowWrites struct{ http.ResponseWriter }

func (w slowWrites) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, brw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, fmt.Errorf("hijack: %w", err)
	}
	sc := slowConn{c}
	return sc, bufio.NewReadWriter(brw.Reader, bufio.NewWriter(sc)), nil
}

// 排空關機：Shutdown 返回之後程序就結束，還在送的訊息會跟著消失。所以 Shutdown 返回的那一刻，用戶端必須已經收到
// 最後一局的結果（protocol.md §3 第 8 步，lessons L-804）。只檢查那一刻已經在用戶端手上的訊息，不再等。
func TestShutdownReturnsAfterConnectionsFlushed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRigWrapped(t, func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { h.ServeHTTP(slowWrites{w}, req) })
		})
		c := r.dial(r.login("A"))
		opened := wait(c, (*pb.ServerMessage).GetRoundOpened)
		c.bet(opened.GetRoundId(), pb.Area_AREA_PLAYER, 100)
		wait(c, (*pb.ServerMessage).GetBetAccepted)
		done := make(chan struct{})
		go func() {
			r.shutdown()
			close(done)
		}()
		// 排空要把這局打完（十幾秒）；照用戶端的做法每 2 秒送 Ping，免得伺服器 15 秒沒收到訊息、以閒置關線。
		// 連線可能已經關了，寫入失敗不算錯。
		ping, err := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
		if err != nil {
			t.Fatal(err)
		}
		tick := time.NewTicker(2 * time.Second)
	run:
		for {
			select {
			case <-done:
				break run
			case <-tick.C:
				_ = c.ws.Write(t.Context(), websocket.MessageBinary, ping)
			}
		}
		tick.Stop()
		got := false
	drain:
		for {
			select {
			case m, ok := <-c.msgs:
				if !ok {
					break drain
				}
				got = got || m.GetMyResult().GetRoundId() == opened.GetRoundId()
			default:
				break drain
			}
		}
		if !got {
			t.Fatal("Shutdown 返回時用戶端還沒收到最後一局的結果；程序這時結束，結果就沒送到")
		}
		if s := c.closed(); s != websocket.StatusGoingAway {
			t.Fatalf("排空完應以 1001 關線：%d", s)
		}
	})
}

// 握手逾時不是憑證壞了（protocol.md §6.2）：連上之後 3 秒內沒送 Hello 以 4002 關線，不是會讓用戶端清掉憑證、
// 換成新訪客的 4001；同一張憑證馬上重連，仍是同一位玩家、同一份積分（#79，lessons L-802）。
func TestHelloTimeoutKeepsIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		l := r.login("A")
		first := r.dial(l)
		opened := wait(first, (*pb.ServerMessage).GetRoundOpened)
		first.bet(opened.GetRoundId(), pb.Area_AREA_PLAYER, 100)
		before := wait(first, (*pb.ServerMessage).GetBetAccepted).GetBalance()
		_ = first.ws.Close(websocket.StatusNormalClosure, "")
		first.closed()

		if got := r.connect(l).closed(); got != 4002 {
			t.Fatalf("握手逾時應以 4002 關線（4001 會讓用戶端換成新訪客）：%d", got)
		}
		again := wait(r.dial(l), (*pb.ServerMessage).GetTableSnapshot)
		if again.GetDisplayName() != "A" || again.GetBalance() != before {
			t.Errorf("同一張憑證重連應是同一位玩家、同一份積分：%q %d，應為 %q %d", again.GetDisplayName(), again.GetBalance(), "A", before)
		}
	})
}

// 送出的額度跟著玩家，不跟著連線：送太快被關線之後馬上重連，額度不會重新給滿，下一則就再被關線。
func TestReconnectKeepsRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		l := r.login("A")
		spam := r.dial(l)
		wait(spam, (*pb.ServerMessage).GetTableSnapshot)
		go func() {
			b, _ := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
			for spam.ws.Write(t.Context(), websocket.MessageBinary, b) == nil { //nolint:revive // 寫到被關為止
			}
		}()
		if got := spam.closed(); got != 4006 {
			t.Fatalf("送太快應以 4006 關線：%d", got)
		}
		again := r.dial(l)
		wait(again, (*pb.ServerMessage).GetTableSnapshot)
		again.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
		if got := again.closed(); got != 4006 {
			t.Errorf("重連不該重新給滿額度，應以 4006 關線：%d", got)
		}
	})
}

// 關機：先讓 /readyz 失敗、打完有注的這一局，玩家看到結果之後才被關線。
func TestShutdownFinishesTheRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		c := r.dial(r.login("A"))
		opened := wait(c, (*pb.ServerMessage).GetRoundOpened)
		c.bet(opened.GetRoundId(), pb.Area_AREA_PLAYER, 100)
		wait(c, (*pb.ServerMessage).GetBetAccepted)
		go r.shutdown()
		synctest.Wait()
		if got := r.get(prefix + "/readyz"); got != http.StatusServiceUnavailable {
			t.Errorf("排空時 /readyz 應回 503：%d", got)
		}
		if mine := wait(c, (*pb.ServerMessage).GetMyResult); mine.GetRoundId() != opened.GetRoundId() {
			t.Errorf("結果：%v", mine)
		}
		if got := c.closed(); got != websocket.StatusGoingAway {
			t.Errorf("排空完應以 1001 關線：%d", got)
		}
	})
}

// edge 是部署平台的 edge-caddy：受信任的代理，只有它送來的 X-Real-IP 才採用（驗收 E4）。
const edge = "172.30.0.2"

// dialFrom 同 dial，帶 X-Real-IP。
func (r *rig) dialFrom(l *pb.GuestLoginResponse, realIP string) *client {
	r.t.Helper()
	c := r.connectFrom(l, realIP)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: l.GetAccessToken()}}})
	return c
}

// viaEdge 讓所有請求都像是經 edge 轉來（對端是受信任的代理，X-Real-IP 才算數）。
func viaEdge(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.RemoteAddr = edge + ":40000"
		h.ServeHTTP(w, req)
	})
}

// drain 讀到連線結束，回收到幾則下行訊息與關線碼。
func (c *client) drain() (int, websocket.StatusCode) {
	n := 0
	for range c.msgs {
		n++
	}
	return n, c.close
}

// 每來源的連線上限（protocol.md §5.3，#114 P-01；platform/sourcelimit）：經受信任的代理帶 X-Real-IP，
// 在連線還活著的時候量。同一來源超過 PerSource 的那條在升級之前就被拒（429），別的來源照常入座；
// 同一個區塊的未完成握手超過 BlockPending 時，最舊的那條被直接關掉，而且在那之前收不到任何下行；
// 握手完成後不再算未完成握手，全部斷線後計數歸零（處理者等連線結束才回來，計數才不會提早歸零）。
func TestSourceLimitWithLiveConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := rigConfig()
		cfg.Conn = config.ConnLimits{PerSource: 2, Pending: 8, MaxSources: 8, BlockPending: 2, BlockSources: 8}
		cfg.TrustedProxies = []netip.Addr{netip.MustParseAddr(edge)}
		r := newRigWith(t, cfg, viaEdge)

		// 同一來源：兩條完成握手、入座；第三條在升級之前就被拒，別的來源照常入座
		seated := make([]*client, 0, 3)
		for _, who := range []string{"甲一", "甲二"} {
			c := r.dialFrom(r.login(who), "198.51.100.7")
			wait(c, (*pb.ServerMessage).GetTableSnapshot)
			seated = append(seated, c)
		}
		if _, code, err := r.upgrade(r.login("甲三"), "198.51.100.7"); err == nil || code != http.StatusTooManyRequests {
			t.Fatalf("同一來源的第三條連線：狀態 %d、錯誤 %v，要在升級之前回 429", code, err)
		}
		b := r.dialFrom(r.login("乙"), "203.0.113.9")
		wait(b, (*pb.ServerMessage).GetTableSnapshot)
		seated = append(seated, b)
		synctest.Wait()
		if st := r.app.conns.Stats(); st.Sources != 2 || st.Pending != 0 || st.Conns != 3 || st.RejectedPerSource != 1 {
			t.Fatalf("三條在座的連線：%+v，要 2 個來源、0 條未完成握手、3 條連線、同一來源被拒 1 次", st)
		}

		// 同一個區塊（192.0.2.0/24）的三個來源各開一條、都不送 Hello：第三條進來時擠掉最舊的那條
		pending := make([]*client, 0, 3)
		for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"} {
			pending = append(pending, r.connectFrom(r.login("丙"+ip), ip))
			synctest.Wait()
		}
		if n, code := pending[0].drain(); n != 0 || code == closeHelloTimeoutCode {
			t.Fatalf("被擠掉的那條收到 %d 則下行、關線碼 %d：要在送出任何狀態之前就被直接關掉（不是等到握手逾時）", n, code)
		}
		if st := r.app.conns.Stats(); st.Pending != 2 || st.EvictedBlockPending != 1 {
			t.Fatalf("區塊的未完成握手：%+v，要剩 2 條、擠掉 1 次", st)
		}

		// 全部斷線：沒送 Hello 的等握手逾時，在座的自己關；處理者都回來之後計數歸零
		for _, c := range seated {
			_ = c.ws.Close(websocket.StatusNormalClosure, "")
		}
		for _, c := range append(seated, pending[1:]...) {
			c.drain()
		}
		synctest.Wait()
		if st := r.app.conns.Stats(); st.Sources != 0 || st.Blocks != 0 || st.Conns != 0 || st.Pending != 0 {
			t.Fatalf("全部斷線之後：%+v，要全部歸零", st)
		}
	})
}

// closeHelloTimeoutCode 是握手逾時的關線碼（protocol.md §6.2）：被擠掉的連線不該等到它。
const closeHelloTimeoutCode websocket.StatusCode = 4002

// refusedFull 讀到連線結束：沒收到快照（沒入座），關線碼是 4005（坐不下，protocol.md §6.2）。
func refusedFull(t *testing.T, c *client, who string) {
	t.Helper()
	for m := range c.msgs {
		if m.GetTableSnapshot() != nil {
			t.Fatalf("%s 收到快照：不該入座", who)
		}
	}
	if c.close != 4005 {
		t.Fatalf("%s 的關線碼 %d，要 4005", who, c.close)
	}
}

// 同一來源的座位上限（table.md §1，#114 P-01）：經受信任的代理帶 X-Real-IP，用真連線量。同一來源坐滿 2 位之後第 3 位以 4005
// 關線、不入座，別的來源照常入座下注；IPv6 同一個 /64 算同一個來源；有人離座就坐得進來；同一位玩家從坐滿的來源換連線照常取代；
// 換到已經坐了 2 位其他玩家的來源時新連線被擋，舊連線照常在座、照常下注。
func TestSeatsPerSourceWithLiveConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := rigConfig()
		cfg.SeatsPerSource, cfg.GuestPerMin = 2, 100
		cfg.TrustedProxies = []netip.Addr{netip.MustParseAddr(edge)}
		r := newRigWith(t, cfg, viaEdge)
		const home = "198.51.100.7"
		seat := func(l *pb.GuestLoginResponse, ip string) *client {
			t.Helper()
			c := r.dialFrom(l, ip)
			wait(c, (*pb.ServerMessage).GetTableSnapshot)
			return c
		}

		// 時間往前走時，沒送心跳的連線過 15 秒會以閒置關線（1001）；所以要驗的都在開局之前做完，最後才讓乙等下一局、下注
		a1l, a2l, a3l, bl := r.login("甲一"), r.login("甲二"), r.login("甲三"), r.login("乙")
		a1, a2 := seat(a1l, home), seat(a2l, home)
		refusedFull(t, r.dialFrom(a3l, home), "同一來源的第 3 位")
		b := seat(bl, "203.0.113.9")

		// 同一位玩家從坐滿的來源換連線：照常取代，舊連線以 4009 關
		seat(a2l, home)
		if _, code := a2.drain(); code != 4009 {
			t.Fatalf("被取代的舊連線關線碼 %d，要 4009", code)
		}

		// IPv6：同一個 /64 的不同位址是同一個來源，不同的 /64 各自算
		seat(r.login("六一"), "2001:db8:1:2::1")
		seat(r.login("六二"), "2001:db8:1:2::2")
		refusedFull(t, r.dialFrom(r.login("六三"), "2001:db8:1:2:ffff::3"), "同一個 /64 的第 3 位")
		seat(r.login("六四"), "2001:db8:1:3::1")

		// 甲一離座，甲三就坐得進來
		_ = a1.ws.Close(websocket.StatusNormalClosure, "")
		a1.drain()
		synctest.Wait()
		seat(a3l, home)

		// 乙換到已經坐了 2 位其他玩家（甲二、甲三）的來源：新連線被擋，舊連線照常在座、下得了注
		refusedFull(t, r.dialFrom(bl, home), "乙換來源的新連線")
		opened := wait(b, (*pb.ServerMessage).GetRoundOpened)
		b.bet(opened.GetRoundId(), pb.Area_AREA_BANKER, 100)
		wait(b, (*pb.ServerMessage).GetBetAccepted)
	})
}
