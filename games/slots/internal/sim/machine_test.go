package sim

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
)

// hashSource 是測試用的亂數來源：SHA-256(種子 ‖ draw)。
type hashSource uint64

func (h hashSource) Uint64(draw uint16) uint64 {
	var buf [10]byte
	binary.BigEndian.PutUint64(buf[:8], uint64(h))
	binary.BigEndian.PutUint16(buf[8:], draw)
	sum := sha256.Sum256(buf[:])
	return binary.BigEndian.Uint64(sum[:8])
}

// countStep 是測試用的判獎：中列每有一個符號 0 就付 3 倍線注。
type countStep struct{}

func (countStep) Apply(s *Spin) error {
	for reel := range s.Title().Reels {
		if s.At(reel, 1) == 0 {
			s.AddWin(Win{Line: reel + 1, Symbol: 0, Count: 1, Multiplier: 3})
		}
	}
	return nil
}

// bonusStep 是測試用的追加流程：從同一個 draw 序列再抽兩次，並換掉盤面（子局）。
type bonusStep struct{}

func (bonusStep) Apply(s *Spin) error {
	for range 2 {
		v, err := s.Draw(5)
		if err != nil {
			return err
		}
		s.SetStop(0, int(v))
		if v > 0 {
			s.AddWin(Win{Symbol: 1, Multiplier: int64(v)})
		}
	}
	return nil
}

var errStep = errors.New("機制失敗")

type failStep struct{}

func (failStep) Apply(*Spin) error { return errStep }

func testTitle() *Title {
	return &Title{
		ID: "test-title", Reels: 3, Rows: 3,
		Symbols: []SymbolDef{{Code: "A", ID: "A", Kind: Normal}, {Code: "B", ID: "B", Kind: Normal}, {Code: "W", ID: "WILD", Kind: Wild}},
		Pays:    [][]int64{make([]int64, 4), make([]int64, 4), make([]int64, 4)},
	}
}

func testConfig(steps ...Step) Config {
	return Config{
		Title: testTitle(), Version: "v1", Units: 10, Steps: steps,
		Strips: [][]Symbol{{0, 1, 2, 1, 1}, {1, 0, 2, 1, 0, 1, 1}, {2, 2, 0, 1}},
	}
}

func newTestMachine(tb testing.TB, steps ...Step) *Machine {
	tb.Helper()
	m, err := NewMachine(testConfig(steps...))
	if err != nil {
		tb.Fatalf("NewMachine: %v", err)
	}
	return m
}

