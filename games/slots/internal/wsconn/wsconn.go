// Package wsconn 是老虎機的 WebSocket 連線（docs/spec/game-rules.md §7、§11）：有界讀取、限流、閒置與寫入逾時，
// 同一玩家同時只有一條。一條連線一個 goroutine 依序處理請求，所以回覆的順序就是請求的順序。
// 待遷移：platform/wsconn 交付後，傳輸的部分（serve 以外）改用它。
package wsconn

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// ProtocolVersion 是協定語意版本（proto/slots/v1）。
const ProtocolVersion = 1

// 連線參數。
const (
	ReadLimit     = 1024
	WriteTimeout  = 2 * time.Second
	HelloTimeout  = 3 * time.Second
	IdleTimeout   = 15 * time.Second // 用戶端每 5 秒送一次 Ping
	SettleTimeout = 2 * time.Second  // 一次請求的處理上限
	RatePerSecond = 10
	RateBurst     = 20
)

// MaxServerMessage 是伺服器送給用戶端的單則訊息上限：最大的局放滿一頁紀錄（History 的上限筆數）也不超過它（TestMaxMessageSizes）。
// 用戶端（演練 bot、壓力 bot）的讀取上限照它設，不用連線函式庫的預設值（32 KiB，第三款的紀錄頁就超過；lessons L-1600）。
const MaxServerMessage = 1 << 20

// 關線碼。
const (
	CloseUnauthenticated websocket.StatusCode = 4001
	CloseInvalid         websocket.StatusCode = 4003
	CloseVersion         websocket.StatusCode = 4004
	CloseTitle           websocket.StatusCode = 4005
	CloseRateLimited     websocket.StatusCode = 4006
	CloseReplaced        websocket.StatusCode = 4008 // SESSION_REPLACED：在別處開了新連線，用戶端不得自動重連
)

// Game 是一款老虎機的結算（settle.Service）。
type Game interface {
	Open(ctx context.Context, player string) (settle.State, error)
	Spin(ctx context.Context, player string, req settle.SpinRequest) (settle.Round, error)
	Ack(ctx context.Context, player, roundID string) (bool, error)
	Activate(ctx context.Context, player, clientSeed string, commit [32]byte) (settle.Account, error)
	History(ctx context.Context, player string, limit int) ([]settle.HistoryRow, error)
	Info() settle.Info
}

// Verifier 驗證登入憑證，回傳玩家 id。
type Verifier interface {
	Verify(token string, now time.Time) (string, error)
}

// Config 是連線需要的東西。
type Config struct {
	Games    map[string]Game // 款式 id → 結算
	Verifier Verifier
	Clock    clock.Clock
	Logger   *slog.Logger
	Origins  []string // Origin 白名單；空 = 只允許同源
}

// Hub 記住每個（玩家、款式）目前的連線。
type Hub struct {
	cfg Config

	mu     sync.Mutex
	active map[key]*conn
	wg     sync.WaitGroup
	closed bool
}

type key struct{ player, title string }

type conn struct {
	ws     *websocket.Conn
	cancel context.CancelFunc
	game   Game
	key    key
	logger *slog.Logger

	// turn 是處理請求的權利：進場時從登錄到讀完狀態、之後每處理一則請求都拿著。被頂掉時，頂掉它的連線先立 retired、
	// 再等拿到 turn 才讀狀態：已經拿著 turn 的那一則做完才換手，之後才拿到 turn 的一律丟掉（game-rules §7「換連線的順序」）。
	// retired 不放在 turn 裡：放在裡面時，舊連線做完手上那一則可能搶在新連線之前再拿到 turn，處理排在後面的請求。
	turn    sync.Mutex
	retired atomic.Bool

	tokens float64 // tokens、last 由 turn 保護
	last   time.Time
}

// New 建立 Hub。
func New(cfg Config) *Hub { return &Hub{cfg: cfg, active: map[key]*conn{}} }

// Count 是目前的連線數。
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.active)
}

