package sim

import "github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"

// FNV-1a 64 位元參數（netcode §7）。
const (
	fnvOffset = 0xcbf29ce484222325
	fnvPrime  = 0x100000001b3
)

// hasher 逐位元組累積 FNV-1a，不配置記憶體。
type hasher uint64

func (h *hasher) b(v byte) {
	*h = (*h ^ hasher(v)) * fnvPrime
}

func (h *hasher) u16(v uint16) {
	h.b(byte(v))
	h.b(byte(v >> 8))
}

func (h *hasher) u32(v uint32) {
	for i := range 4 {
		h.b(byte(v >> (8 * i)))
	}
}

func (h *hasher) u64(v uint64) {
	for i := range 8 {
		h.b(byte(v >> (8 * i)))
	}
}

// Hash 是公開模擬狀態的 FNV-1a 64 雜湊，位元組排列見 netcode §7（所有整數小端）。
// 只涵蓋每個用戶端都能從公開訊息推導的狀態：last_client_seq 會被只送給開火者的 FireRejected 推進，
// 所以不進雜湊（TestRejectedInputsLeaveNoPublicTrace、lessons L-004）。
func (s *State) Hash() uint64 {
	h := hasher(fnvOffset)
	for _, c := range []byte("MRH2") {
		h.b(c)
	}
	h.u32(s.Tick)
	h.b(byte(s.Phase))
	for i := range s.Players {
		seat := &s.Ledger.Seats[i]
		p := &s.Players[i]
		h.u64(seat.Chips)
		h.u64(seat.Wagered)
		h.u64(seat.PaidOut)
		for k := range rules.NumKinds {
			h.u32(seat.Inventory[k])
		}
		h.u32(p.NextFireTick)
		var flags byte
		if p.IsBot {
			flags |= 1
		}
		h.b(flags)
	}
	h.u32(uint32(len(s.Targets)))
	for i := range s.Targets {
		t := &s.Targets[i]
		h.u32(t.ID)
		h.b(byte(t.Kind))
		h.u16(t.PathID)
		h.u32(t.SpawnTick)
	}
	h.u32(uint32(len(s.Bullets)))
	for i := range s.Bullets {
		b := &s.Bullets[i]
		h.u32(b.ID)
		h.b(b.Seat)
		h.b(b.Bet)
		h.u16(b.Angle)
		h.u32(b.FireTick)
		h.u32(b.ClientSeq)
	}
	for k := range rules.NumKinds {
		h.u32(s.Prices[k])
	}
	h.u32(s.NextTargetID)
	h.u32(s.NextBulletID)
	return uint64(h)
}
