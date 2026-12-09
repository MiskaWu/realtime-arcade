package sim

import (
	"cmp"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/combat"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/spawn"
)

// StepResult 是一個 tick 的輸出。切片指向 State 內部緩衝，下一次 Step 前有效。
type StepResult struct {
	Tick    uint32 // 本 tick 結束後的 tick（= Frame.tick）
	Events  []Event
	Rejects []Reject
	Prices  [rules.NumKinds]uint32
	// Postings 是籌碼帳這一步的分錄（ledger.Ledger.Journal），營運統計的帳本那一側；不影響任何結果。
	Postings []ledger.Posting
}

// Step 把狀態從 tick t 推進到 t+1，依 netcode §2 的規範順序。inputs 會被就地排序。
func (s *State) Step(inputs []FireInput) (StepResult, error) {
	if s.Phase != rules.PhasePlaying && s.Phase != rules.PhaseBoss {
		return StepResult{}, ErrBadPhase
	}
	t := s.Tick
	s.events = s.events[:0]
	s.rejects = s.rejects[:0]
	s.Ledger.Journal = s.Ledger.Journal[:0]

	s.applyInputs(t, inputs)
	s.spawnTargets(t)
	s.moveAndHit(t)
	s.expire(t)

	// 5. 行情
	next := t + 1
	s.Prices = s.market.Prices[next]
	for _, e := range s.market.Events {
		if e.Start == next {
			s.events = append(s.events, Event{
				Type: EvMarketNews, News: e.News, Kind: e.Kind,
				Magnitude: uint32(e.Magnitude), Ramp: rules.MarketRampTicks,
			})
		}
	}

	// 6. 階段
	switch next {
	case rules.BossTick:
		s.Phase = rules.PhaseBoss
		s.events = append(s.events, Event{Type: EvPhaseChanged, Phase: rules.PhaseBoss})
	case rules.RoundTicks:
		for i := range s.Bullets {
			b := &s.Bullets[i]
			s.Ledger.Refund(b.Seat, b.ClientSeq, uint64(b.Bet))
			s.events = append(s.events, Event{Type: EvBulletExpired, BulletID: b.ID})
		}
		s.Bullets = s.Bullets[:0]
		s.Phase = rules.PhaseSettling
		s.events = append(s.events, Event{Type: EvPhaseChanged, Phase: rules.PhaseSettling})
	}

	// 7.
	s.Tick = next
	return StepResult{Tick: next, Events: s.events, Rejects: s.rejects, Prices: s.Prices, Postings: s.Ledger.Journal}, nil
}

func compareInputs(a, b FireInput) int {
	if c := cmp.Compare(a.Seat, b.Seat); c != 0 {
		return c
	}
	return cmp.Compare(a.ClientSeq, b.ClientSeq)
}

// SortInputs 依 (seat, client_seq) 遞增排序，即 Step 實際套用的順序（重播紀錄也用這個順序）。
func SortInputs(inputs []FireInput) { slices.SortStableFunc(inputs, compareInputs) }

// 1. 輸入
func (s *State) applyInputs(t uint32, inputs []FireInput) {
	SortInputs(inputs)
	for _, in := range inputs {
		if int(in.Seat) >= rules.Seats {
			continue
		}
		p := &s.Players[in.Seat]
		reason, ok := s.validate(t, in)
		if reason != rules.RejectStaleSeq {
			p.LastClientSeq = in.ClientSeq
		}
		if !ok {
			s.rejects = append(s.rejects, Reject{Seat: in.Seat, ClientSeq: in.ClientSeq, Reason: reason})
			continue
		}
		bet := uint64(in.Bet)
		s.Ledger.Fire(in.Seat, in.ClientSeq, bet)
		p.NextFireTick = t + rules.FireCooldown
		b := Bullet{
			ID: s.NextBulletID, Seat: in.Seat, Bet: uint8(in.Bet), Angle: uint16(in.Angle),
			FireTick: t, ClientSeq: in.ClientSeq,
		}
		s.NextBulletID++
		s.Bullets = append(s.Bullets, b)
		s.events = append(s.events, Event{
			Type: EvBulletFired, BulletID: b.ID, Seat: b.Seat, ClientSeq: b.ClientSeq,
			Angle: in.Angle, Bet: in.Bet, FireTick: t,
		})
	}
}

// validate 依固定順序檢查 game-rules §4 的條件，回傳第一個不成立的原因。
func (s *State) validate(t uint32, in FireInput) (rules.RejectReason, bool) {
	p := &s.Players[in.Seat]
	switch {
	case s.Phase != rules.PhasePlaying && s.Phase != rules.PhaseBoss:
		return rules.RejectNotPlaying, false
	case in.ClientSeq <= p.LastClientSeq:
		return rules.RejectStaleSeq, false
	case !rules.ValidBet(in.Bet):
		return rules.RejectInvalidBet, false
	case in.Angle >= rules.AngleUnits || !geom.AngleValid(in.Seat, in.Angle):
		return rules.RejectInvalidAngle, false
	case t < p.NextFireTick:
		return rules.RejectRateLimited, false
	case !s.Ledger.CanAfford(in.Seat, uint64(in.Bet)):
		return rules.RejectInsufficientChips, false
	}
	return 0, true
}

