// Package room 是房間 actor（backend.md §4）：每房一個 goroutine 擁有全部房間狀態，沒有鎖；
// 連線的讀寫各一個 goroutine，以有界 channel 與 actor 溝通。tick 內的處理順序見 netcode §2–§3。
package room

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// 房間參數（netcode §13）。
const (
	TickInterval  = time.Duration(rules.TickMillis) * time.Millisecond
	InputQueueCap = 256
	hashRingSize  = 200
	// maxCatchUp 是一次喚醒最多補跑的 tick 數（500 ms 的遊戲時間）。過載時不一次補完，
	// 免得 actor 卡在補跑裡、讀不到輸入；落後會留在延遲指標上。
	maxCatchUp = 10
)

// Seat 是座位的身分。
type Seat struct {
	PlayerID string // bot 為空
	Name     string
	IsBot    bool
}

// Outcome 是一局結束後要落庫的內容（room 不 import store，由組裝層轉換）。
type Outcome struct {
	RoomID, MatchID    string
	Seats              [rules.Seats]Seat
	StartedAt, EndedAt time.Time
	Seed, Commit       [32]byte
	FinalHash          uint64
	Results            [rules.Seats]sim.Result
	Replay             *pb.ReplayLog
	Result             *pb.RoundResult
	Ops                opsrec.Records // 營運統計的逐筆紀錄（ops.go）
}

// Persister 接收局終結果。Enqueue 不得阻塞；佇列滿時回 false，房間關線後改走同步寫入（重試規則在實作端）。
type Persister interface {
	Enqueue(o *Outcome) bool
	SaveNow(ctx context.Context, o *Outcome) error
}

// Config 是建立房間的參數。
type Config struct {
	ID, MatchID string
	Seats       [rules.Seats]Seat
	Seed        fairness.Seed
	BotSeed     uint64
	HelloWait   time.Duration
	Clock       clock.Clock
	Persister   Persister
	Metrics     *Metrics
	Logger      *slog.Logger
	ServerBuild string
}

// tickClock 是給 reader goroutine 回 Pong 用的唯讀時間資訊（atomic 發布，不是房間狀態）。
type tickClock struct {
	tick    uint32
	startNs int64 // 該 tick 的 Frame 送出時刻（UnixNano）；開局前為 0
}

// inbound 是 reader 送給 actor 的開火。
type inbound struct {
	c    *conn
	fire *pb.Fire
}

type joinReq struct {
	c     *conn
	reply chan error
}

type leaveReq struct{ c *conn }

type hashReq struct {
	tick  uint32
	reply chan hashResp
}

type hashResp struct {
	hash uint64
	ok   bool
}

// Room 是一間房。
type Room struct {
	cfg     Config
	state   *sim.State
	rec     *replay.Recorder
	bots    [rules.Seats]*botai.Bot
	conns   [rules.Seats]*conn
	view    view.View
	inputs  chan inbound
	ctrl    chan any
	done    chan struct{}
	clockAt atomic.Pointer[tickClock]
	ended   atomic.Bool // closeAll 之後為 true；給其他 goroutine 讀（closed 只給 actor 用）

	pending  []sim.FireInput
	ops      opsCollector // 營運統計的逐筆紀錄（ops.go）；飛行中子彈的押注也從這裡查（RTP 指標）
	presence []*pb.Event
	hashRing [hashRingSize]struct {
		tick uint32
		hash uint64
	}

	// 房間唯一的時間軸（netcode §2）：WAITING、COUNTDOWN 各有截止時刻，開局後 tick n 排在 t0 + n×50 ms。
	// 喚醒時刻一律由這裡算出（nextWake），不另設固定節拍。
	waitUntil      time.Time
	countdownUntil time.Time
	t0             time.Time
	startedAt      time.Time
	closed         bool
	humanSeen      bool // 曾有真人送達 Hello（WAITING 逾時時決定開局或關房）
}

// 錯誤。
var (
	ErrRoomClosed = errors.New("房間已關閉")
	ErrBadSeat    = errors.New("座位不合法")
)

