// Package match 負責配對：湊滿 4 人或等滿 MR_MATCH_WAIT_MS 後由 bot 補位，再建立房間（game-rules.md §2 MATCHING）。
package match

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// 錯誤。api 把它們對映到 ErrorCode（protocol.md §6）。
var (
	ErrBusy         = errors.New("房間數已達上限")
	ErrShuttingDown = errors.New("伺服器關機中")
	ErrSuperseded   = errors.New("同一位玩家發出了新的配對請求")
)

// Player 是配對者的身分（由 api 從 access_token 取出）。
type Player struct {
	ID, Name string
}

// Ticket 是配對結果；api 依此簽 room_token。
type Ticket struct {
	RoomID, MatchID string
	Seat            uint8
}

// Rooms 是房間登錄表（由 room.Hub 實作；測試可替換）。
type Rooms interface {
	Start(ctx context.Context, r *room.Room)
	Count() int
	Active(id string) bool // 房間還在進行（尚未關線）
}

// Config 是配對參數。
type Config struct {
	Wait        time.Duration // 湊人上限（預設 3 秒）
	HelloWait   time.Duration // 房間等真人 Hello 的上限（預設 5 秒）
	MaxRooms    int
	Clock       clock.Clock
	Rooms       Rooms
	Persister   room.Persister
	RoomMetrics *room.Metrics
	Logger      *slog.Logger
	ServerBuild string
	NewID       func() string
	NewSeed     func() prf.Seed
	NewBotSeed  func() uint64
}

type result struct {
	t   Ticket
	err error
}

type joinReq struct {
	p     Player
	reply chan result // 容量 1：manager 送出時不阻塞
}

// Manager 是單一 goroutine 的配對器；房間的建立也在這個 goroutine。
type Manager struct {
	cfg      Config
	reqs     chan *joinReq
	cancels  chan *joinReq
	drain    chan struct{}
	draining atomic.Bool
	drained  chan struct{} // manager 處理完 Drain 後關閉：之後不會再開房
	done     chan struct{}
	rejected prometheus.Counter

	lobby  []*joinReq
	timer  *time.Timer
	seated map[string]Ticket // player_id → 已分到的座位（房間結束後在開新房時清掉）
}

// New 建立配對器；reg 為 nil 時不註冊指標。
func New(cfg Config, reg prometheus.Registerer) *Manager {
	m := &Manager{
		cfg:      cfg,
		reqs:     make(chan *joinReq),
		cancels:  make(chan *joinReq),
		drain:    make(chan struct{}),
		drained:  make(chan struct{}),
		done:     make(chan struct{}),
		seated:   map[string]Ticket{},
		rejected: prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_match_rejected_total", Help: "配對被拒（容量或關機）"}),
	}
	if reg != nil {
		reg.MustRegister(m.rejected)
	}
	return m
}

// Join 排入配對並等到分到座位；ctx 取消時退出佇列。
func (m *Manager) Join(ctx context.Context, p Player) (Ticket, error) {
	if m.draining.Load() {
		m.rejected.Inc()
		return Ticket{}, ErrShuttingDown
	}
	req := &joinReq{p: p, reply: make(chan result, 1)}
	select {
	case m.reqs <- req:
	case <-m.done:
		return Ticket{}, ErrShuttingDown
	case <-ctx.Done():
		return Ticket{}, fmt.Errorf("join match: %w", ctx.Err())
	}
	select {
	case res := <-req.reply:
		return res.t, res.err
	case <-ctx.Done():
		select {
		case m.cancels <- req:
		case <-m.done:
		}
		// 退出佇列前可能已被分到座位：座位照留（房間把它當離線），請求仍回錯誤；再配對一次會拿回這個座位。
		return Ticket{}, fmt.Errorf("join match: %w", ctx.Err())
	}
}

// Drain 停止接受新配對；排隊中的請求回 ErrShuttingDown（backend.md §8 第 1 步）。
func (m *Manager) Drain() {
	if m.draining.CompareAndSwap(false, true) {
		close(m.drain)
	}
}

// Drained 在 manager 處理完 Drain 後關閉；之後不會再呼叫 Rooms.Start，等房間結束的一方要先等它。
func (m *Manager) Drained() <-chan struct{} { return m.drained }

