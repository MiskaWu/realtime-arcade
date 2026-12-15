package settle

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// meterStep 是收集條的替身：盤面上每一格 BAR 存一格（engine.md §5.8 的 Apply），規則交給結算。
type meterStep struct{ rule meter.Rule }

func (m meterStep) Apply(s *sim.Spin) error {
	n := 0
	for _, x := range s.Window() {
		if x == 1 {
			n++
		}
	}
	s.SetCollected(n)
	return nil
}

func (m meterStep) Rule() meter.Rule { return m.rule }

// 門檻 5 格、每格 2 倍線注：測試款式每局平均 1 顆 BAR，40 局裡會滿好幾次。
var testRule = meter.Rule{Cells: 5, Value: 2}

func meterWorld(t *testing.T, effective string, store *Memory) *world {
	t.Helper()
	if store == nil {
		store = NewMemory(1 << 20)
	}
	w := &world{store: store, now: dec9()}
	s, err := New(Config{
		Versions: []Version{testVersion("v1", 1), testVersion("v2", 2)},
		Machines: []*sim.Machine{
			testMachineWith(t, "v1", 1, tripleStep{}, meterStep{testRule}),
			testMachineWith(t, "v2", 2, tripleStep{}, meterStep{testRule}),
		},
		Effective: effective, LineBets: []int64{1, 2, 5, 10}, Fair: &fakeFair{}, Store: store, Now: w.clock, Stamp: unheld(w.clock),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.Service = s
	return w
}

// game-rules §9.4：局紀錄帶局前、花蜜數、局後與付出；後一局的局前等於前一局的局後（含上一局局號）；
// 局後與付出照 engine.md §5.8 從局前、花蜜數與線注算出；總贏分 = 判獎贏分 + 付出；
// 每一局之後 Σ 入帳 + 存量 = Σ 回報（定理 4 底下「有跨局收集條的款式」，neon-hive.md §9 的逐局恆等式）。
func TestMeterChainsRounds(t *testing.T) {
	t.Parallel()
	w := meterWorld(t, "v1", nil)
	w.enter(t, "p")
	bets := []int64{1, 2, 5, 10}
	prev := Meter{}
	var credited, returned int64
	fills := 0
	for n := range 60 {
		lineBet := bets[n%len(bets)]
		r := w.spin(t, "p", n, lineBet)
		var base int64
		for _, x := range r.Wins {
			base += x.Amount
		}
		drops := 0
		for _, s := range r.Window {
			if s == "BAR" {
				drops++
			}
		}
		if r.MeterBefore == nil || r.MeterAfter == nil {
			t.Fatalf("第 %d 局沒有收集條欄位", n)
		}
		if *r.MeterBefore != prev {
			t.Fatalf("第 %d 局局前 %+v，應為上一局的局後 %+v", n, *r.MeterBefore, prev)
		}
		st, paid := testRule.Next(meter.State{Cells: prev.Cells, Banked: prev.Banked}, drops, lineBet)
		want := Meter{Cells: st.Cells, Banked: st.Banked, Last: r.ID}
		if r.MeterDrops != drops || *r.MeterAfter != want || r.MeterPaid != paid {
			t.Fatalf("第 %d 局：花蜜 %d、局後 %+v、付出 %d，應為 %d、%+v、%d", n, r.MeterDrops, *r.MeterAfter, r.MeterPaid, drops, want, paid)
		}
		if r.TotalWin != base+paid || r.BalanceAfter-r.BalanceBefore != r.TotalWin-r.TotalBet {
			t.Fatalf("第 %d 局：總贏分 %d（判獎 %d + 付出 %d），餘額變化 %d", n, r.TotalWin, base, paid, r.BalanceAfter-r.BalanceBefore)
		}
		if paid > 0 {
			fills++
		}
		credited += r.TotalWin
		returned += base + int64(drops)*testRule.Value*lineBet
		if credited+r.MeterAfter.Banked != returned {
			t.Fatalf("第 %d 局：入帳合計 %d + 存量 %d ≠ 回報合計 %d", n, credited, r.MeterAfter.Banked, returned)
		}
		if got := w.state(t, "p").Account.Meter; got != *r.MeterAfter {
			t.Fatalf("第 %d 局後帳戶的收集條 %+v，應為 %+v", n, got, *r.MeterAfter)
		}
		prev = *r.MeterAfter
		w.ack(t, "p", n)
	}
	if fills < 3 {
		t.Fatalf("60 局只滿了 %d 次，測試沒有涵蓋到滿格", fills)
	}
}

// game-rules §9.4：換種子、版本切換都不動收集條；被拒的局不動它；同一局號重送拿回原紀錄、不再存一次。
func TestMeterSurvivesSeedsVersionsAndRetries(t *testing.T) {
	t.Parallel()
	w := meterWorld(t, "v1", nil)
	w.enter(t, "p")
	var last Round
	for n := range 3 {
		last = w.spin(t, "p", n, 10)
		w.ack(t, "p", n)
	}
	held := *last.MeterAfter
	if held.Last != rid(2) {
		t.Fatalf("局後的上一局局號 %q，應為 %q", held.Last, rid(2))
	}
	// 同一局號重送：原紀錄，收集條不再前進。
	again, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(2), Title: "test", LineBet: 10, Commit: w.state(t, "p").Account.Active.Commit})
	if err != nil || *again.MeterAfter != held || w.state(t, "p").Account.Meter != held {
		t.Fatalf("重送：%v，局後 %+v，帳戶 %+v，應為 %+v", err, again.MeterAfter, w.state(t, "p").Account.Meter, held)
	}
	// 未確認時被拒：不動收集條。
	w.spin(t, "p", 3, 1)
	held = w.state(t, "p").Account.Meter
	_, err = w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(4), Title: "test", LineBet: 1, Commit: w.state(t, "p").Account.Active.Commit})
	if codeOf(err) != UnseenResults || w.state(t, "p").Account.Meter != held {
		t.Fatalf("未確認時：%v，收集條 %+v，應為 %+v", err, w.state(t, "p").Account.Meter, held)
	}
	w.ack(t, "p", 3)
	// 換種子：收集條不動，下一局接著存。
	st := w.state(t, "p")
	if _, err := w.Activate(t.Context(), "p", "another", st.Account.Pending.Commit); err != nil {
		t.Fatal(err)
	}
	if got := w.state(t, "p").Account.Meter; got != held {
		t.Fatalf("換種子後收集條 %+v，應為 %+v", got, held)
	}
	r := w.spin(t, "p", 5, 2)
	if *r.MeterBefore != held {
		t.Fatalf("換種子後第一局的局前 %+v，應為 %+v", *r.MeterBefore, held)
	}
	w.ack(t, "p", 5)
	held = *r.MeterAfter
	// 版本切換（同一份儲存、生效版本改成 v2，模擬換版重啟）：收集條不動。
	w2 := meterWorld(t, "v2", w.store)
	if got := w2.state(t, "p").Account.Meter; got != held {
		t.Fatalf("換版後收集條 %+v，應為 %+v", got, held)
	}
	st = w2.state(t, "p")
	if _, err := w2.Activate(t.Context(), "p", "third", st.Account.Pending.Commit); err != nil {
		t.Fatal(err)
	}
	r = w2.spin(t, "p", 6, 5)
	if *r.MeterBefore != held {
		t.Fatalf("換版後第一局的局前 %+v，應為 %+v", *r.MeterBefore, held)
	}
}

