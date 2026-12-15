package store

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
)

type flakySaver struct {
	mu     sync.Mutex
	fails  int // 前幾次呼叫回錯誤
	err    error
	calls  int
	saved  []string
	callAt []time.Time
}

var errFlaky = errors.New("暫時失敗")

func (f *flakySaver) SaveMatch(_ context.Context, rec *Match) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.callAt = append(f.callAt, time.Now()) // synctest 假時鐘
	if f.calls <= f.fails {
		return f.err
	}
	f.saved = append(f.saved, rec.ID)
	return nil
}

func newTestWriter(s Saver) *Writer {
	return NewWriter(s, clock.Real{}, slog.New(slog.DiscardHandler), nil)
}

func TestWriterRetriesWithBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &flakySaver{fails: 2, err: errFlaky}
		w := newTestWriter(s)
		go w.Run(t.Context())
		start := time.Now() // synctest 假時鐘
		if !w.Enqueue(&Match{ID: "m1"}) {
			t.Fatal("佇列未滿卻排不進去")
		}
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if s.calls != 3 || len(s.saved) != 1 {
			t.Fatalf("應重試到第 3 次成功：calls=%d saved=%v", s.calls, s.saved)
		}
		if got := s.callAt[2].Sub(start); got != 500*time.Millisecond {
			t.Errorf("退避應為 100 ms + 400 ms，實際 %v", got)
		}
	})
}

func TestWriterGivesUpAfterRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &flakySaver{fails: 100, err: errFlaky}
		w := newTestWriter(s)
		go w.Run(t.Context())
		w.Enqueue(&Match{ID: "bad"})
		w.Enqueue(&Match{ID: "next"})
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if s.calls != 8 {
			t.Errorf("每局最多 1 + 3 次，兩局共 8 次，實際 %d", s.calls)
		}
	})
}

func TestWriterTreatsDuplicateAsSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &flakySaver{fails: 1, err: ErrDuplicate}
		w := newTestWriter(s)
		go w.Run(t.Context())
		w.Enqueue(&Match{ID: "dup"})
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if s.calls != 1 {
			t.Errorf("重複代表已寫入，不應重試：calls=%d", s.calls)
		}
	})
}

func TestWriterEnqueueNeverBlocks(t *testing.T) {
	w := newTestWriter(&flakySaver{})
	for i := range WriterQueueCap {
		if !w.Enqueue(&Match{}) {
			t.Fatalf("第 %d 則就滿了", i)
		}
	}
	if w.Enqueue(&Match{}) {
		t.Fatal("佇列滿時應回 false")
	}
}

// 佇列滿時的同步寫入與非同步走同一套規則（backend.md §4）：主鍵衝突視為完成、退避重試、最後失敗計數。
// 2026-12-05 審查：房間原本自己重試，不認主鍵衝突、沒有退避、失敗不計數。
func TestSaveNowSharesRetryPolicy(t *testing.T) {
	t.Run("主鍵衝突視為完成", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := &flakySaver{fails: 1, err: ErrDuplicate}
			w := newTestWriter(s)
			if err := w.SaveNow(t.Context(), &Match{ID: "dup"}); err != nil {
				t.Fatalf("主鍵衝突代表已寫入，應回 nil：%v", err)
			}
			if s.calls != 1 {
				t.Errorf("不應重試：calls=%d", s.calls)
			}
		})
	})
	t.Run("退避後成功", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := &flakySaver{fails: 2, err: errFlaky}
			w := newTestWriter(s)
			start := time.Now() // synctest 假時鐘
			if err := w.SaveNow(t.Context(), &Match{ID: "m"}); err != nil {
				t.Fatal(err)
			}
			if s.calls != 3 || s.callAt[2].Sub(start) != 500*time.Millisecond {
				t.Errorf("應以 100、400 ms 退避重試到第 3 次：calls=%d", s.calls)
			}
		})
	})
	t.Run("最後失敗要計數", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := &flakySaver{fails: 100, err: errFlaky}
			reg := prometheus.NewRegistry()
			w := NewWriter(s, clock.Real{}, slog.New(slog.DiscardHandler), reg)
			if err := w.SaveNow(t.Context(), &Match{ID: "bad"}); !errors.Is(err, errFlaky) {
				t.Fatalf("應回最後一次的錯誤：%v", err)
			}
			if s.calls != 4 {
				t.Errorf("最多 1 + 3 次，實際 %d", s.calls)
			}
			if got := counterValue(t, reg, "mr_persist_failed_total"); got != 1 {
				t.Errorf("mr_persist_failed_total = %v，要 1", got)
			}
		})
	})
}