// Run 是配對迴圈。ctx 同時是房間的生命週期：只在強制關機時取消。
func (m *Manager) Run(ctx context.Context) {
	defer close(m.done)
	drain := m.drain
	defer func() {
		if drain != nil {
			close(m.drained) // 沒經過 Drain 就結束（強制關機）：同樣不會再開房
		}
	}()
	for {
		var fire <-chan time.Time
		if m.timer != nil {
			fire = m.timer.C
		}
		select {
		case <-ctx.Done():
			m.rejectAll(ErrShuttingDown)
			return
		case <-drain:
			drain = nil
			m.rejectAll(ErrShuttingDown)
			close(m.drained)
		case req := <-m.reqs:
			m.admit(ctx, req)
		case req := <-m.cancels:
			m.remove(req)
		case <-fire:
			m.startRoom(ctx)
		}
	}
}

func (m *Manager) admit(ctx context.Context, req *joinReq) {
	if m.draining.Load() {
		m.rejected.Inc()
		req.reply <- result{err: ErrShuttingDown}
		return
	}
	// 已坐在進行中的房間：回原座位，不排隊、不開新房（protocol.md §4）。
	if t, ok := m.seated[req.p.ID]; ok {
		if m.cfg.Rooms.Active(t.RoomID) {
			req.reply <- result{t: t}
			return
		}
		delete(m.seated, req.p.ID)
	}
	for i, q := range m.lobby {
		if q.p.ID == req.p.ID {
			q.reply <- result{err: ErrSuperseded}
			m.lobby[i] = req
			return
		}
	}
	if len(m.lobby) == 0 && m.cfg.Rooms.Count() >= m.cfg.MaxRooms {
		m.rejected.Inc()
		req.reply <- result{err: ErrBusy}
		return
	}
	m.lobby = append(m.lobby, req)
	if len(m.lobby) == 1 {
		m.timer = m.cfg.Clock.NewTimer(m.cfg.Wait)
	}
	if len(m.lobby) == rules.Seats {
		m.startRoom(ctx)
	}
}

func (m *Manager) remove(req *joinReq) {
	for i, q := range m.lobby {
		if q == req {
			m.lobby = append(m.lobby[:i], m.lobby[i+1:]...)
			req.reply <- result{err: context.Canceled}
			break
		}
	}
	if len(m.lobby) == 0 {
		m.stopTimer()
	}
}

func (m *Manager) stopTimer() {
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

func (m *Manager) rejectAll(err error) {
	for _, q := range m.lobby {
		m.rejected.Inc()
		q.reply <- result{err: err}
	}
	m.lobby = m.lobby[:0]
	m.stopTimer()
}

// startRoom 用目前排隊的真人（依抵達順序坐 0、1、…）加 bot 補滿，建立並啟動房間。
func (m *Manager) startRoom(ctx context.Context) {
	m.stopTimer()
	if len(m.lobby) == 0 {
		return
	}
	var seats [rules.Seats]room.Seat
	for i := range seats {
		if i < len(m.lobby) {
			seats[i] = room.Seat{PlayerID: m.lobby[i].p.ID, Name: m.lobby[i].p.Name}
		} else {
			seats[i] = room.Seat{Name: fmt.Sprintf("Bot %d", i+1), IsBot: true}
		}
	}
	roomID, matchID := m.cfg.NewID(), m.cfg.NewID()
	r := room.New(room.Config{
		ID: roomID, MatchID: matchID, Seats: seats, Seed: m.cfg.NewSeed(), BotSeed: m.cfg.NewBotSeed(),
		HelloWait: m.cfg.HelloWait, Clock: m.cfg.Clock, Persister: m.cfg.Persister, Metrics: m.cfg.RoomMetrics,
		Logger: m.cfg.Logger, ServerBuild: m.cfg.ServerBuild,
	})
	m.cfg.Rooms.Start(ctx, r)
	m.cfg.Logger.InfoContext(ctx, "房間建立", "room_id", roomID, "match_id", matchID, "humans", len(m.lobby))
	for id, t := range m.seated {
		if !m.cfg.Rooms.Active(t.RoomID) {
			delete(m.seated, id) // 房間已結束的座位
		}
	}
	for i, q := range m.lobby {
		t := Ticket{RoomID: roomID, MatchID: matchID, Seat: uint8(i)}
		m.seated[q.p.ID] = t
		q.reply <- result{t: t}
	}
	m.lobby = m.lobby[:0]
}
