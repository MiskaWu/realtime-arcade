package table

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// 待遷移：platform/wsconn 還不存在，連線這一層從搶記憶體的 internal/room/conn.go 複製後改成單一牌桌（遊戲之間不得 import，憲法第 13 條）。

// 連線參數。
const (
	outQueueCap   = 64
	writeTimeout  = 2 * time.Second
	helloTimeout  = 3 * time.Second
	idleTimeout   = 15 * time.Second
	readLimit     = 1024
	ratePerSecond = 10
	rateBurst     = 20
	betIDLen      = 16
)

type closeReq struct {
	code   pb.ErrorCode
	status websocket.StatusCode
}

// conn 是一條 WebSocket 連線；player、name 在 Hello 通過後固定。out 由 actor 與 reader 寫、writer 讀。
type conn struct {
	ws     *websocket.Conn
	player ledger.PlayerID
	name   string
	out    chan []byte
	stop   chan closeReq // 容量 1
	once   sync.Once
	alive  atomic.Bool
}

func newConn(ws *websocket.Conn, player ledger.PlayerID, name string) *conn {
	c := &conn{ws: ws, player: player, name: name, out: make(chan []byte, outQueueCap), stop: make(chan closeReq, 1)}
	c.alive.Store(true)
	return c
}

// offer 非阻塞地排入一則訊息；佇列滿回 false。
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

// writeLoop 依序寫出佇列；收到 stop 後送出 Error（若有）並關線。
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
			reason := ""
			if req.code != 0 {
				c.write(ctx, encode(errorMessage(req.code)))
				reason = req.code.String()
			}
			_ = c.ws.Close(req.status, reason)
			return
		case <-ctx.Done():
			_ = c.ws.CloseNow()
			return
		}
	}
}

func (c *conn) write(ctx context.Context, b []byte) bool {
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageBinary, b) == nil
}

func errorMessage(code pb.ErrorCode) *pb.ServerMessage {
	return &pb.ServerMessage{Payload: &pb.ServerMessage_Error{Error: &pb.Error{Code: code, Message: code.String()}}}
}

func decodeClient(typ websocket.MessageType, b []byte) (*pb.ClientMessage, bool) {
	if typ != websocket.MessageBinary {
		return nil, false
	}
	var m pb.ClientMessage
	if proto.Unmarshal(b, &m) != nil {
		return nil, false
	}
	return &m, true
}

var errHello = errors.New("hello 不合法")

// ServeHTTP 處理 GET /v1/ws：升級、等 Hello、驗 token、交給牌桌，然後在這個 goroutine 讀。
func (t *Table) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: t.cfg.Origins})
	if err != nil {
		return // Accept 已寫出錯誤回應
	}
	ws.SetReadLimit(readLimit)
	t.cfg.Metrics.Connections.Inc()
	defer t.cfg.Metrics.Connections.Dec()
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()

	hello, err := t.readHello(ctx, ws)
	if err != nil {
		return
	}
	if hello.GetProtocolVersion() != ProtocolVersion {
		t.refuse(ctx, ws, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, 4004)
		return
	}
	claims, err := t.cfg.Signer.Verify(hello.GetAccessToken(), t.cfg.Clock.Now())
	if err != nil {
		t.refuse(ctx, ws, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		return
	}
	c := newConn(ws, ledger.PlayerID(claims.Sub), claims.Name)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop(ctx, t.cfg.Metrics)
	}()
	if err := t.Join(ctx, c); err != nil {
		code, status := pb.ErrorCode_ERROR_CODE_INTERNAL, 1011
		switch {
		case errors.Is(err, ErrFull):
			code, status = pb.ErrorCode_ERROR_CODE_TABLE_FULL, 4005
		case errors.Is(err, ErrClosed):
			code, status = pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN, 1001
		}
		t.kick(c, code, status)
		<-writerDone
		return
	}
	t.readLoop(ctx, c)
	t.Leave(c)
	c.kick(0, int(websocket.StatusNormalClosure)) // 若 writer 還在跑，讓它結束
	<-writerDone
}

