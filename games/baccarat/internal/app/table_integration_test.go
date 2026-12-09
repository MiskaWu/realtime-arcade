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
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// prefix 是部署時的網址前綴：edge-caddy 剝掉它再轉給伺服器，前綴以外一律 404。
const prefix = "/baccarat"

// gmKey 是整合測試的 MR_GM_TOKEN：GM 埠的端點開著。
const gmKey = "l3-integration-gm-token-0123456789abcdef"

// rig 在 synctest bubble 內起完整伺服器，掛在前綴底下。
type rig struct {
	t    *testing.T
	app  *App
	srv  *httptest.Server
	stop func() error // 關機：牌桌排空、連線送完
	down bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigWrapped(t, nil)
}

// newApp 組裝一份伺服器（還沒啟動牌桌）。
func newApp(t *testing.T) *App {
	t.Helper()
	a, err := New(t.Context(), config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: 40 * time.Second,
		GMToken: []byte(gmKey),
	}, slog.New(slog.DiscardHandler), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// newRigWrapped 同 newRig，公開埠的處理器先經過 wrap（nil 表示不包）。
func newRigWrapped(t *testing.T, wrap func(http.Handler) http.Handler) *rig {
	t.Helper()
	a := newApp(t)
	a.Start(t.Context())
	r := newRigFor(t, a, wrap)
	r.stop = func() error { return a.Shutdown(context.Background()) }
	return r
}

// newRigFor 讓玩家經記憶體網路連到 a 的公開處理器（掛在前綴底下）；關機由呼叫端設 r.stop。
func newRigFor(t *testing.T, a *App, wrap func(http.Handler) http.Handler) *rig {
	t.Helper()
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
	if err := r.stop(); err != nil {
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

// gm 從 GM 埠的處理器打 GM 端點（帶權杖），回傳狀態碼與本文。
func (r *rig) gm(method, path, body string) (int, string) {
	r.t.Helper()
	req := httptest.NewRequestWithContext(r.t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+gmKey)
	w := httptest.NewRecorder()
	r.app.gm.Handler.ServeHTTP(w, req)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// adjust 從 GM 埠記一筆 GM 調整，要求生效、調整後餘額是 want。
func (r *rig) adjust(key, player string, amount, want int64) {
	r.t.Helper()
	body := fmt.Sprintf(`{"key":%q,"player":%q,"amount":%d,"note":"整合測試"}`, key, player, amount)
	code, got := r.gm(http.MethodPost, "/internal/gm/v1/adjust", body)
	if code != http.StatusOK || got != fmt.Sprintf(`{"result":"applied","balance":%d}`, want) {
		r.t.Fatalf("GM 調整 %s：得到 %d %s，應生效、餘額 %d", key, code, got, want)
	}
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
	ws, _, err := websocket.Dial(r.t.Context(), strings.Replace(r.srv.URL, "http", "ws", 1)+prefix+"/"+l.GetWsUrl(), //nolint:bodyclose // 由 websocket 套件管理
		&websocket.DialOptions{HTTPClient: r.srv.Client()})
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

// GM 調整之後玩家看得到新餘額（protocol.md §8，第一版不推送）：在座時，下一筆被接受的注與那局的個人結算帶調整後的餘額；
// 重新整理（同一張憑證重連）時，快照的餘額也是調整後的。公開埠打不到 GM 端點。
func TestAdjustShowsOnReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		if got := r.get(prefix + "/internal/gm/v1/balance?player=x"); got != http.StatusNotFound {
			t.Fatalf("公開埠打到了 GM 端點：%d", got)
		}
		l := r.login("阿華")
		c := r.dial(l)
		if s := wait(c, (*pb.ServerMessage).GetTableSnapshot); s.GetBalance() != 10000 {
			t.Fatalf("快照：%v", s)
		}
		player := l.GetPlayerId()
		r.adjust("l3-credit", player, 2500, 12500)

		opened := wait(c, (*pb.ServerMessage).GetRoundOpened)
		c.bet(opened.GetRoundId(), pb.Area_AREA_BANKER, 100)
		if acc := wait(c, (*pb.ServerMessage).GetBetAccepted); acc.GetBalance() != 12400 {
			t.Fatalf("補發後的下一筆注：回執的餘額 %d，應為 12400", acc.GetBalance())
		}
		mine := wait(c, (*pb.ServerMessage).GetMyResult)
		seed := prf.Seed(mine.GetSeed())
		st, err := sim.Settle(rules.AreaBanker, 100, sim.Resolve(sim.Deal(&seed)).Outcome)
		if err != nil {
			t.Fatal(err)
		}
		if want := 12400 + st.Return(); int64(mine.GetBalance()) != want {
			t.Fatalf("那局的個人結算：餘額 %d，應為 %d", mine.GetBalance(), want)
		}

		after := int64(mine.GetBalance()) - 400
		r.adjust("l3-debit", player, -400, after)
		_ = c.ws.CloseNow()
		c = r.dial(l)
		if s := wait(c, (*pb.ServerMessage).GetTableSnapshot); int64(s.GetBalance()) != after {
			t.Fatalf("扣回後重連：快照的餘額 %d，應為 %d", s.GetBalance(), after)
		}
		if code, got := r.gm(http.MethodGet, "/internal/gm/v1/balance?player="+player, ""); code != http.StatusOK || got != fmt.Sprintf(`{"balance":%d}`, after) {
			t.Fatalf("GM 查餘額：%d %s", code, got)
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