// New 建立房間（還沒開始跑）。
func New(cfg Config) *Room {
	var isBot [rules.Seats]bool
	for i, s := range cfg.Seats {
		isBot[i] = s.IsBot
	}
	r := &Room{
		cfg:    cfg,
		state:  sim.New(cfg.Seed, isBot),
		rec:    replay.NewRecorder(cfg.MatchID, cfg.Seed, isBot, cfg.ServerBuild),
		inputs: make(chan inbound, InputQueueCap),
		ctrl:   make(chan any),
		done:   make(chan struct{}),

		ops: newOpsCollector(cfg.ServerBuild),
	}
	for i, s := range cfg.Seats {
		if s.IsBot {
			r.bots[i] = botai.New(uint8(i), cfg.BotSeed+uint64(i)*0x9e3779b97f4a7c15, botai.Default)
		}
	}
	r.clockAt.Store(&tickClock{})
	return r
}

// ID 回傳房間 id。
func (r *Room) ID() string { return r.cfg.ID }

// Done 在房間結束後關閉。
func (r *Room) Done() <-chan struct{} { return r.done }

// Ended 回報房間是否已關線（之後可能還在同步落庫，Done 還沒關閉）。
func (r *Room) Ended() bool { return r.ended.Load() }

func (r *Room) connected(seat uint8) bool { return r.conns[seat] != nil || r.cfg.Seats[seat].IsBot }

// Run 是 actor 迴圈；回傳時房間已關閉。ctx 只在強制關機時取消（優雅關機時房間打完才結束）。
func (r *Room) Run(ctx context.Context) {
	defer close(r.done)
	m := r.cfg.Metrics
	m.RoomsActive.Inc()
	defer m.RoomsActive.Dec()
	defer func() {
		if p := recover(); p != nil {
			r.cfg.Logger.ErrorContext(ctx, "房間 panic，以 INTERNAL 關閉", "room_id", r.cfg.ID, "panic", fmt.Sprint(p))
			r.closeAll(pb.ErrorCode_ERROR_CODE_INTERNAL, 1011)
		}
	}()
	now := r.cfg.Clock.Now()
	r.waitUntil = now.Add(r.cfg.HelloWait)
	r.maybeStartCountdown(ctx, now)
	// 單次計時器，每次都設在時間軸上的下一個時刻（nextWake）。不用固定節拍的 ticker：
	// 節拍與時間軸是兩條時間，開局那一刻沒對齊時，整局每個 tick 都會固定晚一截（lessons L-012）。
	timer := r.cfg.Clock.NewTimer(r.cfg.HelloWait)
	defer timer.Stop()
	var armed time.Time
	for !r.closed {
		if at, ok := r.nextWake(); ok && !at.Equal(armed) {
			timer.Reset(at.Sub(r.cfg.Clock.Now())) // 已過的時刻會立刻到期：補跑到上限後，下一輪先讓輸入有機會進來
			armed = at
		}
		select {
		case <-ctx.Done():
			r.closeAll(pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN, 1001)
			return
		case in := <-r.inputs:
			r.queueFire(in)
		case c := <-r.ctrl:
			r.handleCtrl(ctx, c)
		case <-timer.C:
			armed = time.Time{}
			r.onTick(ctx, r.cfg.Clock.Now())
		}
	}
}

func (r *Room) handleCtrl(ctx context.Context, c any) {
	switch req := c.(type) {
	case joinReq:
		req.reply <- r.join(ctx, req.c)
	case leaveReq:
		r.leave(req.c)
	case hashReq:
		req.reply <- r.lookupHash(req.tick)
	}
}

// Join 把一條已通過 Hello 的連線交給 actor；actor 會先送 Welcome 與 Snapshot。
func (r *Room) Join(ctx context.Context, c *conn) error {
	req := joinReq{c: c, reply: make(chan error, 1)}
	select {
	case r.ctrl <- req:
	case <-r.done:
		return ErrRoomClosed
	case <-ctx.Done():
		return fmt.Errorf("join: %w", ctx.Err())
	}
	select {
	case err := <-req.reply:
		return err
	case <-r.done:
		return ErrRoomClosed
	}
}

// Leave 通知 actor 連線已斷（reader 結束時呼叫）。
func (r *Room) Leave(c *conn) {
	select {
	case r.ctrl <- leaveReq{c: c}:
	case <-r.done:
	}
}

