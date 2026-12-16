package table

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

// inputQueue 是每桌玩家指令的輸入佇列（table.md §3 INPUT_QUEUE）。
const inputQueue = 1024

// 錯誤。
var (
	ErrClosed    = errors.New("牌桌已關閉")
	ErrFull      = errors.New("牌桌滿了")
	ErrBlockFull = errors.New("同一區塊在這桌的座位滿了") // table.md §1「同一區塊的座位上限」；用戶端看到的和桌滿一樣（4005）
	errPanic     = errors.New("牌桌 panic")
)

// Config 是建立牌桌的參數。
type Config struct {
	ID          string
	Ledger      ledger.Ledger
	NewSeed     func() fairness.Seed
	Signer      *session.Signer // 驗 Hello 的登入憑證（用途 access、簽發者 baccarat）
	Clock       clock.Clock
	Metrics     *Metrics
	Logger      *slog.Logger
	ServerBuild string
	Origins     []string // WebSocket 的 Origin 白名單；空 = 只允許同源
	Stats       Stats    // 營運統計的遊戲那一側；nil 表示不記
	// Admit 決定這張桌收不收這位玩家（演練與真人不同房，platform/opsmetrics/SPEC.md §9）；nil 表示都收。
	// 在 Hello 驗完憑證之後問：憑證是真的、但不屬於這張桌，一樣以 4001 關線、不入座。
	Admit func(ledger.PlayerID) bool
	// SeatsPerBlock 是同一區塊在這桌最多幾位玩家（table.md §1、§3 SEATS_PER_BLOCK）；0 表示不限（演練桌：只收演練憑證）。
	SeatsPerBlock int
}

// Table 是牌桌 actor：一個 goroutine（Run）獨佔全部狀態，連線的讀寫各一個 goroutine，以有界 channel 溝通（table.md §1）。
type Table struct {
	cfg     Config
	core    *core
	conns   map[ledger.PlayerID]*conn // 只有 Run 的 goroutine 碰
	slow    []ledger.PlayerID         // 這個事件裡因為送出佇列滿被踢掉、還沒離開牌桌的玩家；只有 Run 的 goroutine 碰
	rates   *rateBook                 // 每位玩家的送出額度，各連線的讀取 goroutine 共用
	serving *serving                  // 還在處理的連線數；排空關機等它歸零
	inputs  chan inbound
	ctrl    chan any
	done    chan struct{}
	drained chan struct{}
}

type inbound struct {
	c   *conn
	bet *pb.PlaceBet
}

type joinReq struct {
	c     *conn
	reply chan error
}

type (
	leaveReq struct{ c *conn }
	drainReq struct{}
)

// New 建立牌桌（還沒開始跑）。
func New(cfg Config) *Table {
	t := &Table{
		cfg: cfg, conns: map[ledger.PlayerID]*conn{}, rates: newRateBook(), serving: newServing(), inputs: make(chan inbound, inputQueue), ctrl: make(chan any),
		done: make(chan struct{}), drained: make(chan struct{}),
	}
	t.core = newCore(coreConfig{
		TableID: cfg.ID, Ledger: cfg.Ledger, NewSeed: cfg.NewSeed, Out: t, Logger: cfg.Logger, ServerBuild: cfg.ServerBuild,
		Stats: cfg.Stats,
	})
	return t
}

