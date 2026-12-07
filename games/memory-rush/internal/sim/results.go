package sim

import (
	"cmp"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// Result 是一個座位的局終結果（game-rules §9）。
type Result struct {
	Seat           uint8
	Chips          uint64
	InventoryValue uint64
	Score          uint64
	Rank           uint8 // 1 起算
	Wagered        uint64
	PaidOut        uint64
	IsBot          bool
}

// InventoryValue 是庫存估值：Σ_k (units × M_k × P_k) / 10000，逐 kind 向零截斷。
func InventoryValue(inv, prices [rules.NumKinds]uint32) uint64 {
	var v uint64
	for k := range rules.NumKinds {
		m := rules.Kinds[rules.Kind(k+1)].Multiplier
		v += uint64(inv[k]) * m * uint64(prices[k]) / rules.PriceOne
	}
	return v
}

// Results 依期末 tick 1800 的行情算出四個座位的分數與名次：score 高者在前，同分比 chips，再同比座位小者。
func (s *State) Results() [rules.Seats]Result {
	final := s.market.Prices[rules.RoundTicks]
	var out [rules.Seats]Result
	for i := range out {
		seat := &s.Ledger.Seats[i]
		iv := InventoryValue(seat.Inventory, final)
		out[i] = Result{
			Seat: uint8(i), Chips: seat.Chips, InventoryValue: iv, Score: seat.Chips + iv,
			Wagered: seat.Wagered, PaidOut: seat.PaidOut, IsBot: s.Players[i].IsBot,
		}
	}
	order := out
	slices.SortStableFunc(order[:], func(a, b Result) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Chips, a.Chips); c != 0 {
			return c
		}
		return cmp.Compare(a.Seat, b.Seat)
	})
	for r, res := range order {
		out[res.Seat].Rank = uint8(r + 1)
	}
	return out
}
