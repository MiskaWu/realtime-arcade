package sim

import "github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"

// PublicView 把座位 seat 看得到的資訊寫進 out（重複使用 out.Targets 的底層陣列）。
func (s *State) PublicView(seat uint8, out *view.View) {
	out.Tick = s.Tick
	out.Phase = s.Phase
	out.Seat = seat
	out.Chips = s.Ledger.Seats[seat].Chips
	out.NextFireTick = s.Players[seat].NextFireTick
	out.LastClientSeq = s.Players[seat].LastClientSeq
	out.Prices = s.Prices
	out.Targets = out.Targets[:0]
	for i := range s.Targets {
		t := &s.Targets[i]
		out.Targets = append(out.Targets, view.Target{ID: t.ID, Kind: t.Kind, PathID: t.PathID, SpawnTick: t.SpawnTick})
	}
}