// Shutdown 關閉全部連線並等它們結束；之後的連線一律拒絕。
func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	h.closed = true
	conns := make([]*conn, 0, len(h.active))
	for _, c := range h.active {
		conns = append(conns, c)
	}
	h.mu.Unlock()
	for _, c := range conns {
		go c.close(websocket.StatusGoingAway, "SHUTTING_DOWN")
	}
	done := make(chan struct{})
	go func() { h.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		for _, c := range conns {
			c.cancel()
		}
		return ctx.Err() //nolint:wrapcheck // 直接回報期限
	}
}

// enter 登錄連線；同一（玩家、款式）的舊連線以 SESSION_REPLACED 關閉。呼叫端拿著 c.turn。
// 換連線的順序（game-rules §7）：舊連線手上那一則處理完、退場（之後讀到的不處理），enter 才回來、新連線才讀狀態。
func (h *Hub) enter(c *conn) {
	h.mu.Lock()
	old := h.active[c.key]
	h.active[c.key] = c
	h.mu.Unlock()
	if old != nil {
		old.replace()
	}
}

// replace 讓這條連線退場、以 SESSION_REPLACED 關閉：先立 retired（之後才拿到 turn 的請求一律丟掉），等拿到 turn
// （手上那一則處理完）才送關線框，所以那一則不會被關線取消。等待的上限是那一則的處理上限（SettleTimeout）：
// 處理時的 context 帶著它，結算照 context 結束。
func (c *conn) replace() {
	c.retired.Store(true)
	c.turn.Lock()
	defer c.turn.Unlock()
	go c.close(CloseReplaced, "SESSION_REPLACED")
}

func (h *Hub) leave(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[c.key] == c {
		delete(h.active, c.key)
	}
}

// close 送出關線框，再讓這條連線的 goroutine 結束。
func (c *conn) close(code websocket.StatusCode, reason string) {
	_ = c.ws.Close(code, reason)
	c.cancel()
}

// ServeHTTP 處理 GET /v1/ws。
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.cfg.Origins})
	if err != nil {
		return // Accept 已寫出錯誤回應
	}
	ws.SetReadLimit(ReadLimit)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	defer func() { _ = ws.CloseNow() }()
	c := &conn{ws: ws, cancel: cancel, tokens: RateBurst, last: h.cfg.Clock.Now()}
	if h.hello(ctx, c) {
		defer h.leave(c)
		h.loop(ctx, c)
	}
}

// hello 等第一則訊息、驗憑證、送 Welcome。
func (h *Hub) hello(ctx context.Context, c *conn) bool {
	m, ok := c.read(ctx, HelloTimeout)
	if !ok {
		c.close(CloseUnauthenticated, "HELLO_TIMEOUT")
		return false
	}
	hello := m.GetHello()
	if hello == nil {
		c.close(CloseInvalid, "INVALID_REQUEST")
		return false
	}
	if hello.GetProtocolVersion() != ProtocolVersion {
		c.close(CloseVersion, "UNSUPPORTED_VERSION")
		return false
	}
	player, err := h.cfg.Verifier.Verify(hello.GetAccessToken(), h.cfg.Clock.Now())
	if err != nil {
		c.close(CloseUnauthenticated, "UNAUTHENTICATED")
		return false
	}
	game, ok := h.cfg.Games[hello.GetTitleId()]
	if !ok {
		c.close(CloseTitle, "TITLE_UNAVAILABLE")
		return false
	}
	// 握手完成（game-rules §16，platform/sourcelimit）：歸還未完成握手的名額、把來源算進來源數。這條連線在驗憑證的同時
	// 被擠掉，或這時完成握手的來源數已滿，就回錯誤；底層連線已經被關掉，照斷線收尾：不進場、不頂掉同（玩家、款式）的舊連線。
	if sourcelimit.FromContext(ctx).Established() != nil {
		return false
	}
	c.game, c.key = game, key{player, hello.GetTitleId()}
	c.logger = h.cfg.Logger.With("player", player, "title", hello.GetTitleId())
	// 從登錄到讀完狀態拿著 turn：這之間又被頂掉時，頂掉它的連線等這裡（連同這裡等的前一條）做完才讀狀態。
	c.turn.Lock()
	h.enter(c)
	st, err := open(ctx, game, player, hello.GetLastPresentedRoundId())
	c.turn.Unlock()
	if err != nil {
		c.logger.ErrorContext(ctx, "進場失敗", "err", err)
		h.leave(c)
		c.close(websocket.StatusInternalError, "UNAVAILABLE")
		return false
	}
	if !c.send(ctx, &pb.ServerMessage{Payload: &pb.ServerMessage_Welcome{Welcome: welcome(st, game.Info())}}) {
		h.leave(c)
		return false
	}
	return true
}

