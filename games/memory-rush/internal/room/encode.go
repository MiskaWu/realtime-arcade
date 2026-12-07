package room

import (
	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// decodeClient 解一則上行訊息（握手與讀取迴圈共用）；不是二進位或解不開回 false（protocol.md §5：4003 關線）。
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

// fireInput 把上行的 Fire 原樣轉成模擬輸入：欄位寬度相同、不截斷，合不合法只由 sim 驗證。
func fireInput(seat uint8, f *pb.Fire) sim.FireInput {
	return sim.FireInput{Seat: seat, ClientSeq: f.GetClientSeq(), Angle: f.GetAngle(), Bet: f.GetBet()}
}

// 把 sim 的事件與狀態轉成 proto；只在房間 actor 內呼叫。

func toPBEvent(e *sim.Event) *pb.Event {
	switch e.Type {
	case sim.EvBulletFired:
		return &pb.Event{Kind: &pb.Event_BulletFired{BulletFired: &pb.BulletFired{
			BulletId: e.BulletID, Seat: uint32(e.Seat), ClientSeq: e.ClientSeq, Angle: e.Angle, Bet: e.Bet, FireTick: e.FireTick,
		}}}
	case sim.EvSpawned:
		return &pb.Event{Kind: &pb.Event_Spawned{Spawned: &pb.Spawned{
			TargetId: e.TargetID, Kind: pb.TargetKind(e.Kind), PathId: uint32(e.PathID), SpawnTick: e.SpawnTick,
		}}}
	case sim.EvHit:
		return &pb.Event{Kind: &pb.Event_Hit{Hit: &pb.Hit{
			BulletId: e.BulletID, TargetId: e.TargetID, X: e.X, Y: e.Y, Killed: e.Killed, Payout: e.Payout, Fake: e.Fake,
		}}}
	case sim.EvBulletExpired:
		return &pb.Event{Kind: &pb.Event_BulletExpired{BulletExpired: &pb.BulletExpired{BulletId: e.BulletID}}}
	case sim.EvMarketNews:
		return &pb.Event{Kind: &pb.Event_MarketNews{MarketNews: &pb.MarketNews{
			News: pb.NewsKind(e.News), Kind: pb.TargetKind(e.Kind), MagnitudeBp: e.Magnitude, RampTicks: e.Ramp,
		}}}
	case sim.EvPhaseChanged:
		return phaseEvent(e.Phase)
	}
	return nil
}

func phaseEvent(p rules.Phase) *pb.Event {
	return &pb.Event{Kind: &pb.Event_PhaseChanged{PhaseChanged: &pb.PhaseChanged{Phase: pb.RoomPhase(p)}}}
}

func presenceEvent(seat uint8, connected, isBot bool) *pb.Event {
	return &pb.Event{Kind: &pb.Event_PlayerPresence{PlayerPresence: &pb.PlayerPresence{
		Seat: uint32(seat), Connected: connected, IsBot: isBot,
	}}}
}

func prices(p [rules.NumKinds]uint32) []uint32 { return append([]uint32(nil), p[:]...) }

// snapshot 是目前的完整公開狀態（netcode §8）。
func (r *Room) snapshot() *pb.Snapshot {
	s := r.state
	snap := &pb.Snapshot{
		Tick: s.Tick, Phase: pb.RoomPhase(s.Phase), Prices: prices(s.Prices),
		NextTargetId: s.NextTargetID, NextBulletId: s.NextBulletID, StateHash: s.Hash(),
		Players: make([]*pb.PlayerState, rules.Seats),
	}
	for i := range rules.Seats {
		seat := &s.Ledger.Seats[i]
		p := &s.Players[i]
		snap.Players[i] = &pb.PlayerState{
			Seat: uint32(i), DisplayName: r.cfg.Seats[i].Name, IsBot: p.IsBot, Connected: r.connected(uint8(i)),
			Chips: seat.Chips, Wagered: seat.Wagered, PaidOut: seat.PaidOut,
			InventoryUnits: append([]uint32(nil), seat.Inventory[:]...), LastClientSeq: p.LastClientSeq, NextFireTick: p.NextFireTick,
		}
	}
	for _, t := range s.Targets {
		snap.Targets = append(snap.Targets, &pb.TargetState{Id: t.ID, Kind: pb.TargetKind(t.Kind), PathId: uint32(t.PathID), SpawnTick: t.SpawnTick})
	}
	for _, b := range s.Bullets {
		snap.Bullets = append(snap.Bullets, &pb.BulletState{
			Id: b.ID, Seat: uint32(b.Seat), Bet: uint32(b.Bet), Angle: uint32(b.Angle), FireTick: b.FireTick, ClientSeq: b.ClientSeq,
		})
	}
	return snap
}

// roundResult 是局終結果（game-rules §12）。
func (r *Room) roundResult() *pb.RoundResult {
	s := r.state
	seed := s.Seed()
	res := s.Results()
	out := &pb.RoundResult{
		MatchId: r.cfg.MatchID, Seed: append([]byte(nil), seed[:]...), FinalPrices: prices(s.PriceAt(rules.RoundTicks)),
		FinalStateHash: s.Hash(),
	}
	for i, x := range res {
		out.TotalWagered += x.Wagered
		out.TotalPaidOut += x.PaidOut
		out.Results = append(out.Results, &pb.PlayerResult{
			Seat: uint32(x.Seat), DisplayName: r.cfg.Seats[i].Name, IsBot: x.IsBot, Chips: x.Chips,
			InventoryUnits: append([]uint32(nil), s.Ledger.Seats[i].Inventory[:]...),
			InventoryValue: x.InventoryValue, Score: x.Score, Rank: uint32(x.Rank),
		})
	}
	return out
}
