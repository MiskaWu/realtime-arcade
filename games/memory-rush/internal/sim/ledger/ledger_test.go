package ledger

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// 每一個動作都在籌碼帳裡記一筆分錄（營運統計的帳本那一側，platform/opsmetrics/SPEC.md §6.3 分錄種類表），
// 帶結算鍵的局內部分（座位、用戶端序號）；金額就是這個動作搬動的籌碼。
func TestEveryMoveIsJournaled(t *testing.T) {
	l := New()
	l.Fire(1, 7, 3)
	l.Fire(2, 8, 4)
	l.Fire(1, 9, 5)
	l.Fire(3, 10, 6)
	payout := l.Kill(1, 7, 3, rules.KindSSD)
	l.Miss(2, 8, 4)
	l.Refund(1, 9, 5)
	l.Miss(3, 10, 6) // 擊殺假貨也走 Miss：玩家輸

	want := []Posting{
		{Kind: PostWager, Seat: 1, ClientSeq: 7, Amount: 3},
		{Kind: PostWager, Seat: 2, ClientSeq: 8, Amount: 4},
		{Kind: PostWager, Seat: 1, ClientSeq: 9, Amount: 5},
		{Kind: PostWager, Seat: 3, ClientSeq: 10, Amount: 6},
		{Kind: PostPayout, Seat: 1, ClientSeq: 7, Amount: payout},
		{Kind: PostLose, Seat: 2, ClientSeq: 8, Amount: 4},
		{Kind: PostRefund, Seat: 1, ClientSeq: 9, Amount: 5},
		{Kind: PostLose, Seat: 3, ClientSeq: 10, Amount: 6},
	}
	if payout != 3*rules.Kinds[rules.KindSSD].Multiplier {
		t.Fatalf("派彩 %d，應為押注 × 倍率", payout)
	}
	if len(l.Journal) != len(want) {
		t.Fatalf("分錄 %d 筆，應為 %d 筆：%+v", len(l.Journal), len(want), l.Journal)
	}
	for i := range want {
		if l.Journal[i] != want[i] {
			t.Errorf("第 %d 筆：%+v，應為 %+v", i, l.Journal[i], want[i])
		}
	}
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
}

// 分錄的加總和座位帳上的總額是兩條路徑，必須對得上：押注分錄 − 退款分錄 = 已結算押注，派彩分錄 = 派彩。
func TestJournalAgreesWithSeatTotals(t *testing.T) {
	l := New()
	for seq := uint32(1); seq <= 40; seq++ {
		seat := uint8(seq % rules.Seats)
		bet := uint64(seq%5 + 1)
		l.Fire(seat, seq, bet)
		switch seq % 4 {
		case 0:
			l.Kill(seat, seq, bet, rules.KindMemoryCard)
		case 1:
			l.Miss(seat, seq, bet)
		default:
			l.Refund(seat, seq, bet)
		}
	}
	var wagered, paid [rules.Seats]uint64
	for _, p := range l.Journal {
		switch p.Kind {
		case PostWager:
			wagered[p.Seat] += p.Amount
		case PostRefund:
			wagered[p.Seat] -= p.Amount
		case PostPayout:
			paid[p.Seat] += p.Amount
		case PostLose:
		}
	}
	for i := range l.Seats {
		if wagered[i] != l.Seats[i].Wagered || paid[i] != l.Seats[i].PaidOut {
			t.Errorf("座位 %d：分錄 押注 %d 派彩 %d，座位帳 押注 %d 派彩 %d", i, wagered[i], paid[i], l.Seats[i].Wagered, l.Seats[i].PaidOut)
		}
	}
}
