package room

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 連線參數（protocol.md §3、§5，netcode §13）。
const (
	OutQueueCap     = 64
	WriteTimeout    = 2 * time.Second
	HelloTimeout    = 3 * time.Second
	IdleTimeout     = 15 * time.Second
	ReadLimit       = 1024
	RatePerSecond   = 30
	RateBurst       = 30
	closeGraceDelay = 5 * time.Second
)

type closeReq struct {
	code   pb.ErrorCode
	status websocket.StatusCode
}

// conn 是一條 WebSocket 連線。seat 在 Hello 通過後固定；out 由 actor 寫、writer 讀。
type conn struct {
	ws    *websocket.Conn
	seat  uint8
	out   chan []byte
	stop  chan closeReq // 容量 1：踢掉或正常結束
	once  sync.Once
	alive atomic.Bool
}

func newConn(ws *websocket.Conn, seat uint8) *conn {
	c := &conn{ws: ws, seat: seat, out: make(chan []byte, OutQueueCap), stop: make(chan closeReq, 1)}
	c.alive.Store(true)
	return c
}

// offer 非阻塞地排入一則訊息；佇列滿或連線已結束回 false。只由 actor 呼叫。
func (c *conn) offer(b []byte) bool {
	if !c.alive.Load() {
		return true // 已在關閉中，不必再踢一次
	}
	select {
	case c.out <- b:
		return true
	default:
		return false
	}
}

// kick 以錯誤碼關線（丟棄佇列中尚未送出的訊息）。
func (c *conn) kick(code pb.ErrorCode, status int) {
	c.once.Do(func() {
		c.alive.Store(false)
		c.stop <- closeReq{code: code, status: websocket.StatusCode(status)}
	})
}

// finish 正常結束：送完佇列後以 1000 關線。
func (c *conn) finish() {
	c.once.Do(func() {
		c.alive.Store(false)
		c.stop <- closeReq{status: websocket.StatusNormalClosure}
	})
}

// writeLoop 是 writer goroutine：依序寫出佇列；收到 stop 後送出 Error（若有）並關線。
func (c *conn) writeLoop(ctx context.Context, m *Metrics) {
	for {
		select {
		case b := <-c.out:
			if !c.write(ctx, b) {
				m.WriteTimeout.Inc()
				c.alive.Store(false)
				_ = c.ws.CloseNow()
				return
			}
		case req := <-c.stop:
			if req.code == 0 {
				for drained := false; !drained; {
					select {
					case b := <-c.out:
						if !c.write(ctx, b) {
							_ = c.ws.CloseNow()
							return
						}
					default:
						drained = true
					}
				}
			} else {
				c.sendError(ctx, req.code)
			}
			closeWithin(c.ws, req.status, req.code)
			return
		case <-ctx.Done():
			_ = c.ws.CloseNow()
			return
		}
	}
}

func (c *conn) write(ctx context.Context, b []byte) bool {
	wctx, cancel := context.WithTimeout(ctx, WriteTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageBinary, b) == nil
}

func (c *conn) sendError(ctx context.Context, code pb.ErrorCode) {
	b, err := proto.Marshal(&pb.ServerMessage{Payload: &pb.ServerMessage_Error{Error: &pb.Error{Code: code, Message: code.String()}}})
	if err == nil {
		c.write(ctx, b)
	}
}

// closeWithin 送出關線框；對方沒回應時最多等 closeGraceDelay（由函式庫處理）。
func closeWithin(ws *websocket.Conn, status websocket.StatusCode, code pb.ErrorCode) {
	reason := ""
	if code != 0 {
		reason = code.String()
	}
	_ = ws.Close(status, reason)
}

// Hub 是房間的登錄表，並處理 WebSocket 握手（GET /v1/ws）。
type Hub struct {
	mu      sync.Mutex
	rooms   map[string]*Room
	wg      sync.WaitGroup
	signer  *session.Signer
	clock   clock.Clock
	metrics *Metrics
	logger  *slog.Logger
	origins []string
}

// NewHub 建立登錄表。
func NewHub(signer *session.Signer, clk clock.Clock, m *Metrics, logger *slog.Logger, origins []string) *Hub {
	return &Hub{rooms: map[string]*Room{}, signer: signer, clock: clk, metrics: m, logger: logger, origins: origins}
}