// HashAt 查詢某 tick 的狀態雜湊（只在測試模式的 /debug/hash 使用）。
func (r *Room) HashAt(ctx context.Context, tick uint32) (uint64, bool) {
	req := hashReq{tick: tick, reply: make(chan hashResp, 1)}
	select {
	case r.ctrl <- req:
	case <-r.done:
		return 0, false
	case <-ctx.Done():
		return 0, false
	}
	select {
	case resp := <-req.reply:
		return resp.hash, resp.ok
	case <-r.done:
		return 0, false
	}
}

// Offer 把開火交給 actor；佇列滿回 false（reader 以 4006 關線）。
func (r *Room) Offer(c *conn, f *pb.Fire) bool {
	select {
	case r.inputs <- inbound{c: c, fire: f}:
		return true
	default:
		r.cfg.Metrics.InputDropped.Inc()
		return false
	}
}

// Clock 回傳 Pong 需要的 (server_tick, tick_elapsed_ms)。
func (r *Room) Clock(now time.Time) (uint32, uint32) {
	tc := r.clockAt.Load()
	if tc.startNs == 0 {
		return 0, 0
	}
	e := now.UnixNano() - tc.startNs
	if e < 0 {
		e = 0
	}
	return tc.tick, uint32(e / int64(time.Millisecond))
}

func (r *Room) join(ctx context.Context, c *conn) error {
	if r.closed {
		return ErrRoomClosed
	}
	if int(c.seat) >= rules.Seats || r.cfg.Seats[c.seat].IsBot {
		return ErrBadSeat
	}
	if old := r.conns[c.seat]; old != nil {
		old.kick(pb.ErrorCode_ERROR_CODE_REPLACED, 4009)
		r.cfg.Metrics.CloseTotal.WithLabelValues("4009").Inc()
	}
	wasConnected := r.conns[c.seat] != nil
	r.conns[c.seat] = c
	r.humanSeen = true
	welcome := &pb.ServerMessage{Payload: &pb.ServerMessage_Welcome{Welcome: &pb.Welcome{
		ProtocolVersion: replay.ProtocolVersion, RulesVersion: rules.RulesVersion, RoomId: r.cfg.ID, MatchId: r.cfg.MatchID,
		Seat: uint32(c.seat), SeedCommit: commitOf(r.cfg.Seed), TickRateHz: rules.TickRateHz, RoundTicks: rules.RoundTicks,
		BossTick: rules.BossTick, ServerBuild: r.cfg.ServerBuild,
	}}}
	r.sendTo(c, welcome, "welcome")
	r.sendTo(c, &pb.ServerMessage{Payload: &pb.ServerMessage_Snapshot{Snapshot: r.snapshot()}}, "snapshot")
	if !wasConnected {
		r.announcePresence(c.seat, true)
	}
	r.cfg.Logger.InfoContext(ctx, "玩家連上", "room_id", r.cfg.ID, "seat", c.seat)
	r.maybeStartCountdown(ctx, r.cfg.Clock.Now())
	return nil
}

func (r *Room) leave(c *conn) {
	if r.conns[c.seat] != c {
		return // 已被新連線取代或已踢掉
	}
	r.conns[c.seat] = nil
	r.announcePresence(c.seat, false)
}

func (r *Room) announcePresence(seat uint8, connected bool) {
	ev := presenceEvent(seat, connected, false)
	if r.state.Phase == rules.PhaseWaiting || r.state.Phase == rules.PhaseCountdown {
		r.broadcastFrame(&pb.Frame{Tick: 0, Events: []*pb.Event{ev}, Prices: prices(r.state.Prices)})
		return
	}
	r.presence = append(r.presence, ev)
}

func commitOf(seed fairness.Seed) []byte {
	c := fairness.Commit(&seed)
	return c[:]
}

// maybeStartCountdown：真人全數連上就進 COUNTDOWN（WAITING 的另一個出口是逾時，見 onTick）。
func (r *Room) maybeStartCountdown(ctx context.Context, now time.Time) {
	if r.state.Phase != rules.PhaseWaiting {
		return
	}
	for i, s := range r.cfg.Seats {
		if !s.IsBot && r.conns[i] == nil {
			return
		}
	}
	r.startCountdown(ctx, now)
}

