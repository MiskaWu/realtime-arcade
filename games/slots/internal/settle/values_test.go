package settle

import (
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// valueStep：第 1 輪停在 BAR 時記下基本局的面額（第 1 格 40 線注），再記兩轉只有面額的子局（第 2 轉補上第 3 格 10），
// 最後收一筆面額總和（engine.md §5.6 的形狀；結算只照 sim 的結果記錄，不認得機制）。
type valueStep struct{}

func (valueStep) Apply(s *sim.Spin) error {
	if s.At(0, 0) != 1 {
		return nil
	}
	s.SetValues([]int64{40, 0, 0})
	s.AddSub(sim.Sub{Values: []int64{40, 0, 0}})
	s.AddSub(sim.Sub{Values: []int64{40, 0, 10}})
	s.AddWin(sim.Win{Symbol: 1, Count: 2, Multiplier: 50})
	return nil
}

// game-rules §9.2：局紀錄帶著基本局的面額與每一轉的面額（線注倍數，與盤面對齊），子局沒有停點、盤面與贏分；
// 收集那一筆在基本局的贏分明細，總贏分一次結算。沒觸發的局面額是 nil、子局是空的。
func TestRoundRecordsValues(t *testing.T) {
	t.Parallel()
	store := NewMemory(1 << 20)
	now := func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) }
	s, err := New(Config{
		Versions:  []Version{testVersion("v1", 1)},
		Machines:  []*sim.Machine{testMachineWith(t, "v1", 1, tripleStep{}, valueStep{})},
		Effective: "v1", LineBets: []int64{1, 2, 5, 10}, Fair: &fakeFair{},
		Store: store, Now: now, Stamp: unheld(now),
	})
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Service: s, store: store}
	w.enter(t, "p")
	var triggered, plain int
	for n := range 40 {
		r := w.spin(t, "p", n, 5)
		if r.Window[0] != "BAR" {
			plain++
			if r.Values != nil || len(r.Subs) != 0 {
				t.Errorf("沒觸發的局：面額 %v、子局 %d", r.Values, len(r.Subs))
			}
		} else {
			triggered++
			want := []Sub{{Index: 1, Values: []int64{40, 0, 0}}, {Index: 2, Values: []int64{40, 0, 10}}}
			if !slices.Equal(r.Values, []int64{40, 0, 0}) || !slices.EqualFunc(r.Subs, want, sameSubValues) {
				t.Errorf("觸發的局：面額 %v、子局 %+v，應為 [40 0 0]、%+v", r.Values, r.Subs, want)
			}
			if last := r.Wins[len(r.Wins)-1]; last.Multiplier != 50 || last.Amount != 250 {
				t.Errorf("收集那一筆 %+v，應為倍數 50、贏分 250", last)
			}
		}
		if _, err := w.Ack(t.Context(), "p", r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if triggered < 5 || plain < 5 {
		t.Fatalf("觸發 %d 局、沒觸發 %d 局，兩種都要涵蓋到", triggered, plain)
	}
}

// 鎖定重轉的子局沒有停點、盤面與贏分：nil 與空切片都算「沒有」。
func sameSubValues(a, b Sub) bool {
	return a.Index == b.Index && len(a.Stops) == 0 && len(a.Window) == 0 && len(a.Wins) == 0 && slices.Equal(a.Values, b.Values)
}
