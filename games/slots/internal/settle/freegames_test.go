package settle

import (
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// bonusStep：第 1 輪停在 BAR 時送兩轉免費遊戲，每轉付 BAR 三連 180 倍（已乘倍數）。
type bonusStep struct{}

func (bonusStep) Apply(s *sim.Spin) error {
	if s.At(0, 0) != 1 {
		return nil
	}
	for i := range 2 {
		s.AddSub(sim.Sub{Stops: []int{i, 2, 2}, Window: []sim.Symbol{0, 1, 1}, Wins: []sim.Win{{Symbol: 1, Count: 3, Multiplier: 180}}})
	}
	return nil
}

// game-rules §9.1：局紀錄帶著每一轉的轉次、停點、盤面與贏分（符號 id、贏分 = 倍數 × 線注），
// 總贏分含全部子局，一次結算、一筆派彩分錄；沒觸發的局子局是空的。
func TestRoundRecordsFreeSpins(t *testing.T) {
	t.Parallel()
	store := NewMemory(1 << 20)
	s, err := New(Config{
		Versions:  []Version{testVersion("v1", 1)},
		Machines:  []*sim.Machine{testMachineWith(t, "v1", 1, tripleStep{}, bonusStep{})},
		Effective: "v1", LineBets: []int64{1, 2, 5, 10}, Fair: &fakeFair{},
		Store: store, Now: func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Service: s, store: store}
	w.enter(t, "p")
	var triggered, plain int
	for n := range 40 {
		r := w.spin(t, "p", n, 5)
		var base int64
		for _, x := range r.Wins {
			base += x.Amount
		}
		if r.Window[0] != "BAR" {
			plain++
			if len(r.Subs) != 0 || r.TotalWin != base {
				t.Errorf("沒觸發的局：子局 %d、總贏分 %d、基本局 %d", len(r.Subs), r.TotalWin, base)
			}
		} else {
			triggered++
			want := []Sub{
				{Index: 1, Stops: []int{0, 2, 2}, Window: []string{"ACE", "BAR", "BAR"}, Wins: []Win{{Symbol: "BAR", Count: 3, Multiplier: 180, Amount: 900}}},
				{Index: 2, Stops: []int{1, 2, 2}, Window: []string{"ACE", "BAR", "BAR"}, Wins: []Win{{Symbol: "BAR", Count: 3, Multiplier: 180, Amount: 900}}},
			}
			if !slices.EqualFunc(r.Subs, want, sameSub) || r.TotalWin != base+1800 {
				t.Errorf("觸發的局：子局 %+v、總贏分 %d，應為 %+v、%d", r.Subs, r.TotalWin, want, base+1800)
			}
		}
		if got := r.BalanceAfter - r.BalanceBefore; got != r.TotalWin-r.TotalBet {
			t.Errorf("餘額變化 %d，應為 %d", got, r.TotalWin-r.TotalBet)
		}
		if _, err := w.Ack(t.Context(), "p", r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if triggered < 5 || plain < 5 {
		t.Fatalf("觸發 %d 局、沒觸發 %d 局，兩種都要涵蓋到", triggered, plain)
	}
}

func sameSub(a, b Sub) bool {
	return a.Index == b.Index && slices.Equal(a.Stops, b.Stops) && slices.Equal(a.Window, b.Window) && slices.Equal(a.Wins, b.Wins) && slices.Equal(a.Values, b.Values)
}
