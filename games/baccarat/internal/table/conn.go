package table

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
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

// rateBook 是每位玩家的送出額度（權杖桶：每秒補 ratePerSecond 則，最多存 rateBurst 則）。放在牌桌層、以玩家為鍵，
// 同一位玩家重連拿到的是同一個桶，不會重新給滿。已經補滿的桶和沒有桶一樣，新增時順手清掉，所以表的大小只跟最近幾秒
// 送過訊息的玩家數有關（清的門檻隨表的大小加倍，攤提下來每次新增 O(1)）。各連線的讀取 goroutine 共用，一把鎖。
type rateBook struct {
	mu      sync.Mutex
	buckets map[ledger.PlayerID]*bucket
	sweepAt int
}

type bucket struct {
	tokens float64
	last   time.Time
}

const minSweep = 2 * Seats

func newRateBook() *rateBook {
	return &rateBook{buckets: map[ledger.PlayerID]*bucket{}, sweepAt: minSweep}
}

// take 從 p 的桶拿一則的額度；不夠回 false。
func (r *rateBook) take(p ledger.PlayerID, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.buckets[p]
	if b == nil {
		if len(r.buckets) >= r.sweepAt {
			r.sweep(now)
			r.sweepAt = max(2*len(r.buckets), minSweep)
		}
		b = &bucket{tokens: rateBurst, last: now}
		r.buckets[p] = b
	}
	b.tokens = refill(b, now)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// sweep 刪掉已經補滿的桶。呼叫端已持有鎖。
func (r *rateBook) sweep(now time.Time) {
	for p, b := range r.buckets {
		if refill(b, now) >= rateBurst {
			delete(r.buckets, p)
		}
	}
}

func refill(b *bucket, now time.Time) float64 {
	return min(rateBurst, b.tokens+now.Sub(b.last).Seconds()*ratePerSecond)
}

func (r *rateBook) size() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.buckets)
}

// closeReason 是伺服器關線的原因。呼叫端只說原因；關線碼、要不要先送 Error、要不要先送完佇列都從 closes 查。
type closeReason int

const (
	closeLeft            closeReason = iota + 1 // 用戶端已經離開，伺服器收尾
	closeIdle                                   // 15 秒沒收到任何訊息
	closeShutdown                               // 排空關機，或牌桌停止之後才進桌
	closeInternal                               // 牌桌 panic，或進桌時發生意外的錯誤
	closeUnauthenticated                        // Hello 的憑證驗不過
	closeHelloTimeout                           // 連上之後 helloTimeout 內沒收到 Hello
	closeInvalid                                // 訊息不合法
	closeVersion                                // protocol_version 不符
	closeFull                                   // 坐不下
	closeRateLimited                            // 送太快
	closeSlowConsumer                           // 送出佇列滿了
	closeReplaced                               // 同一位玩家的新連線入座
)

// closeSpec 是一種關線原因在線上的樣子（protocol.md §6.2）。
type closeSpec struct {
	status websocket.StatusCode
	code   pb.ErrorCode // UNSPECIFIED：關線前不送 Error
	// flush：關線前先依序送完已排入的訊息。關線指令和訊息走兩條 channel，寫出端兩邊都有東西時 select 隨機挑，
	// 所以「先排入的先送到」要在這裡明講，不能靠誰先到（lessons L-801）。其餘的關線直接丟掉佇列：
	// 佇列滿的連線送不動、被取代的連線沒人在看、送太快或錯誤的連線不必再送。
	flush bool
}