func (r *Room) startCountdown(ctx context.Context, now time.Time) {
	ev, err := r.state.SetPrePhase(rules.PhaseCountdown)
	if err != nil {
		// 與開局失敗相同：直接關房。留在 WAITING 的話，nextWake 一直是已過的截止時刻，房間會不停空轉。
		r.cfg.Logger.ErrorContext(ctx, "進入倒數失敗", "room_id", r.cfg.ID, "err", err)
		r.closeAll(pb.ErrorCode_ERROR_CODE_INTERNAL, 1011)
		return
	}
	r.countdownUntil = now.Add(time.Duration(rules.CountdownTicks) * TickInterval)
	r.broadcastFrame(&pb.Frame{Tick: 0, Events: []*pb.Event{toPBEvent(&ev)}, Prices: prices(r.state.Prices)})
}

func (r *Room) queueFire(in inbound) {
	if r.conns[in.c.seat] != in.c {
		return // 舊連線殘留的輸入
	}
	if !r.playing() {
		r.sendTo(in.c, rejected(in.fire.GetClientSeq(), rules.RejectNotPlaying), "fire_rejected")
		r.cfg.Metrics.FireTotal.WithLabelValues("not_playing").Inc()
		return
	}
	r.pending = append(r.pending, fireInput(in.c.seat, in.fire))
}

func (r *Room) playing() bool {
	return r.state.Phase == rules.PhasePlaying || r.state.Phase == rules.PhaseBoss
}

func rejected(seq uint32, reason rules.RejectReason) *pb.ServerMessage {
	return &pb.ServerMessage{Payload: &pb.ServerMessage_FireRejected{FireRejected: &pb.FireRejected{
		ClientSeq: seq, Reason: pb.RejectReason(reason),
	}}}
}

// nextWake 是時間軸上的下一個時刻：WAITING、COUNTDOWN 的截止時刻，或下一個 tick 的排程時刻。
// ok 為 false 表示不用再醒（結算在最後一個 tick 裡同步完成）。
func (r *Room) nextWake() (time.Time, bool) {
	switch r.state.Phase {
	case rules.PhaseWaiting:
		return r.waitUntil, true
	case rules.PhaseCountdown:
		return r.countdownUntil, true
	case rules.PhasePlaying, rules.PhaseBoss:
		return r.tickAt(r.state.Tick + 1), true
	case rules.PhaseSettling, rules.PhaseClosed:
	}
	return time.Time{}, false
}

// tickAt 是 tick 的排程時刻。
func (r *Room) tickAt(tick uint32) time.Time {
	return r.t0.Add(time.Duration(tick) * TickInterval)
}

// onTick 處理時間軸上到期的事。now 是醒來的實際時刻；每一段等待都比對截止時刻，不數喚醒次數（lessons L-012）。
func (r *Room) onTick(ctx context.Context, now time.Time) {
	switch r.state.Phase {
	case rules.PhaseWaiting:
		if now.Before(r.waitUntil) {
			return
		}
		if !r.humanSeen {
			// 等滿 HelloWait 都沒有真人連上：不開局、不落庫（game-rules.md §2 WAITING）。
			r.cfg.Logger.InfoContext(ctx, "沒有真人連上，關閉房間", "room_id", r.cfg.ID, "match_id", r.cfg.MatchID)
			r.closeAll(0, 1000)
			return
		}
		r.startCountdown(ctx, now)
		return
	case rules.PhaseCountdown:
		if now.Before(r.countdownUntil) {
			return
		}
		r.begin(ctx, now)
		return
	case rules.PhasePlaying, rules.PhaseBoss, rules.PhaseSettling, rules.PhaseClosed:
		// 往下：進行中的階段補足到期的 tick；結算與關閉由下面的 playing() 擋掉。
	}
	// 房間忙過時，醒來可能已過了好幾個 tick 的排程時刻：依序補跑（netcode §2）。只跑一個的話，
	// 整局在牆上時間被拉長、用戶端估的伺服器時鐘被迫跳動。計時器不會早醒，所以到期的判斷是精確的。
	for range maxCatchUp {
		if !r.playing() {
			return
		}
		expected := r.tickAt(r.state.Tick + 1)
		if expected.After(now) {
			return
		}
		start := r.cfg.Clock.Now()
		r.cfg.Metrics.TickLateness.Observe(max(now.Sub(expected), 0).Seconds())
		r.step(ctx, now)
		r.cfg.Metrics.TickDuration.Observe(r.cfg.Clock.Now().Sub(start).Seconds())
	}
}

