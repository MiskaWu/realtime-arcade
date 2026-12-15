//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

const title = "neon-orchard"

// l3Secret 是整合測試的登入密鑰；三款遊戲在部署時共用同一把，所以別款簽的憑證簽章驗得過。
const l3Secret = "l3-integration-secret-0123456789abcdef"

// signAs 用 l3Secret 簽一張發行者是 iss、用途是 kind 的憑證，模擬別款遊戲的伺服器簽的；kind 空字串是不寫用途（改用 platform/session 之前的格式）。
func signAs(iss, kind string) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	knd := ""
	if kind != "" {
		knd = fmt.Sprintf(`"knd":%q,`, kind)
	}
	body := fmt.Sprintf(`{%s"sub":%q,"iss":%q,"exp":%d}`, knd, ids.UUID(), iss, time.Now().Add(time.Hour).Unix())
	p := h + "." + base64.RawURLEncoding.EncodeToString([]byte(body))
	m := hmac.New(sha256.New, []byte(l3Secret))
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

type server struct {
	app  *App
	base string // 服務根（含前綴）
}

// looseConn 是 L3 的每來源連線上限：所有用戶端都從同一個位址連，放寬到不會擋（P-01 的測試另外收緊，見 TestSourceLimitWithLiveConnections）。
var looseConn = config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}

// l3Config 是 L3 的伺服器設定。
func l3Config() config.Config {
	return config.Config{JWTSecret: []byte(l3Secret), GuestPerMin: 1000, ShutdownTimeout: 5 * time.Second, Conn: looseConn}
}

// start 起完整的伺服器，掛在 /slots/ 前綴底下（和部署時剝掉前綴再轉來的反向代理相同）。
func start(t *testing.T) *server {
	t.Helper()
	return startWith(t, l3Config(), nil)
}

// startWith 同 start，設定用 cfg；wrap 非 nil 時公開埠的處理器先經過它。
func startWith(t *testing.T, cfg config.Config, wrap func(http.Handler) http.Handler, opts ...Option) *server {
	t.Helper()
	a, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler = a.Handler()
	if wrap != nil {
		h = wrap(h)
	}
	mux := http.NewServeMux()
	mux.Handle("/slots/", http.StripPrefix("/slots", h))
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		srv.Close()
	})
	return &server{app: a, base: srv.URL + "/slots"}
}

func (s *server) login(t *testing.T) string {
	t.Helper()
	return s.guest(t).GetAccessToken()
}

// guest 以訪客登入，回傳整個回應。
func (s *server) guest(t *testing.T) *pb.GuestLoginResponse {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.base+"/v1/auth/guest", bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	var out pb.GuestLoginResponse
	if err != nil || res.StatusCode != http.StatusOK || proto.Unmarshal(b, &out) != nil {
		t.Fatalf("登入 %d %v", res.StatusCode, err)
	}
	return &out
}

type client struct {
	t       *testing.T
	ws      *websocket.Conn
	welcome *pb.Welcome
	commit  string
}

func (s *server) dial(t *testing.T) *client {
	t.Helper()
	ws, res, err := websocket.Dial(t.Context(), strings.Replace(s.base, "http", "ws", 1)+"/v1/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return &client{t: t, ws: ws}
}

// enter 登入後的進場：Hello、必要時啟用種子。
func (s *server) enter(t *testing.T, tok, presented string) *client {
	t.Helper()
	c := s.dial(t)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: tok, TitleId: title, LastPresentedRoundId: presented}}})
	c.welcome = c.recv().GetWelcome()
	if c.welcome == nil {
		t.Fatal("沒有收到 Welcome")
	}
	if a := c.welcome.GetSeeds().GetActive(); a != nil {
		c.commit = a.GetCommit()
		return c
	}
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: "l3", ExpectedCommit: c.welcome.GetSeeds().GetPending().GetCommit()}}})
	c.commit = c.recv().GetSeedActivated().GetSeeds().GetActive().GetCommit()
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

func (c *client) recv() *pb.ServerMessage {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 5*time.Second)
	defer cancel()
	_, b, err := c.ws.Read(ctx)
	var m pb.ServerMessage
	if err != nil || proto.Unmarshal(b, &m) != nil {
		c.t.Fatalf("讀訊息：%v", err)
	}
	return &m
}

// closed 等伺服器關線，回傳關線碼。
func (c *client) closed() websocket.StatusCode {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 10*time.Second)
	defer cancel()
	for {
		if _, _, err := c.ws.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func (c *client) spin(id string, lineBet int64) *pb.ServerMessage {
	c.t.Helper()
	c.send(spinMsg(id, lineBet, c.commit))
	return c.recv()
}

// ack 送確認，等伺服器處理完才回來：同一條連線的訊息照順序處理，Ping 的回覆到了，前面的確認就處理過了。
// 只送不等的話，接著開的新連線會頂掉這一條，還沒讀到的確認跟著丟掉（lessons L-506）。伺服器不主動推訊息，下一則一定是 Pong。
func (c *client) ack(id string) {
	c.t.Helper()
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ack{Ack: &pb.Ack{RoundId: id}}})
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
	if c.recv().GetPong() == nil {
		c.t.Fatal("送確認之後的 Ping 沒有收到 Pong")
	}
}