// readHello 在 helloTimeout 內讀到第一則訊息且必須是 Hello；否則關線。
func (t *Table) readHello(ctx context.Context, ws *websocket.Conn) (*pb.Hello, error) {
	timer := t.cfg.Clock.NewTimer(helloTimeout)
	defer timer.Stop()
	type result struct {
		hello *pb.Hello
		err   error // 讀取失敗；nil 而 hello 也是 nil 表示訊息不合法
	}
	ch := make(chan result, 1)
	go func() {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			ch <- result{err: err}
			return
		}
		m, _ := decodeClient(typ, b)
		ch <- result{hello: m.GetHello()}
	}()
	select {
	case <-timer.C:
		t.refuse(ctx, ws, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		<-ch
		return nil, errHello
	case res := <-ch:
		if res.err == nil && res.hello == nil {
			t.refuse(ctx, ws, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
		}
		if res.hello == nil {
			return nil, errHello
		}
		return res.hello, nil
	}
}

// refuse 在交給牌桌之前關線。
func (t *Table) refuse(ctx context.Context, ws *websocket.Conn, code pb.ErrorCode, status int) {
	t.cfg.Metrics.CloseTotal.WithLabelValues(statusLabel(status)).Inc()
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	_ = ws.Write(wctx, websocket.MessageBinary, encode(errorMessage(code)))
	_ = ws.Close(websocket.StatusCode(status), code.String())
}

// statusLabel 把關線碼收斂成固定集合，避免指標標籤基數失控。
func statusLabel(s int) string {
	switch s {
	case 1000, 1001, 1011, 4001, 4003, 4004, 4005, 4006, 4008, 4009:
		return strconv.Itoa(s)
	}
	return "other"
}

// readLoop 讀取下注與 Ping，直到連線結束；違規時以對應關線碼結束。
func (t *Table) readLoop(ctx context.Context, c *conn) {
	type msg struct {
		m   *pb.ClientMessage
		ok  bool
		err error
	}
	msgs := make(chan msg)
	go func() {
		defer close(msgs)
		for {
			typ, b, err := c.ws.Read(ctx)
			var in msg
			if err != nil {
				in.err = err
			} else {
				in.m, in.ok = decodeClient(typ, b)
			}
			select {
			case msgs <- in:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	idle := t.cfg.Clock.NewTimer(idleTimeout)
	defer idle.Stop()
	tokens, last := float64(rateBurst), t.cfg.Clock.Now()
	for {
		select {
		case <-idle.C:
			t.kick(c, 0, int(websocket.StatusGoingAway))
			return
		case <-t.done:
			return
		case in, open := <-msgs:
			if !open || in.err != nil {
				return
			}
			idle.Reset(idleTimeout)
			now := t.cfg.Clock.Now()
			tokens = min(rateBurst, tokens+now.Sub(last).Seconds()*ratePerSecond)
			last = now
			if tokens < 1 {
				t.kick(c, pb.ErrorCode_ERROR_CODE_RATE_LIMITED, 4006)
				return
			}
			tokens--
			if !in.ok || !t.handle(c, in.m, now) {
				t.kick(c, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
				return
			}
		}
	}
}

// handle 處理一則上行訊息；不合法回 false。
func (t *Table) handle(c *conn, m *pb.ClientMessage, now time.Time) bool {
	switch p := m.GetPayload().(type) {
	case *pb.ClientMessage_PlaceBet:
		if len(p.PlaceBet.GetBetId()) != betIDLen {
			return false
		}
		select {
		case t.inputs <- inbound{c: c, bet: p.PlaceBet}:
		default: // 牌桌忙：這則沒有被處理，不排隊、不阻塞（table.md §8）
			c.offer(encode(rejected(p.PlaceBet, pb.BetRejectReason_BET_REJECT_REASON_BUSY, false)))
		}
		return true
	case *pb.ClientMessage_Ping:
		c.offer(encode(&pb.ServerMessage{Payload: &pb.ServerMessage_Pong{Pong: &pb.Pong{
			ClientTimeMs: p.Ping.GetClientTimeMs(), ServerTimeMs: now.UnixMilli(),
		}}}))
		return true
	default: // 重複的 Hello、未知的種類
		return false
	}
}
