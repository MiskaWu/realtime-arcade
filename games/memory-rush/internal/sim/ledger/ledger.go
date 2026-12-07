// Package ledger 是籌碼帳本（game-rules §10）。它不得 import sim/market：行情不影響籌碼（定理 4，depguard 強制）。
package ledger

import (
	"errors"
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// Seat 是單一座位的帳。
type Seat struct {
	Chips     uint64
	Wagered   uint64 // 已結算押注（命中才算）
	PaidOut   uint64
	Inventory [rules.NumKinds]uint32 // 庫存單位，索引 = Kind - 1
}

// Ledger 是全房的帳本。不變量：Σ Chips + Escrow + House = TotalChips；Chips ≥ 0（型別保證）。
type Ledger struct {
	Seats  [rules.Seats]Seat
	Escrow uint64 // 飛行中子彈押注總和
	House  int64  // 已結算押注 − 派彩，可為負
}

// New 建立起始帳本：每人 StartingChips。
func New() Ledger {
	var l Ledger
	for i := range l.Seats {
		l.Seats[i].Chips = rules.StartingChips
	}
	return l
}

// CanAfford 回報座位是否付得起押注。
func (l *Ledger) CanAfford(seat uint8, bet uint64) bool { return l.Seats[seat].Chips >= bet }

// Fire 開火：chips −= b，escrow += b。呼叫前必須先確認 CanAfford。
func (l *Ledger) Fire(seat uint8, bet uint64) {
	l.Seats[seat].Chips -= bet
	l.Escrow += bet
}

// Miss 結算命中但未擊殺（或擊殺假貨）：escrow −= b，house += b；押注計入 wagered。
func (l *Ledger) Miss(seat uint8, bet uint64) {
	l.Escrow -= bet
	l.House += int64(bet)
	l.Seats[seat].Wagered += bet
}

// Kill 結算真擊殺：escrow −= b，house += b − bM，chips += bM，庫存 += b。回傳派彩。
func (l *Ledger) Kill(seat uint8, bet uint64, kind rules.Kind) uint64 {
	payout := bet * rules.Kinds[kind].Multiplier
	l.Escrow -= bet
	l.House += int64(bet) - int64(payout)
	s := &l.Seats[seat]
	s.Chips += payout
	s.Wagered += bet
	s.PaidOut += payout
	s.Inventory[kind-1] += uint32(bet)
	return payout
}

// Refund 退還逾時或局終仍在飛的子彈：escrow −= b，chips += b；不計入 wagered。
func (l *Ledger) Refund(seat uint8, bet uint64) {
	l.Escrow -= bet
	l.Seats[seat].Chips += bet
}

// ErrNotConserved 表示定理 1 被違反。
var ErrNotConserved = errors.New("籌碼不守恆")

// Check 驗證定理 1：Σ chips + escrow + house = TotalChips。
func (l *Ledger) Check() error {
	var sum int64
	for i := range l.Seats {
		sum += int64(l.Seats[i].Chips)
	}
	sum += int64(l.Escrow) + l.House
	if sum != rules.TotalChips {
		return fmt.Errorf("chips+escrow+house 總和=%d: %w", sum, ErrNotConserved)
	}
	return nil
}