// Start 登錄房間並在新的 goroutine 跑它；房間結束後自動移除。
func (h *Hub) Start(ctx context.Context, r *Room) {
	h.mu.Lock()
	h.rooms[r.ID()] = r
	h.mu.Unlock()
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		r.Run(ctx)
		h.mu.Lock()
		delete(h.rooms, r.ID())
		h.mu.Unlock()
	}()
}

// Count 回傳進行中的房間數。
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rooms)
}

// Active 回報房間是否還在進行（已登錄且還沒關線）。關線後到移出登錄表之間可能還在同步落庫，不算進行中。
func (h *Hub) Active(id string) bool {
	r, ok := h.Get(id)
	return ok && !r.Ended()
}

// Get 依 id 取房間。
func (h *Hub) Get(id string) (*Room, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.rooms[id]
	return r, ok
}

// Wait 等所有房間結束或 ctx 到期。
func (h *Hub) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // 直接回報期限
	}
}

// 握手階段的錯誤。
var errHello = errors.New("hello 不合法")

// ServeWS 處理 GET /v1/ws：升級、等 Hello、驗 room_token、交給房間，然後在這個 goroutine 讀。
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	opts := &websocket.AcceptOptions{OriginPatterns: h.origins}
	ws, err := websocket.Accept(w, r, opts)
	if err != nil {
		return // Accept 已寫出錯誤回應
	}
	ws.SetReadLimit(ReadLimit)
	h.metrics.Connections.Inc()
	defer h.metrics.Connections.Dec()
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()

	hello, err := h.readHello(ctx, ws)
	if err != nil {
		return
	}
	if hello.GetProtocolVersion() != replay.ProtocolVersion {
		h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, 4004)
		return
	}
	var claims TokenClaims
	if err := h.signer.Verify(hello.GetRoomToken(), TokenKind, h.clock.Now(), &claims); err != nil {
		h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		return
	}
	room, ok := h.Get(claims.Room)
	if !ok || claims.Seat >= 4 || claims.Match != room.cfg.MatchID {
		h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_ROOM_NOT_FOUND, 4005)
		return
	}
	// 握手完成（protocol.md §5，platform/sourcelimit）：歸還未完成握手的名額、把來源算進來源數。這條連線在驗憑證的同時
	// 被擠掉，或這時完成握手的來源數已滿，就回錯誤；底層連線已經被關掉，照斷線收尾：不入座、不頂掉同座位的舊連線。
	if err := sourcelimit.FromContext(ctx).Established(); err != nil {
		// 用戶端看到的是沒有關線框的斷線（1006）；算進伺服器主動關線的分佈，原因另見 mr_sourcelimit_rejected_total、evicted_total
		h.metrics.CloseTotal.WithLabelValues(statusLabel(int(websocket.StatusAbnormalClosure))).Inc()
		return
	}
	c := newConn(ws, uint8(claims.Seat))
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop(ctx, h.metrics)
	}()
	if err := room.Join(ctx, c); err != nil {
		c.kick(pb.ErrorCode_ERROR_CODE_ROOM_NOT_FOUND, 4005)
		<-writerDone
		return
	}
	h.readLoop(ctx, room, c)
	room.Leave(c)
	c.kick(pb.ErrorCode_ERROR_CODE_UNSPECIFIED, int(websocket.StatusNormalClosure)) // 若 writer 還在跑，讓它結束
	<-writerDone
}

// readHello 在 3 秒內讀到第一則訊息且必須是 Hello；否則以 4001／4003 關線。
func (h *Hub) readHello(ctx context.Context, ws *websocket.Conn) (*pb.Hello, error) {
	timer := h.clock.NewTimer(HelloTimeout)
	defer timer.Stop()
	type result struct {
		msg *pb.ClientMessage
		err error
	}
	ch := make(chan result, 1)
	go func() {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			ch <- result{err: err}
			return
		}
		m, ok := decodeClient(typ, b)
		if !ok {
			ch <- result{err: errHello}
			return
		}
		ch <- result{msg: m}
	}()
	select {
	case <-timer.C:
		h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		<-ch
		return nil, errHello
	case res := <-ch:
		if res.err != nil {
			if errors.Is(res.err, errHello) {
				h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
			}
			return nil, errHello
		}
		hello := res.msg.GetHello()
		if hello == nil {
			h.reject(ctx, ws, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
			return nil, errHello
		}
		return hello, nil
	}
}