func (r *Room) begin(ctx context.Context, now time.Time) {
	ev, err := r.state.Begin()
	if err != nil {
		r.cfg.Logger.ErrorContext(ctx, "開局失敗", "room_id", r.cfg.ID, "err", err)
		r.closeAll(pb.ErrorCode_ERROR_CODE_INTERNAL, 1011)
		return
	}
	r.t0, r.startedAt = now, now
	r.ops.begin(now)
	r.rec.After(r.state)
	r.recordHash()
	r.publishClock(now)
	r.broadcastFrame(&pb.Frame{Tick: 0, Events: []*pb.Event{toPBEvent(&ev)}, Prices: prices(r.state.Prices)})
	r.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_Snapshot{Snapshot: r.snapshot()}}, "snapshot")
}

func (r *Room) publishClock(now time.Time) {
	r.clockAt.Store(&tickClock{tick: r.state.Tick, startNs: now.UnixNano()})
}

func (r *Room) step(ctx context.Context, now time.Time) {
	// bot 與真人走完全相同的驗證；bot 的輸入一樣進重播紀錄（game-rules §11）。
	for i, b := range r.bots {
		if b == nil {
			continue
		}
		r.state.PublicView(uint8(i), &r.view)
		if f, ok := b.Decide(&r.view); ok {
			r.pending = append(r.pending, sim.FireInput{Seat: uint8(i), ClientSeq: f.ClientSeq, Angle: f.Angle, Bet: f.Bet})
		}
	}
	tick := r.state.Tick
	res, err := r.state.Step(r.pending)
	if err != nil {
		r.cfg.Logger.ErrorContext(ctx, "Step 失敗", "room_id", r.cfg.ID, "tick", tick, "err", err)
		r.closeAll(pb.ErrorCode_ERROR_CODE_INTERNAL, 1011)
		return
	}
	r.rec.Inputs(tick, r.pending)
	r.rec.After(r.state)
	r.pending = r.pending[:0]
	for _, rj := range res.Rejects {
		r.cfg.Metrics.FireTotal.WithLabelValues(rejectLabel(rj.Reason)).Inc()
		// 拒絕回給該座位目前的連線；重連後收到不認得的序號，用戶端忽略即可。
		if c := r.conns[rj.Seat]; c != nil {
			r.sendTo(c, rejected(rj.ClientSeq, rj.Reason), "fire_rejected")
		}
	}
	r.ops.postings(res.Postings, res.Tick)
	frame := &pb.Frame{Tick: res.Tick, Prices: prices(res.Prices), Events: make([]*pb.Event, 0, len(res.Events)+len(r.presence))}
	for i := range res.Events {
		e := &res.Events[i]
		bet := r.ops.event(e, res.Tick)
		switch e.Type {
		case sim.EvBulletFired:
			r.cfg.Metrics.FireTotal.WithLabelValues("accepted").Inc()
		case sim.EvHit:
			r.cfg.Metrics.SettleHit(uint8(bet), e.Payout) // 合法押注只有 1、2、5（rules.ValidBet），放得進 uint8
		case sim.EvBulletExpired, sim.EvSpawned, sim.EvMarketNews, sim.EvPhaseChanged:
			// 只轉送，不計指標。
		}
		frame.Events = append(frame.Events, toPBEvent(e))
	}
	frame.Events = append(frame.Events, r.presence...)
	r.presence = r.presence[:0]
	r.recordHash()
	r.publishClock(now)
	r.broadcastFrame(frame)
	if res.Tick%rules.SnapshotInterval == 0 {
		r.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_Snapshot{Snapshot: r.snapshot()}}, "snapshot")
	}
	if r.state.Done() {
		r.finish(ctx, now)
	}
}

func rejectLabel(r rules.RejectReason) string {
	return pb.RejectReason(r).String()
}