// 沒有收集條的款式：局紀錄的收集條欄位永遠是空的，帳戶的收集條永遠是 0（前四款的紀錄不變）。
func TestNoMeterLeavesFieldsEmpty(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "v1", nil)
	w.enter(t, "p")
	for n := range 20 {
		r := w.spin(t, "p", n, 5)
		if r.MeterBefore != nil || r.MeterAfter != nil || r.MeterDrops != 0 || r.MeterPaid != 0 {
			t.Fatalf("第 %d 局有收集條欄位：%+v %+v %d %d", n, r.MeterBefore, r.MeterAfter, r.MeterDrops, r.MeterPaid)
		}
		w.ack(t, "p", n)
	}
	if got := w.state(t, "p").Account.Meter; got != (Meter{}) {
		t.Fatalf("帳戶的收集條 %+v，應為空", got)
	}
}

// 每（玩家、款式）只有一條收集條：同一版有兩個收集條的機制，組裝時就拒絕（engine.md §5.8 V8 最後一項）。
func TestTwoMetersRejected(t *testing.T) {
	t.Parallel()
	_, err := New(Config{
		Versions:  []Version{testVersion("v1", 1)},
		Machines:  []*sim.Machine{testMachineWith(t, "v1", 1, tripleStep{}, meterStep{testRule}, meterStep{testRule})},
		Effective: "v1", LineBets: []int64{1}, Fair: &fakeFair{}, Store: NewMemory(1 << 20), Now: dec9, Stamp: unheld(dec9),
	})
	if !errors.Is(err, ErrConfig) {
		t.Fatalf("兩條收集條：%v，應為 ErrConfig", err)
	}
}

// Info 宣告生效版本有沒有收集條：Welcome 只在有的時候帶收集條。
func TestInfoDeclaresMeter(t *testing.T) {
	t.Parallel()
	if !meterWorld(t, "v1", nil).Info().Meter || newWorld(t, "v1", nil).Info().Meter {
		t.Fatal("Info().Meter 應該只在有收集條的款式為 true")
	}
}

// 定理 3 加收集條（驗收 H5）：同一局號並行送好幾次，只存一次；每次拿到同一份紀錄（含局前、局後與付出），鏈接得上。
func TestMeterSettlesOnceUnderConcurrentRetries(t *testing.T) {
	t.Parallel()
	w := meterWorld(t, "v1", nil)
	commit := w.enter(t, "p").Active.Commit
	prev := Meter{}
	const dup = 8
	for n := range 30 {
		got, errs := make([]Round, dup), make([]error, dup)
		var wg sync.WaitGroup
		for i := range dup {
			wg.Go(func() {
				got[i], errs[i] = w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(n), Title: "test", LineBet: 5, Commit: commit})
			})
		}
		wg.Wait()
		for i := range dup {
			if errs[i] != nil || !reflect.DeepEqual(got[i], got[0]) {
				t.Fatalf("第 %d 局的第 %d 次：%+v, %v；第 0 次 %+v", n, i, got[i], errs[i], got[0])
			}
		}
		if *got[0].MeterBefore != prev || w.state(t, "p").Account.Meter != *got[0].MeterAfter {
			t.Fatalf("第 %d 局：局前 %+v（上一局的局後 %+v），帳戶 %+v，局後 %+v", n, *got[0].MeterBefore, prev, w.state(t, "p").Account.Meter, *got[0].MeterAfter)
		}
		prev = *got[0].MeterAfter
		w.ack(t, "p", n)
	}
}
