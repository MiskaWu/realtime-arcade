//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"log/slog"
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

// rig 在 synctest bubble 內起完整伺服器，掛在前綴底下。
type rig struct {
	t    *testing.T
	app  *App
	srv  *httptest.Server
	down bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	a, err := New(t.Context(), config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: 40 * time.Second,
	}, slog.New(slog.DiscardHandler), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	a.Start(t.Context())
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, a.Handler()))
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

func (r *rig) dial(l *pb.GuestLoginResponse) *client {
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
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: l.GetAccessToken()}}})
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