// 2. 生成
func (s *State) spawnTargets(t uint32) {
	var buf [spawn.MaxPerTick]spawn.Spawn
	n := spawn.At(&s.seed, t, &buf)
	for i := range n {
		sp := buf[i]
		tg := Target{ID: s.NextTargetID, Kind: sp.Kind, PathID: sp.PathID, SpawnTick: t}
		s.NextTargetID++
		s.Targets = append(s.Targets, tg)
		s.events = append(s.events, Event{
			Type: EvSpawned, TargetID: tg.ID, Kind: tg.Kind, PathID: tg.PathID, SpawnTick: t,
		})
	}
}

// targetMotion 是目標在 [t, t+1] 的起訖位置與命中半徑；每 tick 每個目標只算一次。
type targetMotion struct {
	t0, t1 geom.Point
	r      int64
}

// 3. 移動與命中：子彈依 ID 遞增逐顆處理，對此刻仍存活的目標掃掠，取最早命中者立即結算。
func (s *State) moveAndHit(t uint32) {
	s.tmotion = s.tmotion[:0]
	for i := range s.Targets {
		tg := &s.Targets[i]
		age := int64(t) - int64(tg.SpawnTick)
		s.tmotion = append(s.tmotion, targetMotion{
			t0: geom.TargetPos(tg.PathID, tg.Kind, age),
			t1: geom.TargetPos(tg.PathID, tg.Kind, age+1),
			r:  combat.HitRadius(tg.Kind),
		})
	}
	keep := s.Bullets[:0]
	for bi := range s.Bullets {
		b := s.Bullets[bi]
		if !s.hit(t, &b) {
			keep = append(keep, b)
		}
	}
	s.Bullets = keep
}

func (s *State) hit(t uint32, b *Bullet) bool {
	var pieces [3]combat.Piece
	np := combat.Pieces(b.Seat, uint32(b.Angle), int64(t)-int64(b.FireTick), &pieces)
	best := combat.NoHit
	bestTarget := -1
	var bestPiece int
	for ti := range s.tmotion {
		m := &s.tmotion[ti]
		for pi := range np {
			h := combat.Sweep(&pieces[pi], m.t0, m.t1, m.r)
			if h == combat.NoHit {
				continue
			}
			// 取最早；同時間取 target_id 最小（Targets 依 ID 遞增，先出現者較小）。
			if best == combat.NoHit || h < best {
				best, bestTarget, bestPiece = h, ti, pi
			}
			break // 同一目標只需最早的段
		}
	}
	if bestTarget < 0 {
		return false
	}
	tg := s.Targets[bestTarget]
	pt := combat.PointAt(&pieces[bestPiece], best)
	bet := uint64(b.Bet)
	var fakePPM uint64
	if tg.Kind == rules.KindRefurb {
		fakePPM = combat.FakePPM(&s.seed, tg.ID)
	}
	outcome := combat.Settle(combat.RollPPM(&s.seed, b.ID), fakePPM, tg.Kind)
	var payout uint64
	switch outcome {
	case combat.Miss, combat.Fake:
		s.Ledger.Miss(b.Seat, b.ClientSeq, bet)
	case combat.Kill:
		payout = s.Ledger.Kill(b.Seat, b.ClientSeq, bet, tg.Kind)
	}
	killed, fake := outcome != combat.Miss, outcome == combat.Fake
	if killed {
		s.Targets = slices.Delete(s.Targets, bestTarget, bestTarget+1)
		s.tmotion = slices.Delete(s.tmotion, bestTarget, bestTarget+1)
	}
	s.events = append(s.events, Event{
		Type: EvHit, BulletID: b.ID, TargetID: tg.ID,
		X: int32(pt.X), Y: int32(pt.Y),
		Killed: killed, Payout: payout, Fake: fake,
	})
	return true
}

// 4. 到期：子彈年齡達壽命退還；目標年齡達路徑時長靜默移除。
func (s *State) expire(t uint32) {
	next := int64(t) + 1
	keep := s.Bullets[:0]
	for _, b := range s.Bullets {
		if next-int64(b.FireTick) >= rules.BulletLifetime {
			s.Ledger.Refund(b.Seat, b.ClientSeq, uint64(b.Bet))
			s.events = append(s.events, Event{Type: EvBulletExpired, BulletID: b.ID})
			continue
		}
		keep = append(keep, b)
	}
	s.Bullets = keep
	tkeep := s.Targets[:0]
	for _, tg := range s.Targets {
		if next-int64(tg.SpawnTick) >= rules.Kinds[tg.Kind].PathTicks {
			continue
		}
		tkeep = append(tkeep, tg)
	}
	s.Targets = tkeep
}