// closes 是關線原因的唯一來源；TestCloseTableMatchesProtocolDoc 逐列比對 protocol.md §6.2，前端的 CLOSE_ACTION 也比對同一張表。
// 一個關線碼只對應一種用戶端動作：握手逾時的憑證沒有問題，不能用會讓用戶端換成新訪客的 4001（lessons L-802）。
var closes = map[closeReason]closeSpec{
	closeLeft:            {status: websocket.StatusNormalClosure},
	closeIdle:            {status: websocket.StatusGoingAway},
	closeShutdown:        {status: websocket.StatusGoingAway, code: pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN, flush: true},
	closeInternal:        {status: websocket.StatusInternalError, code: pb.ErrorCode_ERROR_CODE_INTERNAL},
	closeUnauthenticated: {status: 4001, code: pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED},
	closeHelloTimeout:    {status: 4002},
	closeInvalid:         {status: 4003, code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
	closeVersion:         {status: 4004, code: pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION},
	closeFull:            {status: 4005, code: pb.ErrorCode_ERROR_CODE_TABLE_FULL},
	closeRateLimited:     {status: 4006, code: pb.ErrorCode_ERROR_CODE_RATE_LIMITED},
	closeSlowConsumer:    {status: 4008, code: pb.ErrorCode_ERROR_CODE_SLOW_CONSUMER},
	closeReplaced:        {status: 4009, code: pb.ErrorCode_ERROR_CODE_REPLACED},
}

// conn 是一條 WebSocket 連線；player、name 在 Hello 通過後固定。out 由 actor 與 reader 寫、writer 讀。
type conn struct {
	ws     *websocket.Conn
	player ledger.PlayerID
	name   string
	block  netip.Prefix // 連線來源所在的區塊（table.md §1「同一區塊的座位上限」）；capped 為 false 時沒有意義
	capped bool         // 經過平台的每來源上限（有票）才算進同一區塊的座位上限
	out    chan []byte
	stop   chan closeReason // 容量 1
	once   sync.Once
	alive  atomic.Bool
}

func newConn(ws *websocket.Conn, player ledger.PlayerID, name string) *conn {
	c := &conn{ws: ws, player: player, name: name, out: make(chan []byte, outQueueCap), stop: make(chan closeReason, 1)}
	c.alive.Store(true)
	return c
}

// cappedBy 記下這條連線的來源（平台每來源上限給的鍵），讓它算進同一區塊的座位上限（table.md §1）。
func (c *conn) cappedBy(src netip.Prefix) {
	c.block, c.capped = blockOf(src), true
}

// 區塊的前綴長度：IPv4 /24、IPv6 /48，和平台每來源上限的區塊相同（table.md §1）。
const (
	ipv4BlockBits = 24
	ipv6BlockBits = 48
)

// blockOf 是來源所在的區塊。平台的區塊沒有對外，這裡照同一條規則算，TestBlockMatchesSourceLimit 照平台的行為比對；
// 零值（對端位址解不開）自成一個區塊，所有這種連線一起算（寧可一起擋）。
func blockOf(src netip.Prefix) netip.Prefix {
	if !src.IsValid() {
		return netip.Prefix{}
	}
	bits := ipv6BlockBits
	if src.Addr().Is4() {
		bits = ipv4BlockBits
	}
	p, err := src.Addr().Prefix(bits)
	if err != nil { // 來源的前綴一定比區塊長，不會發生
		return netip.Prefix{}
	}
	return p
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

// kick 照關線原因關線。佇列中尚未送出的訊息照 closes 的 flush 先送完或丟掉；之後 offer 不再排入。
func (c *conn) kick(why closeReason) {
	c.once.Do(func() {
		c.alive.Store(false)
		c.stop <- why
	})
}

// writeLoop 依序寫出佇列；收到 stop 後（要的話先送完佇列）送出 Error（若有）並關線。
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
		case why := <-c.stop:
			spec := closes[why]
			if spec.flush {
				c.flush(ctx)
			}
			reason := ""
			if spec.code != pb.ErrorCode_ERROR_CODE_UNSPECIFIED {
				c.write(ctx, encode(errorMessage(spec.code)))
				reason = spec.code.String()
			}
			_ = c.ws.Close(spec.status, reason)
			return
		case <-ctx.Done():
			_ = c.ws.CloseNow()
			return
		}
	}
}

