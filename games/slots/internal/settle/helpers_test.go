package settle

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 測試用的款式：3 輪 × 1 列、兩種符號；三輪同符號付錢。總押注 = 10 × 線注，和第一款相同。
type tripleStep struct{}

func (tripleStep) Apply(s *sim.Spin) error {
	a := s.At(0, 0)
	if s.At(1, 0) == a && s.At(2, 0) == a {
		s.AddWin(sim.Win{Line: 1, Symbol: a, Count: 3, Multiplier: s.Title().Pays[a][3]})
	}
	return nil
}

func testMachine(t *testing.T, version string, hash byte) *sim.Machine {
	t.Helper()
	return testMachineWith(t, version, hash, tripleStep{})
}

func testMachineWith(t *testing.T, version string, hash byte, steps ...sim.Step) *sim.Machine {
	t.Helper()
	title := &sim.Title{
		ID: "test", Name: "測試", Reels: 3, Rows: 1,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "B", ID: "BAR", Kind: sim.Normal}},
		Pays:    [][]int64{{0, 0, 0, 8}, {0, 0, 0, 60}}, // 8 < 10：回收；60：中獎
	}
	strip := []sim.Symbol{0, 0, 1}
	m, err := sim.NewMachine(sim.Config{Title: title, Version: version, Hash: [32]byte{hash}, Strips: [][]sim.Symbol{strip, strip, strip}, Units: 10, Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fakeFair 的種子是計數器，結果可重現。
type fakeFair struct {
	mu sync.Mutex
	n  uint64
}

func (f *fakeFair) NewSeed() [32]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return sha256.Sum256(binary.BigEndian.AppendUint64([]byte("seed"), f.n))
}

func (*fakeFair) Commit(seed, hash [32]byte, rules uint32) [32]byte {
	return sha256.Sum256(binary.BigEndian.AppendUint32(append(seed[:], hash[:]...), rules))
}

func (*fakeFair) Source(seed [32]byte, clientSeed string, nonce uint64) (sim.Source, error) {
	return fakeSource(sha256.Sum256(fmt.Appendf(seed[:], "%s/%d", clientSeed, nonce))), nil
}

type fakeSource [32]byte

func (s fakeSource) Uint64(draw uint16) uint64 {
	h := sha256.Sum256(binary.BigEndian.AppendUint16(s[:], draw))
	return binary.BigEndian.Uint64(h[:8])
}

type world struct {
	*Service
	store *Memory
	mu    sync.Mutex
	now   time.Time
	// GM 調整的帳（TestLedgerConservation）：生效過的鍵與淨額。
	gmApplied map[string]bool
	gmNet     int64
}

func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func testVersion(id string, hash byte) Version {
	return Version{ID: id, RTP: "24/25", Combo: Combo{Hash: [32]byte{hash}, Rules: 1}}
}

// newWorld 建立兩個版本 v1、v2 的服務；store 可以是另一個服務用過的（模擬重啟後切換版本）。
func newWorld(t *testing.T, effective string, store *Memory) *world {
	t.Helper()
	if store == nil {
		store = NewMemory(1 << 20)
	}
	w := &world{store: store, now: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}
	s, err := New(Config{
		Versions:  []Version{testVersion("v1", 1), testVersion("v2", 2)},
		Machines:  []*sim.Machine{testMachine(t, "v1", 1), testMachine(t, "v2", 2)},
		Effective: effective, LineBets: []int64{1, 2, 5, 10}, Fair: &fakeFair{}, Store: store, Now: w.clock, Stamp: unheld(w.clock),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.Service = s
	return w
}

// enter 開戶並啟用第一個種子期。
func (w *world) enter(t *testing.T, player string) Account {
	t.Helper()
	st, err := w.Open(t.Context(), player)
	if err != nil {
		t.Fatal(err)
	}
	if st.Account.Active != nil {
		return st.Account
	}
	acc, err := w.Activate(t.Context(), player, "client", st.Account.Pending.Commit)
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func (w *world) state(t *testing.T, player string) State {
	t.Helper()
	st, err := w.Open(t.Context(), player)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (w *world) spin(t *testing.T, player string, n int, lineBet int64) Round {
	t.Helper()
	r, err := w.Spin(t.Context(), player, SpinRequest{RoundID: rid(n), Title: "test", LineBet: lineBet, Commit: w.state(t, player).Account.Active.Commit})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (w *world) ack(t *testing.T, player string, n int) {
	t.Helper()
	if ok, err := w.Ack(t.Context(), player, rid(n)); err != nil || !ok {
		t.Fatalf("Ack = %v, %v", ok, err)
	}
}

func rid(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", n) }

func codeOf(err error) Code {
	var r *Rejection
	if errors.As(err, &r) {
		return r.Code
	}
	return 0
}

// balances 由分錄算出每個帳戶的餘額。
func balances(entries []Entry) map[string]int64 {
	out := map[string]int64{}
	for _, e := range entries {
		out[e.From] -= e.Amount
		out[e.To] += e.Amount
	}
	return out
}

func roundEntries(entries []Entry, player, round string) []Entry {
	var out []Entry
	for _, e := range entries {
		if e.Round == round && (e.From == playerAccount(player) || e.To == playerAccount(player)) {
			out = append(out, e)
		}
	}
	return out
}

// prng 是 splitmix64：測試用的可重現亂數。
type prngState struct{ x uint64 }

func prng(seed uint64) *prngState { return &prngState{x: seed} }

func (p *prngState) intn(n int) int {
	p.x += 0x9e3779b97f4a7c15
	z := p.x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return int((z ^ (z >> 31)) % uint64(n))
}

// dec9 是固定的時鐘：2026-12-09 00:00 UTC。
func dec9() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) }

// unheld 給局的時刻但不占住任何東西：結算本身的測試不需要統計的完整界線（占住的行為在 stamp_test）。
func unheld(now func() time.Time) func() (time.Time, func()) {
	return func() (time.Time, func()) { return now(), func() {} }
}