func (c *client) history() []*pb.HistoryEntry {
	c.t.Helper()
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_History{History: &pb.History{Limit: 50}}})
	return c.recv().GetHistoryPage().GetEntries()
}

func spinMsg(id string, lineBet int64, commit string) *pb.ClientMessage {
	return &pb.ClientMessage{Payload: &pb.ClientMessage_Spin{Spin: &pb.Spin{RoundId: id, TitleId: title, LineBet: lineBet, ExpectedCommit: commit}}}
}

// 一位玩家從登入到轉一局：餘額、總押注、盤面與紀錄前後一致。
func TestPlayOneRound(t *testing.T) {
	s := start(t)
	c := s.enter(t, s.login(t), "")
	if w := c.welcome; w.GetBalance() != 5000 || w.GetBetUnits() != 10 || w.GetEffective().GetRtp() != "24/25" || len(w.GetLineBetOptions()) != 4 {
		t.Fatalf("Welcome %v", w)
	}
	id := ids.UUID()
	r := c.spin(id, 5).GetSpinResult().GetRound()
	if r.GetRoundId() != id || r.GetTotalBet() != 50 || len(r.GetWindow()) != 15 || len(r.GetStops()) != 5 ||
		r.GetBalanceBefore() != 5000 || r.GetBalanceAfter() != 5000-50+r.GetTotalWin() || r.GetCommit() != c.commit || r.GetLineBet() != 5 {
		t.Fatalf("結果 %v", r)
	}
	var sum int64
	for _, w := range r.GetWins() {
		sum += w.GetAmount()
	}
	if sum != r.GetTotalWin() {
		t.Fatalf("各線加總 %d，總贏分 %d", sum, r.GetTotalWin())
	}
	c.ack(id)
	h := c.history()
	if len(h) != 1 || !h[0].GetAcked() || !proto.Equal(h[0].GetRound(), r) || h[0].GetServerSeed() != "" {
		t.Fatalf("紀錄 %v", h)
	}
}

// 憲法第 3 條：經真實連線重送、斷線重連後再送，同一局號只結算一次。
func TestRetriedSpinSettlesOnce(t *testing.T) {
	s := start(t)
	tok := s.login(t)
	id := ids.UUID()
	c := s.enter(t, tok, "")
	c.send(spinMsg(id, 10, c.commit)) // 送出就斷線，不等結果
	for s.app.stores[title].Entries() == nil || len(s.app.stores[title].Entries()) < 2 {
		time.Sleep(time.Millisecond)
	}
	_ = c.ws.CloseNow()

	d := s.enter(t, tok, "")
	first := d.welcome.GetUnacked()
	if first.GetRoundId() != id || d.welcome.GetBalance() != first.GetBalanceAfter() {
		t.Fatalf("重連後要帶回未確認的局：%v", d.welcome)
	}
	for range 5 {
		if r := d.spin(id, 10).GetSpinResult().GetRound(); !proto.Equal(r, first) {
			t.Fatalf("重送拿到 %v，原本 %v", r, first)
		}
	}
	if got := d.spin(ids.UUID(), 10).GetRejected(); got.GetCode() != pb.RejectCode_REJECT_CODE_UNSEEN_RESULTS || !proto.Equal(got.GetUnseen(), first) {
		t.Fatalf("沒確認就開新局：%v", got)
	}
	_ = d.ws.CloseNow()

	e := s.enter(t, tok, id) // 已呈現過：Hello 帶局號就算確認
	if e.welcome.GetUnacked() != nil || len(e.history()) != 1 || e.welcome.GetBalance() != first.GetBalanceAfter() {
		t.Fatalf("重新整理之後：%v", e.welcome)
	}
}