// Run 是 actor 迴圈；ctx 取消時關掉所有連線並回 nil。panic 回錯誤，由呼叫端結束程序（第一版的狀態都在記憶體，重啟最單純）。
func (t *Table) Run(ctx context.Context) (err error) {
	defer close(t.done)
	defer func() {
		if p := recover(); p != nil {
			t.cfg.Logger.ErrorContext(ctx, "牌桌 panic", "panic", fmt.Sprint(p))
			t.kickAll(closeInternal)
			err = errPanic
		}
	}()
	timer := t.cfg.Clock.NewTimer(time.Hour)
	defer timer.Stop()
	drained := false
	for {
		// 單次計時器，每次都設在時間軸上的下一個時刻；沒有就停著等事件。
		if at, ok := t.core.nextWake(); ok {
			timer.Reset(at.Sub(t.cfg.Clock.Now()))
		} else {
			timer.Stop()
		}
		select {
		case <-ctx.Done():
			t.kickAll(closeShutdown)
			return nil
		case in := <-t.inputs:
			t.core.advance(ctx, t.cfg.Clock.Now()) // 處理任何事件之前，先把到期的截止推進完（table.md §1）
			if t.conns[in.c.player] == in.c {      // 舊連線殘留的指令不處理
				t.core.bet(ctx, t.cfg.Clock.Now(), in.c.player, in.bet)
			}
		case m := <-t.ctrl:
			t.core.advance(ctx, t.cfg.Clock.Now())
			t.control(ctx, m)
		case <-timer.C:
			t.core.advance(ctx, t.cfg.Clock.Now())
		}
		t.leaveSlow(ctx)
		if !drained && t.core.drained() {
			drained = true
			close(t.drained)
		}
	}
}

func (t *Table) control(ctx context.Context, m any) {
	switch req := m.(type) {
	case joinReq:
		req.reply <- t.join(ctx, req.c)
	case leaveReq:
		if t.conns[req.c.player] == req.c { // 已被新連線取代的不算離開
			t.drop(ctx, req.c.player)
		}
	case drainReq:
		t.core.drain(ctx, t.cfg.Clock.Now())
	}
}

// join 讓連線的玩家入座（第一次見到的玩家由帳本發積分；第一版的帳本在記憶體裡，伺服器重啟後舊 token 的玩家也會重新拿到一份）。
// 同一位玩家已有連線時換成新的，舊的以 4009 關線。
func (t *Table) join(ctx context.Context, c *conn) error {
	old := t.conns[c.player]
	if old == nil && len(t.conns) >= Seats {
		return ErrFull
	}
	// 同一區塊的座位上限（table.md §1）：在帳本與牌桌之前擋。以玩家計：數這桌在座、區塊相同的其他玩家，
	// 同一位玩家換連線不算多一位；換到滿額區塊的新連線照樣被擋，舊連線不動。
	if t.cfg.SeatsPerBlock > 0 && c.capped && t.seatedFrom(c.block, c.player) >= t.cfg.SeatsPerBlock {
		t.cfg.Metrics.BlockFull.Inc()
		return ErrBlockFull
	}
	t.conns[c.player] = c // 快照送到新連線
	if err := t.core.join(ctx, t.cfg.Clock.Now(), c.player, c.name); err != nil {
		if old != nil {
			t.conns[c.player] = old
		} else {
			delete(t.conns, c.player)
		}
		return fmt.Errorf("join: %w", err)
	}
	if old != nil {
		t.kick(old, closeReplaced)
	}
	t.cfg.Metrics.Players.Set(float64(len(t.conns)))
	return nil
}

// seatedFrom 數這桌在座、區塊是 blk 的玩家，不算 except（最多 Seats 位，逐一數即可）。
func (t *Table) seatedFrom(blk netip.Prefix, except ledger.PlayerID) int {
	n := 0
	for p, c := range t.conns {
		if p != except && c.capped && c.block == blk {
			n++
		}
	}
	return n
}

func (t *Table) drop(ctx context.Context, p ledger.PlayerID) {
	delete(t.conns, p)
	t.cfg.Metrics.Players.Set(float64(len(t.conns)))
	t.core.leave(ctx, p)
}

// leaveSlow 讓送出佇列滿、被踢掉的玩家離開牌桌。踢人發生在 core 送訊息的途中，不能在那裡改 core 的狀態，
// 所以留到這個事件處理完再做；這期間又連上的不算離開。
func (t *Table) leaveSlow(ctx context.Context) {
	for _, p := range t.slow {
		if t.conns[p] == nil {
			t.core.leave(ctx, p)
		}
	}
	t.slow = t.slow[:0]
}