// flush 依序送完關線前已排入的訊息，整段共用一個寫出期限。kick 之後 offer 不再排入，所以佇列只會變短。
func (c *conn) flush(ctx context.Context) {
	fctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for {
		select {
		case b := <-c.out:
			if !c.write(fctx, b) {
				return
			}
		default:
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
	t.serving.add()
	defer t.serving.done()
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
		t.refuse(ctx, ws, closeVersion)
		return
	}
	var claims session.Claims
	if err := t.cfg.Signer.Verify(hello.GetAccessToken(), session.KindAccess, t.cfg.Clock.Now(), &claims); err != nil {
		t.refuse(ctx, ws, closeUnauthenticated)
		return
	}
	if t.cfg.Admit != nil && !t.cfg.Admit(ledger.PlayerID(claims.Sub)) { // 憑證拿到另一張桌（演練 bot 到真人桌，或反過來）
		t.refuse(ctx, ws, closeUnauthenticated)
		return
	}
	// 握手完成（protocol.md §5.3，platform/sourcelimit）：歸還未完成握手的名額、把來源算進來源數。這條連線在驗憑證的同時
	// 被擠掉，或這時完成握手的來源數已滿，就回錯誤；底層連線已經被關掉，照斷線收尾：不入座、不佔帳本。
	if err := sourcelimit.FromContext(ctx).Established(); err != nil {
		return
	}
	c := newConn(ws, ledger.PlayerID(claims.Sub), claims.Name)
	if tk := sourcelimit.FromContext(ctx); tk != nil { // 正式的 /v1/ws 一定經過每來源上限；同一區塊的座位上限用它給的來源（table.md §1）
		c.cappedBy(tk.Source())
	}
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop(ctx, t.cfg.Metrics)
	}()
	if err := t.Join(ctx, c); err != nil {
		why := closeInternal
		switch {
		case errors.Is(err, ErrFull), errors.Is(err, ErrBlockFull), errors.Is(err, ledger.ErrFull): // 同一區塊滿額、帳本沒有可以移除的玩家，也是坐不下
			why = closeFull
		case errors.Is(err, ErrClosed):
			why = closeShutdown
		}
		t.kick(c, why)
		<-writerDone
		return
	}
	t.readLoop(ctx, c)
	t.Leave(c)
	c.kick(closeLeft) // 若 writer 還在跑，讓它結束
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
		t.refuse(ctx, ws, closeHelloTimeout)
		<-ch
		return nil, errHello
	case res := <-ch:
		if res.err == nil && res.hello == nil {
			t.refuse(ctx, ws, closeInvalid)
		}
		if res.hello == nil {
			return nil, errHello
		}
		return res.hello, nil
	}
}

// refuse 在交給牌桌之前關線（還沒有送出佇列，照 closes 送 Error 後關線）。
func (t *Table) refuse(ctx context.Context, ws *websocket.Conn, why closeReason) {
	spec := closes[why]
	t.cfg.Metrics.CloseTotal.WithLabelValues(statusLabel(spec.status)).Inc()
	reason := ""
	if spec.code != pb.ErrorCode_ERROR_CODE_UNSPECIFIED {
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		_ = ws.Write(wctx, websocket.MessageBinary, encode(errorMessage(spec.code)))
		cancel()
		reason = spec.code.String()
	}
	_ = ws.Close(spec.status, reason)
}

// statusLabel 把關線碼收斂成 closes 用到的固定集合，避免指標標籤基數失控。
func statusLabel(s websocket.StatusCode) string {
	for _, spec := range closes {
		if spec.status == s {
			return strconv.Itoa(int(s))
		}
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
	for {
		select {
		case <-idle.C:
			t.kick(c, closeIdle)
			return
		case <-t.done:
			return
		case in, open := <-msgs:
			if !open || in.err != nil {
				return
			}
			idle.Reset(idleTimeout)
			now := t.cfg.Clock.Now()
			if !t.rates.take(c.player, now) {
				t.kick(c, closeRateLimited)
				return
			}
			if !in.ok || !t.handle(c, in.m, now) {
				t.kick(c, closeInvalid)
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