// open 讀 Welcome 要的狀態；最後一個已呈現的局號就是未確認的那一局時，等於補送 Ack。
func open(ctx context.Context, game Game, player, presented string) (settle.State, error) {
	ctx, cancel := context.WithTimeout(ctx, SettleTimeout)
	defer cancel()
	st, err := game.Open(ctx, player)
	if err == nil && st.Unacked != nil && st.Unacked.ID == presented {
		if _, err = game.Ack(ctx, player, st.Unacked.ID); err == nil {
			st, err = game.Open(ctx, player)
		}
	}
	return st, err //nolint:wrapcheck // 呼叫端記日誌、對外只說 UNAVAILABLE
}

func (h *Hub) loop(ctx context.Context, c *conn) {
	for {
		m, ok := c.read(ctx, IdleTimeout)
		if !ok {
			c.close(websocket.StatusGoingAway, "IDLE")
			return
		}
		reply, code, reason := h.step(ctx, c, m)
		if code != 0 {
			c.close(code, reason)
			return
		}
		if reply != nil && !c.send(ctx, reply) {
			return
		}
	}
}

// step 拿著 turn 處理讀到的一則訊息，回傳要送的回覆；code 非 0 時改用它與 reason 關線。
// 被頂掉之後讀到的一律丟掉、不回覆：新連線已經讀過狀態，這時再結算或換種子，結果就落在新連線的 Welcome 之後
// （game-rules §7「換連線的順序」；#284）。關線框由頂掉它的連線送。
func (h *Hub) step(ctx context.Context, c *conn, m *pb.ClientMessage) (*pb.ServerMessage, websocket.StatusCode, string) {
	c.turn.Lock()
	defer c.turn.Unlock()
	switch {
	case c.retired.Load():
		return nil, 0, ""
	case !c.allow(h.cfg.Clock.Now()):
		return nil, CloseRateLimited, "RATE_LIMITED"
	case m == nil:
		return nil, CloseInvalid, "INVALID_REQUEST"
	}
	reply, ok := h.handle(ctx, c, m)
	if !ok {
		return nil, CloseInvalid, "INVALID_REQUEST"
	}
	return reply, 0, ""
}

// handle 處理一則訊息；回傳 (nil, true) 代表沒有回應，false 代表不合協定。
func (h *Hub) handle(ctx context.Context, c *conn, m *pb.ClientMessage) (*pb.ServerMessage, bool) {
	ctx, cancel := context.WithTimeout(ctx, SettleTimeout)
	defer cancel()
	switch p := m.GetPayload().(type) {
	case *pb.ClientMessage_Spin:
		return c.spin(ctx, p.Spin), true
	case *pb.ClientMessage_Ack:
		if _, err := c.game.Ack(ctx, c.key.player, p.Ack.GetRoundId()); err != nil {
			c.logger.ErrorContext(ctx, "確認失敗", "err", err) // 用戶端會在下一次 Hello 或 UNSEEN_RESULTS 補送
		}
		return nil, true
	case *pb.ClientMessage_ActivateSeed:
		return c.activate(ctx, p.ActivateSeed), true
	case *pb.ClientMessage_History:
		return c.history(ctx, p.History), true
	case *pb.ClientMessage_Ping:
		return &pb.ServerMessage{Payload: &pb.ServerMessage_Pong{Pong: &pb.Pong{ClientTimeMs: p.Ping.GetClientTimeMs()}}}, true
	default: // 重複的 Hello、未知的 oneof 成員
		return nil, false
	}
}

func (c *conn) spin(ctx context.Context, req *pb.Spin) *pb.ServerMessage {
	commit, ok := parseHash(req.GetExpectedCommit())
	if !ok {
		return c.reject(ctx, req.GetRoundId(), &settle.Rejection{Code: settle.InvalidRequest})
	}
	r, err := c.game.Spin(ctx, c.key.player, settle.SpinRequest{
		RoundID: req.GetRoundId(), Title: req.GetTitleId(), LineBet: req.GetLineBet(), Commit: commit,
	})
	if err != nil {
		return c.reject(ctx, req.GetRoundId(), err)
	}
	return &pb.ServerMessage{Payload: &pb.ServerMessage_SpinResult{SpinResult: &pb.SpinResult{Round: round(&r)}}}
}

