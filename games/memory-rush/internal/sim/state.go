// Package sim 是純函式模擬：(seed, 輸入序列) → 狀態。零 I/O、零時鐘、零 goroutine、零浮點（憲法第 2 條）。
// 一個 tick 的規範處理順序見 games/memory-rush/docs/spec/netcode.md §2；規則數值見 games/memory-rush/docs/spec/game-rules.md 與 games/memory-rush/internal/sim/rules。
package sim

import (
	"errors"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/market"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// Target 是場上目標物；位置由 (PathID, SpawnTick, tick) 決定，不存。
type Target struct {
	ID        uint32
	Kind      rules.Kind
	PathID    uint16
	SpawnTick uint32
}

// Bullet 是飛行中子彈；位置由 (Seat, Angle, FireTick, tick) 決定，不存。
type Bullet struct {
	ID        uint32
	Seat      uint8
	Bet       uint8
	Angle     uint16
	FireTick  uint32
	ClientSeq uint32
}

// Player 是座位上除了帳本以外的模擬狀態。
type Player struct {
	LastClientSeq uint32
	NextFireTick  uint32
	IsBot         bool
}

// FireInput 是一則開火輸入（已由 room 標好座位）。
type FireInput struct {
	Seat      uint8
	ClientSeq uint32
	Angle     uint32
	Bet       uint32
}

// Reject 是被拒絕的開火（只回給開火者，不進 Frame）。
type Reject struct {
	Seat      uint8
	ClientSeq uint32
	Reason    rules.RejectReason
}

// EventType 對應 proto Event 的 oneof 成員。
type EventType uint8

// 事件種類。
const (
	EvBulletFired   EventType = 1
	EvSpawned       EventType = 2
	EvHit           EventType = 3
	EvBulletExpired EventType = 4
	EvMarketNews    EventType = 5
	EvPhaseChanged  EventType = 6
)

// Event 是攤平的事件；依 Type 讀對應欄位。
type Event struct {
	Type EventType
	// BulletFired / Hit / BulletExpired
	BulletID  uint32
	Seat      uint8
	ClientSeq uint32
	Angle     uint32
	Bet       uint32
	FireTick  uint32
	// Spawned / Hit
	TargetID  uint32
	Kind      rules.Kind
	PathID    uint16
	SpawnTick uint32
	// Hit
	X, Y   int32
	Killed bool
	Payout uint64
	Fake   bool
	// MarketNews
	News      rules.NewsKind
	Magnitude uint32
	Ramp      uint32
	// PhaseChanged
	Phase rules.Phase
}

// State 是一局的完整模擬狀態。除了種子與預先算好的行情，全部欄位都是公開狀態（netcode §7）。
type State struct {
	seed   prf.Seed
	market *market.Curve

	Tick    uint32
	Phase   rules.Phase
	Ledger  ledger.Ledger
	Players [rules.Seats]Player
	Targets []Target // 依 ID 遞增
	Bullets []Bullet // 依 ID 遞增
	Prices  [rules.NumKinds]uint32

	NextTargetID uint32
	NextBulletID uint32

	// 重複使用的輸出緩衝（Step 穩態零配置）。
	events  []Event
	rejects []Reject
	tmotion []targetMotion // 與 Targets 平行：本 tick 的起訖位置與命中半徑
}

// 預先配置的容量；超過時 append 會成長（只在極端情況）。
const (
	targetCap = 512
	bulletCap = 512
	eventCap  = 256
)

// New 建立一局，處於 WAITING、tick 0。
func New(seed prf.Seed, isBot [rules.Seats]bool) *State {
	s := &State{
		seed:         seed,
		market:       market.Build(&seed),
		Phase:        rules.PhaseWaiting,
		Ledger:       ledger.New(),
		Targets:      make([]Target, 0, targetCap),
		Bullets:      make([]Bullet, 0, bulletCap),
		NextTargetID: 1,
		NextBulletID: 1,
		events:       make([]Event, 0, eventCap),
		tmotion:      make([]targetMotion, 0, targetCap),
		rejects:      make([]Reject, 0, 64),
	}
	for i := range s.Players {
		s.Players[i].IsBot = isBot[i]
	}
	s.Prices = s.market.Prices[0]
	return s
}

// Seed 回傳種子（只給 room 在局終公開、給重播使用）。
func (s *State) Seed() prf.Seed { return s.seed }

// MarketEvents 回傳本局行情事件（局終驗牌、測試用）。
func (s *State) MarketEvents() []market.Event { return s.market.Events }

// PriceAt 回傳 tick t 的行情。
func (s *State) PriceAt(t uint32) [rules.NumKinds]uint32 { return s.market.Prices[t] }

// ErrBadPhase 表示在不允許的階段呼叫。
var ErrBadPhase = errors.New("目前階段不允許此操作")

// SetPrePhase 只用於開局前（WAITING → COUNTDOWN）；回傳 PhaseChanged 事件。
func (s *State) SetPrePhase(p rules.Phase) (Event, error) {
	if s.Tick != 0 || (s.Phase != rules.PhaseWaiting && s.Phase != rules.PhaseCountdown) ||
		(p != rules.PhaseWaiting && p != rules.PhaseCountdown) {
		return Event{}, ErrBadPhase
	}
	s.Phase = p
	return Event{Type: EvPhaseChanged, Phase: p}, nil
}

// Begin 在 tick 0 進入 PLAYING；回傳 PhaseChanged 事件（room 以 Frame{tick=0} 廣播）。
func (s *State) Begin() (Event, error) {
	if s.Tick != 0 || (s.Phase != rules.PhaseWaiting && s.Phase != rules.PhaseCountdown) {
		return Event{}, ErrBadPhase
	}
	s.Phase = rules.PhasePlaying
	return Event{Type: EvPhaseChanged, Phase: rules.PhasePlaying}, nil
}

// Done 回報這局是否已結算。
func (s *State) Done() bool { return s.Phase == rules.PhaseSettling || s.Phase == rules.PhaseClosed }