// hangingSaver 一直等到 ctx 結束（資料庫卡住）。
type hangingSaver struct{ calls int }

func (h *hangingSaver) SaveMatch(ctx context.Context, _ *Match) error {
	h.calls++
	<-ctx.Done()
	return ctx.Err()
}

// 資料庫卡住時，每次嘗試都要在 AttemptTimeout 內放棄，非同步落庫器才不會永遠卡在同一局。
func TestWriterAttemptTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &hangingSaver{}
		w := newTestWriter(s)
		go w.Run(t.Context())
		start := time.Now() // synctest 假時鐘
		w.Enqueue(&Match{ID: "hang"})
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		want := 4*AttemptTimeout + 2100*time.Millisecond
		if got := time.Since(start); got != want || s.calls != 4 { // synctest 假時鐘
			t.Errorf("4 次嘗試各等 %v 加退避應共 %v：實際 %v、%d 次", AttemptTimeout, want, got, s.calls)
		}
	})
}

// counterValue 從 registry 讀一個計數器的值（不另加 testutil 依賴）。
func counterValue(t *testing.T, reg *prometheus.Registry, name string) float64 {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() == name {
			return mf.GetMetric()[0].GetCounter().GetValue()
		}
	}
	t.Fatalf("找不到指標 %s", name)
	return 0
}

// 關機逾時時可能還有房間沒停：Close 之後的 Enqueue 不能 panic，要回 false 讓房間改走同步寫入。
func TestWriterEnqueueAfterClose(t *testing.T) {
	w := newTestWriter(&flakySaver{})
	w.Close()
	w.Close()
	if w.Enqueue(&Match{ID: "late"}) {
		t.Fatal("Close 之後應回 false")
	}
	if w.Pending() != 0 {
		t.Errorf("沒排進去的局不算未落庫：%d", w.Pending())
	}
}

// Pending 要把正在寫的那一局也算進去，寫完（成功或放棄）才扣掉。
func TestWriterPendingCountsInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &hangingSaver{}
		w := newTestWriter(s)
		go w.Run(t.Context())
		w.Enqueue(&Match{ID: "a"})
		w.Enqueue(&Match{ID: "b"})
		synctest.Wait()
		if got := w.Pending(); got != 2 {
			t.Errorf("一局寫到一半、一局排隊，應為 2，實際 %d", got)
		}
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := w.Pending(); got != 0 {
			t.Errorf("全部放棄後應為 0，實際 %d", got)
		}
	})
}

// 完整界線的水位（fence.go）：還沒寫完的場（排隊中、寫到一半、同步寫入中）擋住水位，寫完（成功或放棄）才放開；
// 擋住的值是那一場最早的歸屬時刻。
func TestWriterFloorHoldsUntilSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.UnixMilli
		s := &hangingSaver{}
		w := newTestWriter(s)
		if _, ok := w.Floor(); ok {
			t.Fatal("沒有排隊的場時不應有下限")
		}
		go w.Run(t.Context())
		a := &Match{ID: "a", StartedAt: at(5_000), EndedAt: at(95_000)}
		a.Ops.Settlements = append(a.Ops.Settlements, opsrec.Settlement{AtMS: 4_000})
		b := &Match{ID: "b", StartedAt: at(3_000), EndedAt: at(93_000)}
		w.Enqueue(a)
		w.Enqueue(b)
		synctest.Wait()
		if f, ok := w.Floor(); !ok || f != 3_000 {
			t.Errorf("a 寫到一半、b 排隊：下限應是 b 的開局 3000，得 %d %v", f, ok)
		}
		w.Close()
		if err := w.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if f, ok := w.Floor(); ok {
			t.Errorf("全部寫完（放棄）之後不應有下限，得 %d", f)
		}
		if got := a.OpsFloorMS(); got != 4_000 {
			t.Errorf("一場最早的歸屬時刻取開局、結束與每筆紀錄最早的，應為 4000，得 %d", got)
		}
	})
}