// 盤面只由停點與輪帶算出，超過帶尾接回帶頭（game-rules §4、§5）。
func TestWindowComesFromStops(t *testing.T) {
	t.Parallel()
	m := newTestMachine(t, countStep{})
	// 停點 = u mod L：4 mod 5、6 mod 7、3 mod 4，都停在帶尾。
	got, err := m.Spin(fixedSource{4, 6, 3}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{4, 6, 3}; !slices.Equal(got.Stops, want) {
		t.Errorf("停點 %v，應為 %v", got.Stops, want)
	}
	// 第 1 輪 1 0 1、第 2 輪 1 1 0、第 3 輪 1 2 2（由上到下）。
	if want := []Symbol{1, 0, 1, 1, 1, 0, 1, 2, 2}; !slices.Equal(got.Window, want) {
		t.Errorf("盤面 %v，應為 %v", got.Window, want)
	}
	if got.Draws != 3 {
		t.Errorf("用掉 %d 次抽樣，應為 3", got.Draws)
	}
}

// 對每一輪的每一個停點，視窗都等於輪帶上連續的三格（取餘數）。
func TestWindowWrapsAtEveryStop(t *testing.T) {
	t.Parallel()
	m := newTestMachine(t)
	s := m.NewSpin(nil)
	for reel, strip := range testConfig().Strips {
		for stop := range strip {
			s.SetStop(reel, stop)
			for row := range 3 {
				if got, want := s.At(reel, row), strip[(stop+row)%len(strip)]; got != want {
					t.Fatalf("第 %d 輪停在 %d，第 %d 列是 %d，應為 %d", reel+1, stop, row, got, want)
				}
			}
		}
	}
}

// 拒絕取樣的重抽會往後挪：被丟的亂數不影響後面各輪的順序。
func TestRejectedDrawShiftsLaterReels(t *testing.T) {
	t.Parallel()
	m := newTestMachine(t)
	// 2^64 mod 5 = 1，所以 2^64 − 1 對第 1 輪要丟棄；第 1 輪用第二個值。
	got, err := m.Spin(fixedSource{math.MaxUint64, 2, 5, 1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{2, 5, 1}; !slices.Equal(got.Stops, want) || got.Draws != 4 {
		t.Errorf("停點 %v（%d 次抽樣），應為 %v（4 次）", got.Stops, got.Draws, want)
	}
}

// 贏分與線注成正比；總押注 = 單位數 × 線注（game-rules §3、§5）。
func TestWinScalesWithLineBet(t *testing.T) {
	t.Parallel()
	m := newTestMachine(t, countStep{}, bonusStep{})
	wins := 0
	for seed := range hashSource(200) {
		base, err := m.Spin(seed, 1)
		if err != nil {
			t.Fatal(err)
		}
		if base.TotalWin > 0 {
			wins++
		}
		for _, bet := range []int64{1, 2, 5, 10, MaxLineBet} {
			got, err := m.Spin(seed, bet)
			if err != nil {
				t.Fatal(err)
			}
			if got.LineBet != bet || got.TotalBet != 10*bet || got.TotalWin != base.TotalWin*bet {
				t.Fatalf("種子 %d 線注 %d：押 %d 贏 %d，應為押 %d 贏 %d", seed, bet, got.TotalBet, got.TotalWin, 10*bet, base.TotalWin*bet)
			}
			var sum int64
			for i, w := range got.Wins {
				if w.Amount != w.Multiplier*bet || w.Multiplier != base.Wins[i].Multiplier {
					t.Fatalf("種子 %d 線注 %d：明細 %+v 與倍數不符", seed, bet, w)
				}
				sum += w.Amount
			}
			if sum != got.TotalWin {
				t.Fatalf("種子 %d 線注 %d：明細加總 %d ≠ 總贏分 %d", seed, bet, sum, got.TotalWin)
			}
		}
	}
	if wins == 0 {
		t.Fatal("200 個種子沒有任何一局有贏分，這個測試沒有測到東西")
	}
}

// 追加流程換掉工作區的盤面時，結果仍是停輪當下的盤面（顯示的盤面就是停點算出的盤面）。
func TestResultKeepsBaseWindow(t *testing.T) {
	t.Parallel()
	plain, bonus := newTestMachine(t, countStep{}), newTestMachine(t, countStep{}, bonusStep{})
	for seed := range hashSource(50) {
		a, errA := plain.Spin(seed, 1)
		b, errB := bonus.Spin(seed, 1)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		if !slices.Equal(a.Stops, b.Stops) || !slices.Equal(a.Window, b.Window) {
			t.Fatalf("種子 %d：追加流程改到了停點或盤面（%v → %v）", seed, a, b)
		}
		if b.Draws < a.Draws+2 {
			t.Fatalf("種子 %d：追加流程的抽樣沒有接在停點之後（%d → %d）", seed, a.Draws, b.Draws)
		}
	}
}

func TestSpinErrors(t *testing.T) {
	t.Parallel()
	m := newTestMachine(t, countStep{})
	for _, bet := range []int64{0, -1, MaxLineBet + 1, math.MaxInt64} {
		if _, err := m.Spin(hashSource(1), bet); !errors.Is(err, ErrLineBet) {
			t.Errorf("線注 %d 的錯誤是 %v，應為 ErrLineBet", bet, err)
		}
	}
	if _, err := m.Spin(fixedSource{math.MaxUint64}, 1); !errors.Is(err, ErrDrawBudget) {
		t.Errorf("抽樣次數用完的錯誤是 %v，應為 ErrDrawBudget", err)
	}
	if _, err := newTestMachine(t, failStep{}).Spin(hashSource(1), 1); !errors.Is(err, errStep) {
		t.Errorf("機制失敗的錯誤是 %v，應包著 errStep", err)
	}
	// 追加流程抽到用完：停點三次成功，之後一直被拒絕。
	src := fixedSource{0, 0, 0, math.MaxUint64}
	if _, err := newTestMachine(t, bonusStep{}).Spin(src, 1); !errors.Is(err, ErrDrawBudget) {
		t.Errorf("追加流程抽樣用完的錯誤是 %v，應為 ErrDrawBudget", err)
	}
}

func TestNewMachineRejectsBrokenModel(t *testing.T) {
	t.Parallel()
	for name, broken := range map[string]func(*Config){
		"沒有款式":    func(c *Config) { c.Title = nil },
		"單位數為 0":  func(c *Config) { c.Units = 0 },
		"少一條輪帶":   func(c *Config) { c.Strips = c.Strips[:2] },
		"輪帶短於列數":  func(c *Config) { c.Strips[1] = []Symbol{0, 1} },
		"未宣告的符號":  func(c *Config) { c.Strips[2][0] = 3 },
		"賠付表少一列":  func(c *Config) { c.Title.Pays = c.Title.Pays[:2] },
		"賠付表長度不對": func(c *Config) { c.Title.Pays[0] = c.Title.Pays[0][:3] },
	} {
		c := testConfig(countStep{})
		broken(&c)
		if _, err := NewMachine(c); !errors.Is(err, ErrMachine) {
			t.Errorf("%s：錯誤是 %v，應為 ErrMachine", name, err)
		}
	}
}

// 憲法第 2 條：同輸入同輸出。CI 另以 -count=20 -race 重跑這一支；經真正的機制與金鑰的版本在 internal/fair。
func TestDeterminism(t *testing.T) {
	t.Parallel()
	a, b := newTestMachine(t, countStep{}, bonusStep{}), newTestMachine(t, countStep{}, bonusStep{})
	distinct := make(map[string]bool)
	for seed := range hashSource(100) {
		x, errX := a.Spin(seed, 5)
		y, errY := b.Spin(seed, 5)
		if errX != nil || errY != nil {
			t.Fatal(errX, errY)
		}
		sx, sy := fmt.Sprintf("%+v", x), fmt.Sprintf("%+v", y)
		if sx != sy {
			t.Fatalf("種子 %d：同一組輸入的結果不同\n%s\n%s", seed, sx, sy)
		}
		distinct[sx] = true
	}
	if len(distinct) < 50 {
		t.Errorf("100 個種子只有 %d 種結果，亂數沒有真的用到", len(distinct))
	}
}

// subStep 是測試用的追加流程：記下兩轉子局（engine.md §5.5 第 3 步），第 2 轉有一筆 4 倍的贏分。
type subStep struct{}

func (subStep) Apply(s *Spin) error {
	s.AddSub(Sub{Stops: []int{1, 2, 3}, Window: []Symbol{0, 1, 2}})
	s.AddSub(Sub{Stops: []int{4, 5, 6}, Window: []Symbol{2, 1, 0}, Wins: []Win{{Symbol: 1, Count: 3, Multiplier: 4}}})
	return nil
}

// 子局照順序記進結果，贏分算進總贏分、跟著線注放大；同一個工作區重算不會疊加。
func TestSubSpinsAreRecorded(t *testing.T) {
	t.Parallel()
	plain, subs := newTestMachine(t, countStep{}), newTestMachine(t, countStep{}, subStep{})
	for seed := range hashSource(30) {
		a, errA := plain.Spin(seed, 5)
		b, errB := subs.Spin(seed, 5)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		if len(a.Subs) != 0 || len(b.Subs) != 2 {
			t.Fatalf("種子 %d：子局 %d、%d 轉，要 0、2", seed, len(a.Subs), len(b.Subs))
		}
		if got := b.Subs[1]; !slices.Equal(got.Stops, []int{4, 5, 6}) || !slices.Equal(got.Window, []Symbol{2, 1, 0}) ||
			len(got.Wins) != 1 || got.Wins[0].Amount != 20 {
			t.Fatalf("種子 %d：第 2 轉 %+v", seed, got)
		}
		if b.TotalWin != a.TotalWin+20 || !slices.Equal(a.Wins, b.Wins) {
			t.Fatalf("種子 %d：總贏分 %d，要 %d + 20；基本局的明細不該變", seed, b.TotalWin, a.TotalWin)
		}
	}
	s := subs.NewSpin(nil)
	for range 2 {
		total, err := s.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Subs()) != 2 || total < 4 {
			t.Fatalf("重算後子局 %d 轉、總倍數 %d", len(s.Subs()), total)
		}
	}
}

// valueStep 是測試用的追加流程：記下基本局每格的面額，再記兩轉只有面額的子局（engine.md §5.6、§11 第 1、2 項）。
type valueStep struct{}

func (valueStep) Apply(s *Spin) error {
	base := make([]int64, len(s.Window()))
	base[0], base[4] = 50, 25
	s.SetValues(base)
	base[0] = 999 // SetValues 要複製：之後改呼叫端的切片不影響已記下的
	s.AddSub(Sub{Values: []int64{50, 0, 0, 0, 25, 0, 0, 75, 0}})
	s.AddSub(Sub{Values: []int64{50, 0, 0, 0, 25, 0, 0, 75, 0}})
	s.AddWin(Win{Symbol: 1, Count: 3, Multiplier: 150})
	return nil
}

// 面額照盤面對齊記進結果與子局；沒有記面額的款式永遠是空的；同一個工作區重算會清掉上一次的面額。
func TestValuesAreRecorded(t *testing.T) {
	t.Parallel()
	plain, valued := newTestMachine(t, countStep{}), newTestMachine(t, countStep{}, valueStep{})
	for seed := range hashSource(20) {
		a, errA := plain.Spin(seed, 2)
		b, errB := valued.Spin(seed, 2)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		if a.Values != nil || len(a.Subs) != 0 {
			t.Fatalf("種子 %d：沒有面額的款式記了 %v、%d 轉", seed, a.Values, len(a.Subs))
		}
		if want := []int64{50, 0, 0, 0, 25, 0, 0, 0, 0}; !slices.Equal(b.Values, want) {
			t.Fatalf("種子 %d：基本局面額 %v，要 %v", seed, b.Values, want)
		}
		if len(b.Subs) != 2 || b.Subs[1].Values[7] != 75 || b.Subs[1].Stops != nil || b.Subs[1].Window != nil {
			t.Fatalf("種子 %d：子局 %+v", seed, b.Subs)
		}
		if b.TotalWin != a.TotalWin+300 {
			t.Fatalf("種子 %d：總贏分 %d，要 %d + 300（面額本身不算贏分，收集那一筆才算）", seed, b.TotalWin, a.TotalWin)
		}
	}
	s := valued.NewSpin(nil)
	if _, err := s.Evaluate(); err != nil {
		t.Fatal(err)
	}
	s2 := plain.NewSpin(nil)
	if _, err := s2.Evaluate(); err != nil || s2.Values() != nil {
		t.Fatalf("沒有面額的款式：%v、%v", s2.Values(), err)
	}
	s.m = plain // 同一個工作區改套沒有面額的機制：上一次的面額要清掉
	if _, err := s.Evaluate(); err != nil || s.Values() != nil {
		t.Fatalf("重算後面額沒清掉：%v、%v", s.Values(), err)
	}
}

// peekStep 記下追加流程看到的停點與輪帶。
type peekStep struct {
	stops  *[]int
	strips *[][]Symbol
}

func (p peekStep) Apply(s *Spin) error {
	*p.stops, *p.strips = slices.Clone(s.Stops()), s.Strips()
	return nil
}

// 追加流程看得到這一局的停點與這一版的輪帶：連消要從停點沿輪帶往上補位（engine.md §5.7）。
func TestStepSeesStopsAndStrips(t *testing.T) {
	t.Parallel()
	var stops []int
	var strips [][]Symbol
	m := newTestMachine(t, peekStep{&stops, &strips})
	if _, err := m.Spin(fixedSource{4, 6, 3}, 1); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stops, []int{4, 6, 3}) {
		t.Errorf("停點 %v，應為 [4 6 3]", stops)
	}
	if len(strips) != len(m.Strips()) || !slices.Equal(strips[1], m.Strips()[1]) {
		t.Errorf("輪帶 %v，應為 %v", strips, m.Strips())
	}
}

// collectStep 是測試用的追加流程：把盤面上符號 1 的格數記成存入格數（engine.md §5.8、§13 第 1 項）。
type collectStep struct{}

func (collectStep) Apply(s *Spin) error {
	n := 0
	for _, x := range s.Window() {
		if x == 1 {
			n++
		}
	}
	s.SetCollected(n)
	return nil
}

// 存入格數照機制記進結果、不算贏分；沒有收集的款式永遠是 0；同一個工作區重算會清掉上一次的；Steps 照資料的順序交出機制。
func TestCollectedIsRecorded(t *testing.T) {
	t.Parallel()
	plain, collecting := newTestMachine(t, countStep{}), newTestMachine(t, countStep{}, collectStep{})
	seen := 0
	for seed := range hashSource(40) {
		a, errA := plain.Spin(seed, 2)
		b, errB := collecting.Spin(seed, 2)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		want := 0
		for _, x := range b.Window {
			if x == 1 {
				want++
			}
		}
		if a.Collected != 0 || b.Collected != want || b.TotalWin != a.TotalWin || b.Draws != a.Draws {
			t.Fatalf("種子 %d：存入格數 %d、%d（要 0、%d），總贏分 %d、%d，抽樣 %d、%d", seed, a.Collected, b.Collected, want, a.TotalWin, b.TotalWin, a.Draws, b.Draws)
		}
		seen += want
	}
	if seen == 0 {
		t.Fatal("40 個種子都沒有符號 1，測試沒有咬到")
	}
	s := collecting.NewSpin(nil)
	s.SetStop(0, 1) // 測試輪帶的第 1 格是符號 1
	if _, err := s.Evaluate(); err != nil || s.Collected() == 0 {
		t.Fatalf("存入格數 %d、%v", s.Collected(), err)
	}
	s.m = plain // 同一個工作區改套沒有收集的機制：上一次的存入格數要清掉
	if _, err := s.Evaluate(); err != nil || s.Collected() != 0 {
		t.Fatalf("重算後存入格數沒清掉：%d、%v", s.Collected(), err)
	}
	if steps := collecting.Steps(); len(steps) != 2 || steps[1] != (collectStep{}) {
		t.Fatalf("Steps = %v", steps)
	}
}