func (c *conn) activate(ctx context.Context, req *pb.ActivateSeed) *pb.ServerMessage {
	commit, ok := parseHash(req.GetExpectedCommit())
	if !ok {
		return c.reject(ctx, "", &settle.Rejection{Code: settle.InvalidRequest})
	}
	acc, err := c.game.Activate(ctx, c.key.player, req.GetClientSeed(), commit)
	if err != nil {
		return c.reject(ctx, "", err)
	}
	out := &pb.SeedActivated{Seeds: seeds(&acc), Effective: version(c.game.Info().Effective)}
	if acc.Revealed != nil {
		out.RevealedServerSeed = hexOf(*acc.Revealed)
	}
	return &pb.ServerMessage{Payload: &pb.ServerMessage_SeedActivated{SeedActivated: out}}
}

func (c *conn) history(ctx context.Context, req *pb.History) *pb.ServerMessage {
	rows, err := c.game.History(ctx, c.key.player, int(req.GetLimit()))
	if err != nil {
		return c.reject(ctx, "", err)
	}
	page := &pb.HistoryPage{Entries: make([]*pb.HistoryEntry, len(rows))}
	for i := range rows {
		e := &pb.HistoryEntry{Round: round(&rows[i].Round), Acked: rows[i].Acked}
		if rows[i].Seed != nil {
			e.ServerSeed = hexOf(*rows[i].Seed)
		}
		page.Entries[i] = e
	}
	return &pb.ServerMessage{Payload: &pb.ServerMessage_HistoryPage{HistoryPage: page}}
}

// reject 把錯誤變成 Rejected；不是 *settle.Rejection 的錯誤記進日誌，對外只說 UNAVAILABLE。
func (c *conn) reject(ctx context.Context, roundID string, err error) *pb.ServerMessage {
	var rej *settle.Rejection
	if !errors.As(err, &rej) {
		c.logger.ErrorContext(ctx, "處理請求失敗", "err", err)
		rej = &settle.Rejection{Code: settle.Unavailable}
	}
	out := &pb.Rejected{RoundId: roundID, Code: codes[rej.Code], RetryAfterMs: rej.RetryAfter.Milliseconds()}
	if rej.Account != nil {
		out.Balance, out.Seeds, out.Effective = rej.Account.Balance, seeds(rej.Account), version(c.game.Info().Effective)
	}
	if rej.Round != nil {
		out.Unseen = round(rej.Round)
	}
	return &pb.ServerMessage{Payload: &pb.ServerMessage_Rejected{Rejected: out}}
}

// read 讀一則訊息。連線斷了或逾時回 (nil, false)；收到但解不開回 (nil, true)。
func (c *conn) read(ctx context.Context, timeout time.Duration) (*pb.ClientMessage, bool) {
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	typ, b, err := c.ws.Read(rctx)
	if err != nil {
		return nil, false
	}
	return Decode(typ, b), true
}

// Decode 解一則用戶端訊息；不是 binary、解不開或沒有內容時回 nil。
func Decode(typ websocket.MessageType, b []byte) *pb.ClientMessage {
	var m pb.ClientMessage
	if typ != websocket.MessageBinary || proto.Unmarshal(b, &m) != nil || m.GetPayload() == nil {
		return nil
	}
	return &m
}

// allow 是每條連線的權杖桶。
func (c *conn) allow(now time.Time) bool {
	c.tokens = min(RateBurst, c.tokens+now.Sub(c.last).Seconds()*RatePerSecond)
	c.last = now
	if c.tokens < 1 {
		return false
	}
	c.tokens--
	return true
}

func (c *conn) send(ctx context.Context, m *pb.ServerMessage) bool {
	b, err := proto.Marshal(m)
	if err != nil {
		c.logger.ErrorContext(ctx, "編碼訊息失敗", "err", err)
		return false
	}
	wctx, cancel := context.WithTimeout(ctx, WriteTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageBinary, b) == nil
}
