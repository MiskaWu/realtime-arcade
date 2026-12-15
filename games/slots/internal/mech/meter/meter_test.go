package meter

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// fakeParams 直接把值填進參數結構，不經過 YAML。
type fakeParams struct {
	p   params
	err error
}

func (f fakeParams) Decode(v any) error {
	*v.(*params) = f.p
	return f.err
}

func (fakeParams) DecodeFile(name string, _ any) error { return fmt.Errorf("讀了 %q", name) }

// fakeEval 是判獎機制的替身：不付錢，只宣告 units 與判獎種類。
type fakeEval struct {
	units int64
	judge string
}

func (fakeEval) Apply(*sim.Spin) error                           { return nil }
func (e fakeEval) Info() mech.Info                               { return mech.Info{Units: e.units, Judge: e.judge} }
func (fakeEval) ExpectedReturn([][]sim.Symbol) (*big.Rat, error) { return new(big.Rat), nil }

// fixed 是固定吐 0 的亂數來源：停點全是 0。
type fixed struct{}

func (fixed) Uint64(uint16) uint64 { return 0 }

// 測試款式：3 輪 2 列（6 格），A 一般、N scatter、W 百搭。
func title() *sim.Title {
	return &sim.Title{
		ID: "test", Name: "測試", Reels: 3, Rows: 2,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "N", ID: "NECTAR", Kind: sim.Scatter}, {Code: "W", ID: "WILD", Kind: sim.Wild}},
		Pays:    [][]int64{{0, 0, 0, 5}, make([]int64, 4), make([]int64, 4)},
	}
}

var base = params{Symbol: "NECTAR", Cells: 19, Value: 8}

func compile(tb testing.TB, p params, units int64) *compiled {
	tb.Helper()
	c, err := New().Compile(title(), fakeParams{p: p})
	if err != nil {
		tb.Fatal(err)
	}
	if err := c.(mech.Binder).Bind(fakeEval{units: units, judge: "ways"}); err != nil {
		tb.Fatal(err)
	}
	return c.(*compiled)
}

// engine.md §5.8 V8：參數範圍、符號存在且是 scatter、賠付表那一列全是 0。
func TestCompileChecksParams(t *testing.T) {
	t.Parallel()
	pays := title()
	pays.Pays[1][3] = 1
	for _, tc := range []struct {
		name string
		t    *sim.Title
		p    params
	}{
		{"符號不存在", title(), params{Symbol: "BEE", Cells: 19, Value: 8}},
		{"不是 scatter", title(), params{Symbol: "ACE", Cells: 19, Value: 8}},
		{"百搭也不行", title(), params{Symbol: "WILD", Cells: 19, Value: 8}},
		{"賠付表有倍數", pays, base},
		{"格數 1", title(), params{Symbol: "NECTAR", Cells: 1, Value: 8}},
		{"格數 101", title(), params{Symbol: "NECTAR", Cells: 101, Value: 8}},
		{"值 0", title(), params{Symbol: "NECTAR", Cells: 19, Value: 0}},
		{"值 10001", title(), params{Symbol: "NECTAR", Cells: 19, Value: 10_001}},
	} {
		if _, err := New().Compile(tc.t, fakeParams{p: tc.p}); !errors.Is(err, ErrParams) {
			t.Errorf("%s: 錯誤 %v，應為 ErrParams", tc.name, err)
		}
	}
	if _, err := New().Compile(title(), fakeParams{err: errors.New("多了欄位")}); !errors.Is(err, ErrParams) {
		t.Errorf("參數解不開: 錯誤 %v，應為 ErrParams", err)
	}
	for _, p := range []params{{Symbol: "NECTAR", Cells: 2, Value: 1}, {Symbol: "NECTAR", Cells: 100, Value: 10_000}} {
		if _, err := New().Compile(title(), fakeParams{p: p}); err != nil {
			t.Errorf("邊界 %+v: %v", p, err)
		}
	}
}

// 標準參數進版本雜湊（engine.md §3.6）；不抽亂數（V13 = 0）；用到 scatter（V4）。
func TestInfo(t *testing.T) {
	t.Parallel()
	c := compile(t, base, 25)
	want := mech.Info{Canonical: "symbol=NECTAR;cells=19;value=8", UsesScatter: true}
	if got := c.Info(); got != want {
		t.Errorf("Info = %+v，應為 %+v", got, want)
	}
	if got := c.Rule(); got != (Rule{Cells: 19, Value: 8}) {
		t.Errorf("Rule = %+v", got)
	}
	if New().ID() != "meter" || New().Kind() != mech.Feature {
		t.Errorf("ID %q、Kind %d", New().ID(), New().Kind())
	}
}