// 憲法第 1 條：偽造、超限、格式錯的請求全數被拒，積分不變，別的玩家照玩。
func TestMaliciousRequestsAreRejectedWithoutSideEffects(t *testing.T) {
	s := start(t)
	tok := s.login(t)
	other := s.enter(t, s.login(t), "")
	c := s.enter(t, tok, "")
	good := ids.UUID()
	for name, m := range map[string]*pb.ClientMessage{
		"線注 0":      spinMsg(good, 0, c.commit),
		"線注負數":      spinMsg(good, -10, c.commit),
		"線注不在選項":    spinMsg(good, 1000, c.commit),
		"線注溢位":      spinMsg(good, 1<<62, c.commit),
		"局號不是 UUID": spinMsg("x", 1, c.commit),
		"承諾不是十六進位":  spinMsg(good, 1, "zz"),
		"承諾是別人的":    spinMsg(good, 1, other.commit),
		"別的款式":      {Payload: &pb.ClientMessage_Spin{Spin: &pb.Spin{RoundId: good, TitleId: "other", LineBet: 1, ExpectedCommit: c.commit}}},
		"玩家種子太長":    {Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: strings.Repeat("a", 65), ExpectedCommit: c.commit}}},
		"紀錄筆數過大":    {Payload: &pb.ClientMessage_History{History: &pb.History{Limit: 1 << 30}}},
	} {
		c.send(m)
		if rej := c.recv().GetRejected(); rej == nil {
			t.Errorf("%s：沒有被拒", name)
		}
	}
	c.ack(ids.UUID()) // 不存在的局：忽略
	if h := c.history(); len(h) != 0 {
		t.Fatalf("被拒的請求留下 %d 局", len(h))
	}
	for name, tc := range map[string]struct {
		typ  websocket.MessageType
		data []byte
		code websocket.StatusCode
	}{
		"亂碼":   {websocket.MessageBinary, []byte{0xff, 0xff, 0xff}, wsconn.CloseInvalid},
		"空訊息":  {websocket.MessageBinary, nil, wsconn.CloseInvalid},
		"文字訊息": {websocket.MessageText, []byte("hi"), wsconn.CloseInvalid},
		"太大":   {websocket.MessageBinary, make([]byte, wsconn.ReadLimit+1), websocket.StatusMessageTooBig},
	} {
		bad := s.enter(t, tok, "")
		if err := bad.ws.Write(t.Context(), tc.typ, tc.data); err != nil {
			t.Fatal(err)
		}
		if got := bad.closed(); got != tc.code {
			t.Errorf("%s：關線碼 %d，要 %d", name, got, tc.code)
		}
	}
	flood := s.enter(t, tok, "")
	go func() {
		ping, _ := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
		for {
			if flood.ws.Write(context.Background(), websocket.MessageBinary, ping) != nil {
				return
			}
		}
	}()
	if got := flood.closed(); got != wsconn.CloseRateLimited {
		t.Errorf("洪水：關線碼 %d", got)
	}
	if w := s.enter(t, tok, "").welcome; w.GetBalance() != 5000 || w.GetUnacked() != nil {
		t.Fatalf("積分變了：%v", w)
	}
	if other.spin(ids.UUID(), 1).GetSpinResult() == nil {
		t.Fatal("別的玩家受影響")
	}
}

func TestHelloIsRequiredAndVerified(t *testing.T) {
	s := start(t)
	tok := s.login(t)
	hello := func(v uint32, tok, title string) *pb.ClientMessage {
		return &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: v, AccessToken: tok, TitleId: title}}}
	}
	for name, tc := range map[string]struct {
		m    *pb.ClientMessage
		code websocket.StatusCode
	}{
		"第一則不是 Hello": {spinMsg(ids.UUID(), 1, strings.Repeat("0", 64)), wsconn.CloseInvalid},
		"憑證錯":         {hello(1, tok+"x", title), wsconn.CloseUnauthenticated},
		"沒有憑證":        {hello(1, "", title), wsconn.CloseUnauthenticated},
		"版本不同":        {hello(2, tok, title), wsconn.CloseVersion},
		"沒有這一款":       {hello(1, tok, "other"), wsconn.CloseTitle},
		"搶記憶體簽的憑證":    {hello(1, signAs("memoryrush", session.KindAccess), title), wsconn.CloseUnauthenticated},
		"百家樂簽的憑證":     {hello(1, signAs("baccarat", session.KindAccess), title), wsconn.CloseUnauthenticated},
		"用途不是登入的憑證":   {hello(1, signAs("slots", "room"), title), wsconn.CloseUnauthenticated},
		"沒寫用途的舊格式憑證":  {hello(1, signAs("slots", ""), title), wsconn.CloseUnauthenticated},
	} {
		c := s.dial(t)
		c.send(tc.m)
		if got := c.closed(); got != tc.code {
			t.Errorf("%s：關線碼 %d，要 %d", name, got, tc.code)
		}
	}
	// 對照：同樣的簽法、發行者寫 slots、用途寫 access 就進得去，上面四格被拒才確定是因為發行者或用途。
	if s.enter(t, signAs("slots", session.KindAccess), "").welcome == nil {
		t.Fatal("對照組進不去")
	}
	if got := s.dial(t).closed(); got != wsconn.CloseUnauthenticated && got != -1 {
		t.Errorf("一直不送 Hello：關線碼 %d", got)
	}
}