func (t *Table) kick(c *conn, why closeReason) {
	t.cfg.Metrics.CloseTotal.WithLabelValues(statusLabel(closes[why].status)).Inc()
	c.kick(why)
}

func (t *Table) kickAll(why closeReason) {
	for p, c := range t.conns {
		t.kick(c, why)
		delete(t.conns, p)
	}
}

// --- sink：core 送出的訊息 ---

func (t *Table) send(p ledger.PlayerID, m *pb.ServerMessage) {
	if c := t.conns[p]; c != nil {
		t.offer(c, encode(m))
	}
}

// broadcast 只編碼一次，全桌共用同一份位元組。
func (t *Table) broadcast(m *pb.ServerMessage) {
	b := encode(m)
	for _, c := range t.conns {
		t.offer(c, b)
	}
}

// offer 排入送出佇列；滿了就踢掉這條慢連線，它的注照常結算（table.md §8）。玩家在這個事件處理完時離開牌桌（leaveSlow）。
func (t *Table) offer(c *conn, b []byte) {
	if !c.offer(b) {
		t.kick(c, closeSlowConsumer)
		if t.conns[c.player] == c {
			delete(t.conns, c.player)
			t.cfg.Metrics.Players.Set(float64(len(t.conns)))
			t.slow = append(t.slow, c.player)
		}
	}
}

func encode(m *pb.ServerMessage) []byte {
	b, err := proto.Marshal(m)
	if err != nil {
		panic(fmt.Sprintf("編碼 %T 失敗：%v", m.GetPayload(), err)) // 訊息都是自己組的，失敗就是程式錯誤
	}
	return b
}

// --- 給其他 goroutine 用 ---

// Join 把一條已通過 Hello 的連線交給牌桌；牌桌先送快照。
func (t *Table) Join(ctx context.Context, c *conn) error {
	req := joinReq{c: c, reply: make(chan error, 1)}
	select {
	case t.ctrl <- req:
	case <-t.done:
		return ErrClosed
	case <-ctx.Done():
		return fmt.Errorf("join: %w", ctx.Err())
	}
	select {
	case err := <-req.reply:
		return err
	case <-t.done:
		return ErrClosed
	}
}

// Leave 通知牌桌連線已斷。
func (t *Table) Leave(c *conn) { t.tell(leaveReq{c: c}) }

// Drain 開始排空（table.md §10）；完成時 Drained 關閉。
func (t *Table) Drain() { t.tell(drainReq{}) }

func (t *Table) tell(m any) {
	select {
	case t.ctrl <- m:
	case <-t.done:
	}
}

// Drained 在排空完成（不會再有注）後關閉。
func (t *Table) Drained() <-chan struct{} { return t.drained }

// Done 在 Run 結束後關閉。
func (t *Table) Done() <-chan struct{} { return t.done }

// Idle 在處理中的連線數回到 0（每條都送完佇列並關線）時關閉；呼叫當下就是 0 則已經是關閉的。
// 數的是全部連線，不是呼叫當下那幾條：排空期間一直有新連線進來、數字一直沒回到 0 時，呼叫端會等到自己的期限。
// 排空關機在 Done 之後等它：牌桌停了，各連線還在送最後一局的結果，程序在那之前結束，結果就送不到（protocol.md §3 第 8 步）。
func (t *Table) Idle() <-chan struct{} { return t.serving.idle() }

// serving 數還在處理的連線（ServeHTTP 還沒返回）。不用 sync.WaitGroup：排空期間仍可能有新連線進來，
// WaitGroup 不允許在 Wait 進行中從 0 加回來。
type serving struct {
	mu   sync.Mutex
	n    int
	zero chan struct{} // n 為 0 時是關閉的；n 從 0 變 1 時換新的
}

func newServing() *serving {
	z := make(chan struct{})
	close(z)
	return &serving{zero: z}
}

func (s *serving) add() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n == 0 {
		s.zero = make(chan struct{})
	}
	s.n++
}

func (s *serving) done() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n--
	if s.n == 0 {
		close(s.zero)
	}
}

func (s *serving) idle() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.zero
}