func (h *Hub) reject(ctx context.Context, ws *websocket.Conn, code pb.ErrorCode, status int) {
	h.metrics.CloseTotal.WithLabelValues(statusLabel(status)).Inc()
	b, err := proto.Marshal(&pb.ServerMessage{Payload: &pb.ServerMessage_Error{Error: &pb.Error{Code: code, Message: code.String()}}})
	if err == nil {
		wctx, cancel := context.WithTimeout(ctx, WriteTimeout)
		_ = ws.Write(wctx, websocket.MessageBinary, b)
		cancel()
	}
	_ = ws.Close(websocket.StatusCode(status), code.String())
}

// statusLabel 把關線碼收斂成固定集合，避免指標標籤基數失控（backend.md §7）。
func statusLabel(s int) string {
	switch s {
	case 1000, 1001, 1006, 1009, 1011, 4001, 4003, 4004, 4005, 4006, 4008, 4009:
		return strconv.Itoa(s)
	}
	return "other"
}

// readLoop 讀取 Fire 與 Ping；違規時直接以對應關線碼結束（protocol.md §5）。
func (h *Hub) readLoop(ctx context.Context, room *Room, c *conn) {
	type msg struct {
		m   *pb.ClientMessage
		bad bool
		err error
	}
	msgs := make(chan msg)
	go func() {
		defer close(msgs)
		for {
			typ, b, err := c.ws.Read(ctx)
			if err != nil {
				select {
				case msgs <- msg{err: err}:
				case <-ctx.Done():
				}
				return
			}
			m, ok := decodeClient(typ, b)
			select {
			case msgs <- msg{m: m, bad: !ok}:
			case <-ctx.Done():
				return
			}
		}
	}()
	idle := h.clock.NewTimer(IdleTimeout)
	defer idle.Stop()
	tokens := float64(RateBurst)
	last := h.clock.Now()
	for {
		select {
		case <-idle.C:
			c.kick(pb.ErrorCode_ERROR_CODE_UNSPECIFIED, int(websocket.StatusGoingAway))
			h.metrics.CloseTotal.WithLabelValues("1001").Inc()
			return
		case <-room.Done():
			return
		case in, ok := <-msgs:
			if !ok || in.err != nil {
				return
			}
			idle.Reset(IdleTimeout)
			now := h.clock.Now()
			tokens = min(float64(RateBurst), tokens+now.Sub(last).Seconds()*RatePerSecond)
			last = now
			if tokens < 1 {
				h.metrics.RateLimited.Inc()
				h.closeWith(c, pb.ErrorCode_ERROR_CODE_RATE_LIMITED, 4006)
				return
			}
			tokens--
			if in.bad {
				h.closeWith(c, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
				return
			}
			switch p := in.m.GetPayload().(type) {
			case *pb.ClientMessage_Fire:
				if !room.Offer(c, p.Fire) {
					h.closeWith(c, pb.ErrorCode_ERROR_CODE_RATE_LIMITED, 4006)
					return
				}
			case *pb.ClientMessage_Ping:
				tick, elapsed := room.Clock(now)
				b, err := proto.Marshal(&pb.ServerMessage{Payload: &pb.ServerMessage_Pong{Pong: &pb.Pong{
					ClientTimeMs: p.Ping.GetClientTimeMs(), ServerTick: tick, TickElapsedMs: elapsed,
				}}})
				if err == nil {
					c.offer(b) // 佇列滿時 actor 下一次廣播就會踢掉它
				}
			default: // 重複的 Hello、未知的 oneof 成員
				h.closeWith(c, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
				return
			}
		}
	}
}

func (h *Hub) closeWith(c *conn, code pb.ErrorCode, status int) {
	h.metrics.CloseTotal.WithLabelValues(statusLabel(status)).Inc()
	c.kick(code, status)
}