// 同一玩家同時只有一條連線：新的進來，舊的以 SESSION_REPLACED 關閉，玩家看得到舊分頁已結算的局。
func TestSessionReplaced(t *testing.T) {
	s := start(t)
	tok := s.login(t)
	old := s.enter(t, tok, "")
	r := old.spin(ids.UUID(), 1).GetSpinResult().GetRound()
	fresh := s.enter(t, tok, "")
	if got := old.closed(); got != wsconn.CloseReplaced {
		t.Fatalf("舊連線的關線碼 %d", got)
	}
	if !proto.Equal(fresh.welcome.GetUnacked(), r) {
		t.Fatalf("新分頁要看到舊分頁的局：%v", fresh.welcome)
	}
	fresh.ack(r.GetRoundId())
	if fresh.spin(ids.UUID(), 1).GetSpinResult() == nil {
		t.Fatal("新連線不能玩")
	}
}

// slowAck 讓確認多花一段時間才寫進去（慢的 CI 機器上，讀到確認到寫完之間比本機長）。
type slowAck struct {
	wsconn.Game
	d time.Duration
}

func (g slowAck) Ack(ctx context.Context, player, roundID string) (bool, error) {
	time.Sleep(g.d)
	return g.Game.Ack(context.WithoutCancel(ctx), player, roundID) //nolint:wrapcheck // 測試替身照原樣轉交
}

// lessons L-506：測試的 ack 要等伺服器處理完才回來。只送不等的話，接著開的新連線（頂掉這一條）的 Welcome
// 還帶著那一局；第五款的 TestHiveWelcomeBeforeOldSpinSettles 在 CI 上就是這樣失敗的。確認慢 200 毫秒讓先後固定下來。
func TestAckWaitsForServer(t *testing.T) {
	slow := func(a *App) {
		a.wrapGame = func(_ string, g wsconn.Game) wsconn.Game { return slowAck{Game: g, d: 200 * time.Millisecond} }
	}
	s := startWith(t, l3Config(), nil, slow)
	tok := s.login(t)
	c := s.enter(t, tok, "")
	id := c.spin(ids.UUID(), 1).GetSpinResult().GetRound().GetRoundId()
	c.ack(id)
	if u := s.enter(t, tok, "").welcome.GetUnacked(); u != nil {
		t.Fatalf("ack 回來之後開的新連線還看到未確認的局 %s", u.GetRoundId())
	}
}

// 排空時新局收到維護中、積分不變；關機會關掉全部連線，之後的連線被拒。
func TestShutdown(t *testing.T) {
	s := start(t)
	c := s.enter(t, s.login(t), "")
	for _, svc := range s.app.services {
		svc.Close()
	}
	if got := c.spin(ids.UUID(), 1).GetRejected(); got.GetCode() != pb.RejectCode_REJECT_CODE_TITLE_UNAVAILABLE || got.GetBalance() != 5000 {
		t.Fatalf("排空中下注：%v", got)
	}
	done := make(chan error, 1)
	go func() { done <- s.app.Shutdown(context.Background()) }()
	if got := c.closed(); got != websocket.StatusGoingAway {
		t.Fatalf("關機的關線碼 %d", got)
	}
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ws, res, err := websocket.Dial(t.Context(), strings.Replace(s.base, "http", "ws", 1)+"/v1/ws", nil)
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err == nil {
		_ = ws.CloseNow()
		t.Fatal("關機之後還連得上")
	}
	if res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("關機之後的連線：%v", res)
	}
}

// 訪客登入簽的是 platform/session 的登入憑證：簽發者 slots、用途 access，玩家 id 與到期時間和回應一致（ADR-0003）。
func TestGuestLoginSignsPlatformSession(t *testing.T) {
	s := start(t)
	res := s.guest(t)
	v, err := session.New("slots", []byte(l3Secret))
	if err != nil {
		t.Fatal(err)
	}
	var c session.Claims
	if err := v.Verify(res.GetAccessToken(), session.KindAccess, time.Now(), &c); err != nil {
		t.Fatalf("platform/session 驗不過登入憑證：%v", err)
	}
	if c.Sub != res.GetPlayerId() || c.Exp != res.GetExpiresAt() {
		t.Errorf("憑證的玩家 %q、到期 %d；回應是 %q、%d", c.Sub, c.Exp, res.GetPlayerId(), res.GetExpiresAt())
	}
	if got := time.Duration(c.Exp-c.Iat) * time.Second; got != session.AccessTTL {
		t.Errorf("效期 %s，要 %s", got, session.AccessTTL)
	}
	// 別款遊戲用同一把密鑰也驗不過老虎機的憑證。
	other, err := session.New("baccarat", []byte(l3Secret))
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Verify(res.GetAccessToken(), session.KindAccess, time.Now(), &c); err == nil {
		t.Error("百家樂的簽發器驗得過老虎機的憑證")
	}
}