func (r *Room) recordHash() {
	slot := &r.hashRing[r.state.Tick%hashRingSize]
	slot.tick, slot.hash = r.state.Tick, r.state.Hash()
}

func (r *Room) lookupHash(tick uint32) hashResp {
	slot := r.hashRing[tick%hashRingSize]
	if slot.tick != tick || (tick == 0 && slot.hash == 0) {
		return hashResp{}
	}
	return hashResp{hash: slot.hash, ok: true}
}

func (r *Room) finish(ctx context.Context, now time.Time) {
	result := r.roundResult()
	r.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_RoundResult{RoundResult: result}}, "round_result")
	log := r.rec.Finish(r.state)
	out := &Outcome{
		RoomID: r.cfg.ID, MatchID: r.cfg.MatchID, Seats: r.cfg.Seats, StartedAt: r.startedAt, EndedAt: now,
		Seed: r.cfg.Seed, Commit: fairness.Commit(&r.cfg.Seed), FinalHash: r.state.Hash(), Results: r.state.Results(),
		Replay: log, Result: result, Ops: r.ops.recs,
	}
	r.cfg.Logger.InfoContext(ctx, "一局結束", "room_id", r.cfg.ID, "match_id", r.cfg.MatchID,
		"final_hash", fmt.Sprintf("%016x", out.FinalHash))
	// 結算已送出，先關線，玩家不必等資料庫。
	r.closeAll(0, 1000)
	if p := r.cfg.Persister; p != nil && !p.Enqueue(out) {
		// 落庫佇列滿：丟掉重播，局終結果同步寫入（backend.md §4）。重試、計數、記錄都在落庫器裡。
		out.Replay = nil
		_ = p.SaveNow(context.WithoutCancel(ctx), out) // 失敗已由落庫器計數與記錄（match_id 對得回上面那行）
	}
}

// closeAll 關閉所有連線：code 為 0 表示正常結束（先送完佇列再 1000 關線）。
func (r *Room) closeAll(code pb.ErrorCode, status int) {
	for i, c := range r.conns {
		if c == nil {
			continue
		}
		if code == 0 {
			c.finish()
		} else {
			c.kick(code, status)
		}
		r.cfg.Metrics.CloseTotal.WithLabelValues(statusLabel(status)).Inc()
		r.conns[i] = nil
	}
	r.closed = true
	r.ended.Store(true)
}

// encode 編碼一則下行訊息；超過設計上界 8 KiB 視為程式錯誤（protocol.md §5）。
func (r *Room) encode(msg *pb.ServerMessage, typ string) []byte {
	b, err := proto.Marshal(msg)
	if err != nil || len(b) > 8<<10 {
		panic(fmt.Sprintf("編碼 %s 失敗或超過 8 KiB：len=%d err=%v", typ, len(b), err))
	}
	r.cfg.Metrics.FrameBytes.WithLabelValues(typ).Observe(float64(len(b)))
	return b
}

func (r *Room) broadcastFrame(f *pb.Frame) {
	r.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_Frame{Frame: f}}, "frame")
}

// broadcast 編碼一次，全房共用同一份位元組；寫佇列滿的連線直接踢掉（netcode §9）。
func (r *Room) broadcast(msg *pb.ServerMessage, typ string) {
	b := r.encode(msg, typ)
	for i, c := range r.conns {
		if c != nil && !c.offer(b) {
			r.kickSlow(uint8(i))
		}
	}
}

func (r *Room) sendTo(c *conn, msg *pb.ServerMessage, typ string) {
	if !c.offer(r.encode(msg, typ)) {
		r.kickSlow(c.seat)
	}
}

func (r *Room) kickSlow(seat uint8) {
	c := r.conns[seat]
	if c == nil {
		return
	}
	c.kick(pb.ErrorCode_ERROR_CODE_SLOW_CONSUMER, 4008)
	r.cfg.Metrics.SlowConsumer.Inc()
	r.cfg.Metrics.CloseTotal.WithLabelValues("4008").Inc()
	r.conns[seat] = nil
	r.announcePresence(seat, false)
}

// Seats 回傳座位身分（建立後不變，可在任何 goroutine 讀）。
func (r *Room) Seats() [rules.Seats]Seat { return r.cfg.Seats }
