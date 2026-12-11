package settle

import (
	"context"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// watchedStore 記下每次寫入時占著幾個時刻。
type watchedStore struct {
	*Memory
	held *int
	seen []int
}

func (s *watchedStore) Update(ctx context.Context, player, roundID string, fn func(Snapshot) (Change, error)) error {
	s.seen = append(s.seen, *s.held)
	return s.Memory.Update(ctx, player, roundID, fn)
}

// 驗收 c-slots-complete-until C7：一局的時刻取自 Stamp，寫入時一定占著；回傳前一定放開，被拒與重送也一樣
// （統計的完整界線停在占住的最早時刻之前，platform/opsmetrics/SPEC.md §4）。
func TestSpinStampsAndHoldsUntilWritten(t *testing.T) {
	stamped := time.Date(2026, 12, 9, 0, 0, 42, 0, time.UTC) // 和 Now 不同，分得出局的時刻從哪裡來
	held := 0
	store := &watchedStore{Memory: NewMemory(1 << 20), held: &held}
	s, err := New(Config{
		Versions: []Version{testVersion("v1", 1)}, Machines: []*sim.Machine{testMachine(t, "v1", 1)},
		Effective: "v1", LineBets: []int64{1, 2}, Fair: &fakeFair{}, Store: store,
		Now:   func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) },
		Stamp: func() (time.Time, func()) { held++; return stamped, func() { held-- } },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Service: s, store: store.Memory}
	w.enter(t, "p")
	commit := w.state(t, "p").Account.Active.Commit
	store.seen = nil
	r, err := s.Spin(t.Context(), "p", SpinRequest{RoundID: rid(1), Title: "test", LineBet: 1, Commit: commit})
	if err != nil {
		t.Fatal(err)
	}
	if !r.At.Equal(stamped) {
		t.Fatalf("局的時刻要取自 Stamp（%v），得 %v", stamped, r.At)
	}
	if len(store.seen) != 1 || store.seen[0] != 1 {
		t.Fatalf("寫入時要占著一個時刻，得 %v", store.seen)
	}
	if held != 0 {
		t.Fatalf("回傳後要放開，還占著 %d 個", held)
	}
	for name, req := range map[string]SpinRequest{
		"同一個局號、不同線注（被拒）": {RoundID: rid(1), Title: "test", LineBet: 2, Commit: commit},
		"同一個局號重送":        {RoundID: rid(1), Title: "test", LineBet: 1, Commit: commit},
	} {
		_, _ = s.Spin(t.Context(), "p", req)
		if held != 0 {
			t.Fatalf("%s：回傳後要放開，還占著 %d 個", name, held)
		}
	}
	if _, err := New(Config{
		Versions: []Version{testVersion("v1", 1)}, Machines: []*sim.Machine{testMachine(t, "v1", 1)},
		Effective: "v1", LineBets: []int64{1}, Fair: &fakeFair{}, Store: NewMemory(16), Now: func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) },
	}); err == nil {
		t.Fatal("沒有 Stamp 要拒絕建立")
	}
}