// V8 最後一項：判獎機制只接 ways 與 lines，而且要有 units。
func TestBindChecksEvaluator(t *testing.T) {
	t.Parallel()
	for _, e := range []fakeEval{{units: 25, judge: "cascade"}, {units: 25, judge: ""}, {units: 0, judge: "ways"}} {
		c, err := New().Compile(title(), fakeParams{p: base})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.(mech.Binder).Bind(e); !errors.Is(err, ErrParams) {
			t.Errorf("判獎 %+v: 錯誤 %v，應為 ErrParams", e, err)
		}
	}
	for _, j := range []string{"ways", "lines"} {
		c, _ := New().Compile(title(), fakeParams{p: base})
		if err := c.(mech.Binder).Bind(fakeEval{units: 25, judge: j}); err != nil {
			t.Errorf("判獎 %s: %v", j, err)
		}
	}
}

// 一局裡只數盤面上收集符號的格數：不產生贏分、不抽亂數。
func TestApplyCountsSymbol(t *testing.T) {
	t.Parallel()
	c := compile(t, base, 25)
	for _, tc := range []struct {
		strips [][]sim.Symbol
		want   int
	}{
		{[][]sim.Symbol{{0, 0}, {0, 0}, {0, 0}}, 0},
		{[][]sim.Symbol{{1, 0}, {0, 2}, {0, 0}}, 1},
		{[][]sim.Symbol{{1, 1}, {1, 0}, {2, 1}}, 4},
		{[][]sim.Symbol{{1, 1}, {1, 1}, {1, 1}}, 6},
	} {
		m, err := sim.NewMachine(sim.Config{Title: title(), Version: "v", Units: 25, Strips: tc.strips, Steps: []sim.Step{fakeEval{units: 25, judge: "ways"}, c}})
		if err != nil {
			t.Fatal(err)
		}
		r, err := m.Spin(fixed{}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if r.Collected != tc.want || len(r.Wins) != 0 || r.TotalWin != 0 || r.Draws != 3 {
			t.Errorf("盤面 %v: 存入格數 %d（應為 %d）、贏分 %v、總贏分 %d、抽樣 %d 次", r.Window, r.Collected, tc.want, r.Wins, r.TotalWin, r.Draws)
		}
	}
}

// engine.md §5.8 的狀態轉移，含 neon-hive.md §4.2 的例子：局前 17 格、存 512，線注 10、花蜜 2 顆 → 存 160、到 19 格，付出 672 後歸零。
func TestNextFollowsTransition(t *testing.T) {
	t.Parallel()
	r := Rule{Cells: 19, Value: 8}
	for _, tc := range []struct {
		name    string
		before  State
		d       int
		lineBet int64
		after   State
		paid    int64
	}{
		{"規格的例子", State{17, 512}, 2, 10, State{}, 672},
		{"沒有花蜜", State{17, 512}, 0, 10, State{17, 512}, 0},
		{"沒滿", State{3, 24}, 2, 5, State{5, 104}, 0},
		{"剛好滿", State{18, 144}, 1, 1, State{}, 152},
		{"溢出不留", State{18, 144}, 4, 2, State{}, 208},
		{"空的開始", State{}, 1, 1000, State{1, 8000}, 0},
	} {
		after, paid := r.Next(tc.before, tc.d, tc.lineBet)
		if after != tc.after || paid != tc.paid {
			t.Errorf("%s: 局後 %+v、付出 %d，應為 %+v、%d", tc.name, after, paid, tc.after, tc.paid)
		}
	}
}

// engine.md §5.8 的性質：0 ≤ m' < cells；存量等於目前各格存入值的和；V' 與 P 的上界；Σ 付出 + 存量 = Σ 存入。
// 種子固定一組加一個隨機的，失敗時印出種子。
func TestNextProperties(t *testing.T) {
	t.Parallel()
	const maxLineBet, reels, rows = 1000, 5, 3
	var b [8]byte
	_, _ = crand.Read(b[:])
	for _, seed := range []uint64{1, 2, 3, 20261216, binary.LittleEndian.Uint64(b[:])} {
		rng := &splitmix{x: seed}
		r := Rule{Cells: 2 + rng.IntN(30), Value: 1 + rng.Int64N(50)}
		var s State
		var cells []int64 // 目前每一格存入時的值
		var stored, paidSum int64
		for i := range 20_000 {
			d := 0
			if rng.IntN(3) == 0 {
				d = rng.IntN(reels*rows + 1)
			}
			lineBet := 1 + rng.Int64N(maxLineBet)
			next, paid := r.Next(s, d, lineBet)
			for range d {
				cells = append(cells, r.Value*lineBet)
			}
			stored += int64(d) * r.Value * lineBet
			paidSum += paid
			if len(cells) >= r.Cells {
				var sum int64
				for _, v := range cells {
					sum += v
				}
				if paid != sum {
					t.Fatalf("種子 %d 第 %d 局：付出 %d，應為各格的和 %d", seed, i, paid, sum)
				}
				cells = cells[:0]
			} else if paid != 0 {
				t.Fatalf("種子 %d 第 %d 局：沒滿卻付出 %d", seed, i, paid)
			}
			var sum int64
			for _, v := range cells {
				sum += v
			}
			switch {
			case next.Cells < 0 || next.Cells >= r.Cells || next.Cells != len(cells):
				t.Fatalf("種子 %d 第 %d 局：格數 %d，應為 %d（門檻 %d）", seed, i, next.Cells, len(cells), r.Cells)
			case next.Banked != sum:
				t.Fatalf("種子 %d 第 %d 局：存量 %d，應為各格的和 %d", seed, i, next.Banked, sum)
			case next.Banked > int64(r.Cells-1)*r.Value*maxLineBet:
				t.Fatalf("種子 %d 第 %d 局：存量 %d 超過上界", seed, i, next.Banked)
			case paid > int64(r.Cells-1+reels*rows)*r.Value*maxLineBet:
				t.Fatalf("種子 %d 第 %d 局：付出 %d 超過上界", seed, i, paid)
			case paidSum+next.Banked != stored:
				t.Fatalf("種子 %d 第 %d 局：付出合計 %d + 存量 %d ≠ 存入合計 %d", seed, i, paidSum, next.Banked, stored)
			}
			s = next
		}
	}
}

// ExpectedReturn = E[d] × value / units，E[d] = Σ_r rows × count_r / L_r（engine.md §5.8）。
func TestExpectedReturn(t *testing.T) {
	t.Parallel()
	c := compile(t, base, 25)
	// 每輪 4 格、各有 2、1、0 顆 N：E[d] = 2 × (2/4 + 1/4 + 0) = 3/2；× 8 / 25 = 12/25。
	strips := [][]sim.Symbol{{1, 1, 0, 0}, {1, 0, 0, 2}, {0, 0, 2, 0}}
	got, err := c.ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	if want := big.NewRat(12, 25); got.Cmp(want) != 0 {
		t.Errorf("期望值 %s，應為 %s", got.RatString(), want.RatString())
	}
	if _, err := c.ExpectedReturn(strips[:2]); !errors.Is(err, ErrStrips) {
		t.Errorf("輪帶少一條: 錯誤 %v，應為 ErrStrips", err)
	}
	unbound, _ := New().Compile(title(), fakeParams{p: base})
	if _, err := unbound.ExpectedReturn(strips); !errors.Is(err, ErrUnbound) {
		t.Errorf("沒綁定: 錯誤 %v，應為 ErrUnbound", err)
	}
}

// 從資料檔載入時：不合規的參數經載入器包成 engine.ErrMechanic，而且確實是這個機制拒絕的；
// 合規時收集條的期望值算進宣告的 RTP（engine.md §3.4）：路數 1/2 + 收集條 3 × 1/10 = 4/5，少算收集條的 1/2 載入不了。
func TestLoaderUsesMeter(t *testing.T) {
	t.Parallel()
	reg, err := engine.NewRegistry(ways.New(), New())
	if err != nil {
		t.Fatal(err)
	}
	for name, params := range map[string]string{
		"符號不是 scatter": `{symbol: ACE, cells: 19, value: 1}`,
		"格數太少":         `{symbol: NECTAR, cells: 1, value: 1}`,
		"多一個欄位":        `{symbol: NECTAR, cells: 19, value: 1, bonus: 1}`,
	} {
		_, bad := engine.Load(meterFS(params, "4/5"), "t", reg)
		if !errors.Is(bad, engine.ErrMechanic) || !errors.Is(bad, ErrParams) {
			t.Errorf("%s：%v", name, bad)
		}
	}
	if _, short := engine.Load(meterFS(`{symbol: NECTAR, cells: 19, value: 1}`, "1/2"), "t", reg); !errors.Is(short, engine.ErrRTPMismatch) {
		t.Errorf("只宣告路數的 RTP：%v，應為 ErrRTPMismatch", short)
	}
	set, err := engine.Load(meterFS(`{symbol: NECTAR, cells: 19, value: 1}`, "4/5"), "t", reg)
	if err != nil {
		t.Fatalf("合規的資料：%v", err)
	}
	steps := set.Versions[0].Machine.Steps()
	r, ok := steps[len(steps)-1].(interface{ Rule() Rule })
	if !ok || r.Rule() != (Rule{Cells: 19, Value: 1}) {
		t.Errorf("載入後找不到收集條的規則：%v", steps)
	}
}

// meterFS 是 3 輪 2 列的合成款式：路數加收集條。每輪 N N A A：E[A 格數] = 1，路數 5 × 1 / 10 = 1/2；E[d] = 3 × 2 × 2/4 = 3。
func meterFS(params, rtp string) fstest.MapFS {
	return fstest.MapFS{
		"t/title.yaml": {Data: []byte(`schema: slots.title/v1
id: t
name: 測試
grid: {reels: 3, rows: 2}
symbols:
  - {code: A, id: ACE, name: A, kind: normal}
  - {code: N, id: NECTAR, name: 花蜜, kind: scatter}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: 3, units: 10}
  - id: meter
    params: ` + params + `
paytable: paytable.yaml
versions:
  - {id: v, reels: reels/v.yaml, rtp: "` + rtp + `"}
default_version: v
`)},
		"t/paytable.yaml": {Data: []byte("pays:\n  ACE: {3: 5}\n")},
		"t/reels/v.yaml":  {Data: []byte("strips:\n  - \"N N A A\"\n  - \"N N A A\"\n  - \"N N A A\"\n")},
	}
}

// splitmix 是 splitmix64：性質測試用的可重現亂數（機制套件不用 math/rand）。
type splitmix struct{ x uint64 }

func (s *splitmix) next() uint64 {
	s.x += 0x9e3779b97f4a7c15
	z := s.x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// IntN 是 0 … n−1。
func (s *splitmix) IntN(n int) int { return int(s.next() % uint64(n)) }

// Int64N 是 0 … n−1。
func (s *splitmix) Int64N(n int64) int64 { return int64(s.next() % uint64(n)) }

// 數學報告看收集條的方式（engine.md §13 第 3 項）：類別是盤面上的收集符號數 d，這一類的「追加」是存入的 d × value 線注（固定）；
// 一局最多付出「差一格就滿的存量 + 這一局存入」，沒有收集符號的局不會滿。
func TestReportView(t *testing.T) {
	t.Parallel()
	c := compile(t, base, 25)
	n, a := sim.Symbol(1), sim.Symbol(0)
	if c.Classes() != 7 || c.Class([]sim.Symbol{n, a, n, a, a, n}) != 3 || c.Class([]sim.Symbol{a, a, a, a, a, a}) != 0 {
		t.Fatalf("類別：%d 個，三顆 %d，沒有 %d", c.Classes(), c.Class([]sim.Symbol{n, a, n, a, a, n}), c.Class([]sim.Symbol{a, a, a, a, a, a}))
	}
	for d := range 7 {
		mean, second := c.Moments(d)
		low, high := c.Bounds(d)
		v := int64(d) * 8
		if mean.Cmp(big.NewRat(v, 1)) != 0 || second.Cmp(big.NewRat(v*v, 1)) != 0 || low != v || high != v {
			t.Errorf("d = %d：動差 %s、%s，上下限 %d、%d，要 %d、%d、%d、%d", d, mean, second, low, high, v, v*v, v, v)
		}
		want := int64(0)
		if d > 0 {
			want = int64(18+d) * 8
		}
		if c.Paid(d) != want {
			t.Errorf("d = %d：最多付出 %d，要 %d", d, c.Paid(d), want)
		}
	}
	if name, _, _ := c.Describe(); name != "收集條" {
		t.Errorf("名稱 %q", name)
	}
}

// 手算的節奏：門檻 2 格、每局一半機率存 1 格，兩局滿一次、每次滿 2 格；門檻 3 格、每局一半機率存 2 格，
// 兩次存入就滿（共 4 格），平均 4 局滿一次。
func TestFillByHand(t *testing.T) {
	t.Parallel()
	half := big.NewRat(1, 2)
	zero := func() *big.Rat { return new(big.Rat) }
	for _, tc := range []struct {
		name  string
		cells int
		p     []*big.Rat
		rate  *big.Rat
		total int
	}{
		{"每局存 1 格", 2, []*big.Rat{half, half, zero(), zero(), zero(), zero(), zero()}, big.NewRat(1, 4), 2},
		{"每局存 2 格", 3, []*big.Rat{half, zero(), half, zero(), zero(), zero(), zero()}, big.NewRat(1, 4), 4},
	} {
		c := compile(t, params{Symbol: "NECTAR", Cells: tc.cells, Value: 8}, 25)
		rate, at, err := c.Fill(tc.p)
		if err != nil {
			t.Fatalf("%s：%v", tc.name, err)
		}
		if rate.Cmp(tc.rate) != 0 || len(at) != tc.cells+6 || at[tc.total].Cmp(big.NewRat(1, 1)) != 0 {
			t.Errorf("%s：每局滿格 %s（要 %s），滿格時的格數分布 %v（要全在 %d）", tc.name, rate, tc.rate, at, tc.total)
		}
	}
}

// 機率不合、或收集符號永遠不出現（永遠不會滿）時，算不出節奏。
func TestFillRejects(t *testing.T) {
	t.Parallel()
	c := compile(t, base, 25)
	r := big.NewRat
	for name, p := range map[string][]*big.Rat{
		"長度不對":  {r(1, 2), r(1, 2)},
		"和不是 1": {r(1, 2), r(1, 3), r(0, 1), r(0, 1), r(0, 1), r(0, 1), r(0, 1)},
		"有負的":   {r(3, 2), r(-1, 2), r(0, 1), r(0, 1), r(0, 1), r(0, 1), r(0, 1)},
		"永遠不出現": {r(1, 1), r(0, 1), r(0, 1), r(0, 1), r(0, 1), r(0, 1), r(0, 1)},
	} {
		if _, _, err := c.Fill(p); !errors.Is(err, ErrChain) {
			t.Errorf("%s：%v，要 ErrChain", name, err)
		}
	}
}

// 節奏的兩個獨立核對（隨機的門檻與存入機率）：
// 每局平均存入的格數 = 每局滿格的機率 × 滿格時平均的總格數（每一輪存進去的格數全部在滿格時付出），而且滿格時的格數分布加起來是 1；
// 從 0 格起照轉移逐局推格數的分布（浮點數），夠多局之後每局滿格的機率趨近精確值。
func TestFillProperties(t *testing.T) {
	t.Parallel()
	var b [8]byte
	_, _ = crand.Read(b[:])
	for _, seed := range []uint64{1, 2, 3, 20261216, binary.LittleEndian.Uint64(b[:])} {
		rng := &splitmix{x: seed}
		cells := 2 + rng.IntN(29)
		weights := make([]int64, 7)
		var total int64
		for d := range weights {
			if d == 0 || rng.IntN(3) > 0 {
				weights[d] = 1 + rng.Int64N(20)
				total += weights[d]
			}
		}
		p := make([]*big.Rat, len(weights))
		ed := new(big.Rat)
		for d, w := range weights {
			p[d] = big.NewRat(w, total)
			ed.Add(ed, big.NewRat(int64(d)*w, total))
		}
		c := compile(t, params{Symbol: "NECTAR", Cells: cells, Value: 8}, 25)
		rate, at, err := c.Fill(p)
		if err != nil {
			if weights[0] == total {
				continue
			}
			t.Fatalf("種子 %d：%v", seed, err)
		}
		sum, mean := new(big.Rat), new(big.Rat)
		for j, x := range at {
			sum.Add(sum, x)
			mean.Add(mean, new(big.Rat).Mul(x, big.NewRat(int64(j), 1)))
			if j < cells && x.Sign() != 0 {
				t.Fatalf("種子 %d：沒滿的 %d 格有機率 %s", seed, j, x)
			}
		}
		if sum.Cmp(big.NewRat(1, 1)) != 0 || new(big.Rat).Mul(rate, mean).Cmp(ed) != 0 {
			t.Fatalf("種子 %d（門檻 %d、權重 %v）：分布和 %s，滿格機率 × 平均格數 %s，每局平均存入 %s", seed, cells, weights, sum, new(big.Rat).Mul(rate, mean), ed)
		}
		pf := make([]float64, len(p))
		for d := range p {
			pf[d], _ = p[d].Float64()
		}
		dist := make([]float64, cells)
		dist[0] = 1
		var fill float64
		for range 20_000 {
			next := make([]float64, cells)
			fill = 0
			for m, x := range dist {
				for d, q := range pf {
					if m+d >= cells {
						fill += x * q
						next[0] += x * q
					} else {
						next[m+d] += x * q
					}
				}
			}
			dist = next
		}
		if exact, _ := rate.Float64(); fill-exact > 1e-9 || exact-fill > 1e-9 {
			t.Fatalf("種子 %d（門檻 %d、權重 %v）：逐局推 %.12f，精確 %.12f", seed, cells, weights, fill, exact)
		}
	}
}
