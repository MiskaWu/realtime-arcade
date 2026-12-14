// Package match 負責配對：湊滿 4 人或等滿 MR_MATCH_WAIT_MS 後由 bot 補位，再建立房間（game-rules.md §2 MATCHING）。
package match

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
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
	Drill    string // 演練編號（演練登入才有）；空 = 真人。同一組（真人一組、每個演練各一組）才會同房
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

// lobby 是同一組排隊中的人：drill 為空是真人，否則是那個演練。同一組才會同房。
type lobby struct {
	drill    string
	reqs     []*joinReq
	deadline time.Time // 第一位抵達 + Wait；到了就用 bot 補滿開房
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

	lobbies []*lobby          // 依開組順序；每組的到期時刻 = 開組時刻 + Wait，所以最前面的最早到期
	timer   *time.Timer       // 對準最早到期的那一組
	seated  map[string]Ticket // player_id → 已分到的座位（房間結束後在開新房時清掉）

	drillRooms map[string]struct{} // 演練開的房（還在打的；數名額時清掉已結束的）
}

// DrillRoomShare 是分母：全部演練合計（打著的房加排隊中的組）最多占房間上限的幾分之一，至少 1 間（game-rules §2 MATCHING）。
// 持演練憑證的人用很多個演練編號也占不滿房間，真人照常配對（資安快審，演練那張）。
const DrillRoomShare = 4

func (m *Manager) drillRoomLimit() int { return max(1, m.cfg.MaxRooms/DrillRoomShare) }

// drillRoomsInUse 是還在打的演練房加排隊中的演練組；順手清掉已結束的房。
func (m *Manager) drillRoomsInUse() int {
	n := 0
	for id := range m.drillRooms {
		if !m.cfg.Rooms.Active(id) {
			delete(m.drillRooms, id)
			continue
		}
		n++
	}
	for _, l := range m.lobbies {
		if l.drill != "" {
			n++
		}
	}
	return n
}

// New 建立配對器；reg 為 nil 時不註冊指標。
func New(cfg Config, reg prometheus.Registerer) *Manager {
	m := &Manager{
		cfg:        cfg,
		reqs:       make(chan *joinReq),
		cancels:    make(chan *joinReq),
		drain:      make(chan struct{}),
		drained:    make(chan struct{}),
		done:       make(chan struct{}),
		seated:     map[string]Ticket{},
		drillRooms: map[string]struct{}{},
		rejected:   prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_match_rejected_total", Help: "配對被拒（容量或關機）"}),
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
			m.expire(ctx)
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
	// 玩家編號與演練一一對應（演練身分在伺服器簽的 token 裡），所以同一位玩家只會出現在自己那一組。
	l := m.lobbyOf(req.p.Drill)
	if l != nil {
		for i, q := range l.reqs {
			if q.p.ID == req.p.ID {
				q.reply <- result{err: ErrSuperseded}
				l.reqs[i] = req
				return
			}
		}
	}
	// 每一組排隊中的人都會開一間房：開新的一組之前，連排隊中的組一起算上限。
	if l == nil && m.cfg.Rooms.Count()+len(m.lobbies) >= m.cfg.MaxRooms {
		m.rejected.Inc()
		req.reply <- result{err: ErrBusy}
		return
	}
	if l == nil && req.p.Drill != "" && m.drillRoomsInUse() >= m.drillRoomLimit() {
		m.rejected.Inc()
		req.reply <- result{err: ErrBusy}
		return
	}
	if l == nil {
		l = &lobby{drill: req.p.Drill, deadline: m.cfg.Clock.Now().Add(m.cfg.Wait)}
		m.lobbies = append(m.lobbies, l)
		m.rearm()
	}
	l.reqs = append(l.reqs, req)
	if len(l.reqs) == rules.Seats {
		m.startRoom(ctx, l)
		m.rearm()
	}
}

func (m *Manager) lobbyOf(drill string) *lobby {
	for _, l := range m.lobbies {
		if l.drill == drill {
			return l
		}
	}
	return nil
}

// expire 把到期的組用 bot 補滿開房。
func (m *Manager) expire(ctx context.Context) {
	now := m.cfg.Clock.Now()
	for _, l := range slices.Clone(m.lobbies) {
		if !now.Before(l.deadline) {
			m.startRoom(ctx, l)
		}
	}
	m.rearm()
}

// rearm 把計時器對準最早到期的那一組；沒有人排隊就停掉。
func (m *Manager) rearm() {
	m.stopTimer()
	if len(m.lobbies) > 0 {
		m.timer = m.cfg.Clock.NewTimer(max(m.lobbies[0].deadline.Sub(m.cfg.Clock.Now()), 0))
	}
}

// drop 拿掉一組（開房了或空了）。
func (m *Manager) drop(l *lobby) {
	m.lobbies = slices.DeleteFunc(m.lobbies, func(x *lobby) bool { return x == l })
}

func (m *Manager) remove(req *joinReq) {
	l := m.lobbyOf(req.p.Drill)
	if l == nil {
		return
	}
	for i, q := range l.reqs {
		if q == req {
			l.reqs = slices.Delete(l.reqs, i, i+1)
			req.reply <- result{err: context.Canceled}
			break
		}
	}
	if len(l.reqs) == 0 {
		m.drop(l)
		m.rearm()
	}
}

func (m *Manager) stopTimer() {
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

func (m *Manager) rejectAll(err error) {
	for _, l := range m.lobbies {
		for _, q := range l.reqs {
			m.rejected.Inc()
			q.reply <- result{err: err}
		}
	}
	m.lobbies = nil
	m.stopTimer()
}

// startRoom 用 l 這一組排隊的人（依抵達順序坐 0、1、…）加 bot 補滿，建立並啟動房間；這一組就此拿掉。
// 計時器由呼叫端重新對準。
func (m *Manager) startRoom(ctx context.Context, l *lobby) {
	m.drop(l)
	if len(l.reqs) == 0 {
		return
	}
	var seats [rules.Seats]room.Seat
	for i := range seats {
		if i < len(l.reqs) {
			seats[i] = room.Seat{PlayerID: l.reqs[i].p.ID, Name: l.reqs[i].p.Name}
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
	if l.drill != "" {
		m.drillRooms[roomID] = struct{}{}
	}
	m.cfg.Logger.InfoContext(ctx, "房間建立", "room_id", roomID, "match_id", matchID, "humans", len(l.reqs), "drill", l.drill)
	for id, t := range m.seated {
		if !m.cfg.Rooms.Active(t.RoomID) {
			delete(m.seated, id) // 房間已結束的座位
		}
	}
	for i, q := range l.reqs {
		t := Ticket{RoomID: roomID, MatchID: matchID, Seat: uint8(i)}
		m.seated[q.p.ID] = t
		q.reply <- result{t: t}
	}
}
