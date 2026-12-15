package holdrespin

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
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

// fakeEval 是判獎機制的替身：不付錢，只宣告 units 與判獎種類（空字串當成 ways）。
type fakeEval struct {
	units int64
	judge string
}

func (fakeEval) Apply(*sim.Spin) error { return nil }
func (e fakeEval) Info() mech.Info {
	j := e.judge
	if j == "" {
		j = "ways"
	}
	return mech.Info{Units: e.units, Judge: j}
}
func (fakeEval) ExpectedReturn([][]sim.Symbol) (*big.Rat, error) { return new(big.Rat), nil }

// script 是照順序吐出 u 的亂數來源（game-rules §4 的 u；draw 編號不看）。
type script struct {
	us []uint64
	at int
}

func (s *script) Uint64(uint16) uint64 {
	u := s.us[s.at]
	s.at++
	return u
}

// 測試款式：3 輪 2 列（6 格），A 一般、C scatter；每輪 C C A A，停點 0 = (C, C)、1 = (C, A)、2 = (A, A)。
func title() *sim.Title {
	return &sim.Title{
		ID: "test", Name: "測試", Reels: 3, Rows: 2,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "C", ID: "CLUSTER", Kind: sim.Scatter}},
		Pays:    [][]int64{make([]int64, 4), make([]int64, 4)},
	}
}

var base = params{Symbol: "CLUSTER", Trigger: 3, Respins: 2, Odds: "1/3", Values: []int64{1, 2, 3}, Full: 7}

func compile(tb testing.TB, p params) *compiled {
	tb.Helper()
	c, err := New().Compile(title(), fakeParams{p: p})
	if err != nil {
		tb.Fatal(err)
	}
	if err := c.(mech.Binder).Bind(fakeEval{units: 10}); err != nil {
		tb.Fatal(err)
	}
	return c.(*compiled)
}

func machine(tb testing.TB, c *compiled) *sim.Machine {
	tb.Helper()
	strip := []sim.Symbol{1, 1, 0, 0}
	m, err := sim.NewMachine(sim.Config{Title: title(), Version: "v", Units: 10, Strips: [][]sim.Symbol{strip, strip, strip}, Steps: []sim.Step{fakeEval{units: 10}, c}})
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// engine.md §5.6 的每一步，照手算：停點 0、1、2 → 盤面 C C ／ C A ／ A A，3 顆觸發；面額依格子順序抽；
// 第 1 轉第 4 格出新的（u mod 3 = 0）立刻抽面額、次數補回；第 2 轉都沒出、剩 1 次；第 3 轉第 5、6 格都出、全滿結束。
func TestApplyFollowsSteps(t *testing.T) {
	t.Parallel()
	const rej = math.MaxUint64 // 2^64 mod 3 = 1：u = 2^64 − 1 要丟掉重抽（game-rules §4）
	for _, tc := range []struct {
		name  string
		us    []uint64
		draws int
	}{
		{"不重抽", []uint64{0, 1, 2, 0, 1, 2, 0, 4, 1, 1, 4, 5, 0, 2, 3, 0}, 16},
		// 面額的第一次抽樣與第 2 轉第 5 格的抽樣各丟一次：後面的 u 跟著順延，結果不變，多用兩次抽樣（驗收 G6）。
		{"面額與重轉各重抽一次", []uint64{0, 1, 2, rej, 0, 1, 2, 0, 4, 1, 1, rej, 4, 5, 0, 2, 3, 0}, 18},
	} {
		r, err := machine(t, compile(t, base)).Spin(&script{us: tc.us}, 2)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		subs := [][]int64{{10, 20, 30, 20, 0, 0}, {10, 20, 30, 20, 0, 0}, {10, 20, 30, 20, 30, 10}}
		if !slices.Equal(r.Values, []int64{10, 20, 30, 0, 0, 0}) || len(r.Subs) != len(subs) {
			t.Fatalf("%s: 觸發時面額 %v、%d 轉", tc.name, r.Values, len(r.Subs))
		}
		for i, want := range subs {
			if s := r.Subs[i]; !slices.Equal(s.Values, want) || s.Stops != nil || s.Window != nil || s.Wins != nil {
				t.Errorf("%s: 第 %d 轉 %+v，面額應為 %v", tc.name, i+1, s, want)
			}
		}
		wins := []sim.Win{{Symbol: 1, Count: 6, Multiplier: 120, Amount: 240}, {Symbol: 1, Count: 6, Multiplier: 70, Amount: 140}}
		if !slices.Equal(r.Wins, wins) || r.TotalWin != 380 || r.Draws != tc.draws {
			t.Errorf("%s: 贏分 %+v、總贏分 %d、抽樣 %d 次；應為 %+v、380、%d", tc.name, r.Wins, r.TotalWin, r.Draws, wins, tc.draws)
		}
	}
}

// 名目抽樣上限（V13）蓋得住最壞的情況：每一段補回都在最後一轉才出一顆，每一轉都走過全部空格。
// 3 顆觸發、2 次：空格 3 → 2 → 1，每段 2 × 空格 + 1 次面額；加上觸發時的 3 次面額與 3 個停點，共 21 次。
func TestWorstCaseDraws(t *testing.T) {
	t.Parallel()
	c := compile(t, base)
	us := []uint64{
		0, 1, 2, // 停點：C C ／ C A ／ A A
		0, 0, 0, // 觸發時的面額
		1, 1, 1, 1, 1, 0, 0, // 空格 3：第 1 轉都沒出，第 2 轉最後一格出、抽面額
		1, 1, 1, 0, 0, // 空格 2
		1, 0, 0, // 空格 1：全滿結束
	}
	r, err := machine(t, c).Spin(&script{us: us}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Draws != len(us) || len(r.Subs) != 6 {
		t.Fatalf("抽樣 %d 次、%d 轉；應為 %d 次、6 轉", r.Draws, len(r.Subs), len(us))
	}
	if extra := r.Draws - 3; extra > c.Info().MaxDraws {
		t.Errorf("停點之外抽了 %d 次，超過宣告的名目上限 %d", extra, c.Info().MaxDraws)
	}
	wins := []sim.Win{{Symbol: 1, Count: 6, Multiplier: 60, Amount: 60}, {Symbol: 1, Count: 6, Multiplier: 70, Amount: 70}}
	if !slices.Equal(r.Wins, wins) {
		t.Errorf("贏分 %+v，應為 %+v", r.Wins, wins)
	}
}

// V8 最後一項：判獎機制只接 ways 或 lines；別的判獎（或沒有宣告種類）整款載入失敗。
func TestBindOnlyWaysOrLines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		judge string
		ok    bool
	}{{"ways", true}, {"lines", true}, {"cascade", false}, {"hold-respin", false}} {
		c, err := New().Compile(title(), fakeParams{p: base})
		if err != nil {
			t.Fatal(err)
		}
		err = c.(mech.Binder).Bind(fakeEval{units: 10, judge: tc.judge})
		if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, ErrParams)) {
			t.Errorf("判獎 %q：%v", tc.judge, err)
		}
	}
	c, err := New().Compile(title(), fakeParams{p: base})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.(mech.Binder).Bind(noJudge{}); !errors.Is(err, ErrParams) {
		t.Errorf("沒宣告判獎種類：%v", err)
	}
}

// noJudge 是沒有宣告判獎種類的判獎機制。
type noJudge struct{ fakeEval }

func (noJudge) Info() mech.Info { return mech.Info{Units: 10} }

// 沒觸發時不抽亂數、不記面額與子局；次數用完時只付收集、不付滿盤獎。
func TestNoTriggerAndRunOut(t *testing.T) {
	t.Parallel()
	m := machine(t, compile(t, base))
	r, err := m.Spin(&script{us: []uint64{1, 2, 2}}, 1) // C A ／ A A ／ A A：1 顆
	if err != nil || r.Draws != 3 || r.Values != nil || r.Subs != nil || r.Wins != nil {
		t.Fatalf("沒觸發：%+v、%v", r, err)
	}
	// 3 顆觸發後兩轉都沒出：剩 2 → 1 → 0，收 3 顆的面額。
	r, err = m.Spin(&script{us: []uint64{0, 1, 2, 2, 2, 2, 1, 1, 1, 1, 1, 1}}, 1)
	if err != nil || len(r.Subs) != 2 || !slices.Equal(r.Wins, []sim.Win{{Symbol: 1, Count: 3, Multiplier: 90, Amount: 90}}) {
		t.Fatalf("次數用完：%+v、%v", r, err)
	}
}

// 還沒綁定判獎機制就開獎是程式錯誤，不能默默把面額當成 0。
func TestApplyNeedsBind(t *testing.T) {
	t.Parallel()
	c, err := New().Compile(title(), fakeParams{p: base})
	if err != nil {
		t.Fatal(err)
	}
	strip := []sim.Symbol{1, 1, 0, 0}
	m, err := sim.NewMachine(sim.Config{Title: title(), Version: "v", Units: 10, Strips: [][]sim.Symbol{strip, strip, strip}, Steps: []sim.Step{c}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Spin(&script{us: []uint64{0, 1, 2, 0, 0, 0}}, 1); !errors.Is(err, ErrUnbound) {
		t.Fatalf("沒綁定就開獎：%v", err)
	}
}

// V8（驗收 G4）：每一種不合規的參數各一份，都要被拒。
func TestCompileRejects(t *testing.T) {
	t.Parallel()
	edit := func(f func(*params)) params {
		p := base
		p.Values = slices.Clone(base.Values)
		f(&p)
		return p
	}
	many := make([]int64, maxValues+1)
	for i := range many {
		many[i] = 1
	}
	for name, p := range map[string]params{
		"符號不存在":         edit(func(p *params) { p.Symbol = "NOPE" }),
		"符號不是 scatter":  edit(func(p *params) { p.Symbol = "ACE" }),
		"觸發是 0":         edit(func(p *params) { p.Trigger = 0 }),
		"觸發超過格數":        edit(func(p *params) { p.Trigger = 7 }),
		"重轉次數是 0":       edit(func(p *params) { p.Respins = 0 }),
		"重轉次數超過 10":     edit(func(p *params) { p.Respins = 11 }),
		"機率是 1":         edit(func(p *params) { p.Odds = "3/3" }),
		"機率是 0":         edit(func(p *params) { p.Odds = "0/3" }),
		"機率大於 1":        edit(func(p *params) { p.Odds = "4/3" }),
		"機率不是既約":        edit(func(p *params) { p.Odds = "2/6" }),
		"分母超過 2^32":     edit(func(p *params) { p.Odds = "1/4294967297" }),
		"機率不是分數":        edit(func(p *params) { p.Odds = "0.25" }),
		"面額表是空的":        edit(func(p *params) { p.Values = nil }),
		"面額有 0":         edit(func(p *params) { p.Values[1] = 0 }),
		"面額超過 10,000":   edit(func(p *params) { p.Values[1] = maxValue + 1 }),
		"面額表超過 64 格":    edit(func(p *params) { p.Values = many }),
		"滿盤獎是負的":        edit(func(p *params) { p.Full = -1 }),
		"滿盤獎超過 100,000": edit(func(p *params) { p.Full = maxFull + 1 }),
	} {
		if _, err := New().Compile(title(), fakeParams{p: p}); !errors.Is(err, ErrParams) {
			t.Errorf("%s：%v", name, err)
		}
	}
	paid := title()
	paid.Pays[1][3] = 5
	if _, err := New().Compile(paid, fakeParams{p: base}); !errors.Is(err, ErrParams) {
		t.Errorf("scatter 有賠付：%v", err)
	}
	if _, err := New().Compile(title(), fakeParams{p: base, err: errors.New("多一個欄位")}); !errors.Is(err, ErrParams) {
		t.Errorf("參數解不開：%v", err)
	}
	// 邊界上的值都收（分母剛好 2^32、面額表剛好 64 格、滿盤獎 0）。
	ok := edit(func(p *params) {
		p.Odds, p.Values, p.Full, p.Trigger, p.Respins = "1/4294967296", many[:maxValues], 0, 6, 10
	})
	if _, err := New().Compile(title(), fakeParams{p: ok}); err != nil {
		t.Errorf("邊界值被拒：%v", err)
	}
}

// 標準參數照 engine.md §5.6 的順序；名目抽樣上限 = 格數 + respins × (格數 − trigger + 1) × (格數 − trigger)（V13）。
func TestInfo(t *testing.T) {
	t.Parallel()
	c := compile(t, base)
	want := mech.Info{Canonical: "symbol=CLUSTER;trigger=3;respins=2;odds=1/3;values=1,2,3;full=7", MaxDraws: 6 + 2*4*3, UsesScatter: true}
	if got := c.Info(); got != want {
		t.Errorf("Info = %+v，應為 %+v", got, want)
	}
	if New().ID() != "hold-respin" || New().Kind() != mech.Feature {
		t.Error("id 或角色不對")
	}
}

// 鏈與逐一列舉「每一轉哪些空格出新的」的機率樹相同（兩種算法互相驗證）。
func TestChainMatchesEnumeration(t *testing.T) {
	t.Parallel()
	for _, p := range []params{base, {Symbol: "CLUSTER", Trigger: 1, Respins: 3, Odds: "2/5", Values: []int64{1}, Full: 0}} {
		c := compile(t, p)
		m := c.Chain()
		prob := new(big.Rat).SetFrac64(int64(c.num), int64(c.den))
		for k := p.Trigger; k <= 6; k++ {
			el, el2, full := new(big.Rat), new(big.Rat), new(big.Rat)
			var walk func(f, left int, w *big.Rat)
			walk = func(f, left int, w *big.Rat) {
				if f == 6 || left == 0 {
					fl := big.NewRat(int64(f), 1)
					el.Add(el, new(big.Rat).Mul(w, fl))
					el2.Add(el2, new(big.Rat).Mul(w, new(big.Rat).Mul(fl, fl)))
					if f == 6 {
						full.Add(full, w)
					}
					return
				}
				n := 6 - f
				for mask := range 1 << n { // 每個空格出或不出
					j, pw := 0, new(big.Rat).Set(w)
					for b := range n {
						if mask&(1<<b) != 0 {
							j++
							pw.Mul(pw, prob)
						} else {
							pw.Mul(pw, new(big.Rat).Sub(big.NewRat(1, 1), prob))
						}
					}
					if j > 0 {
						walk(f+j, p.Respins, pw)
					} else {
						walk(f, left-1, pw)
					}
				}
			}
			walk(k, p.Respins, big.NewRat(1, 1))
			if m.EL[k].Cmp(el) != 0 || m.EL2[k].Cmp(el2) != 0 || m.Full[k].Cmp(full) != 0 {
				t.Errorf("%+v k=%d：鏈 %v %v %v，列舉 %v %v %v", p, k, m.EL[k], m.EL2[k], m.Full[k], el, el2, full)
			}
		}
	}
}

// ExpectedReturn 與「逐一走過停點組合，觸發的組合乘上列舉出的條件期望值」相同；也與真實開獎的期望一致（每單位總押注）。
func TestExpectedReturnMatchesStops(t *testing.T) {
	t.Parallel()
	c := compile(t, base)
	strip := []sim.Symbol{1, 1, 0, 0}
	strips := [][]sim.Symbol{strip, strip, strip}
	got, err := c.ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	m := c.Chain()
	want := new(big.Rat)
	for s0 := range 4 {
		for s1 := range 4 {
			for s2 := range 4 {
				k := 0
				for _, st := range []int{s0, s1, s2} {
					for row := range 2 {
						if strip[(st+row)%4] == 1 {
							k++
						}
					}
				}
				if k < base.Trigger {
					continue
				}
				term := new(big.Rat).Mul(m.EL[k], big.NewRat(2, 1)) // 面額平均 (1+2+3)/3 = 2
				term.Add(term, new(big.Rat).Mul(m.Full[k], big.NewRat(base.Full, 1)))
				want.Add(want, term.Quo(term, big.NewRat(64, 1)))
			}
		}
	}
	if got.Cmp(want) != 0 {
		t.Errorf("ExpectedReturn = %v，逐一走過停點是 %v", got, want)
	}
	if _, err := c.ExpectedReturn(strips[:2]); !errors.Is(err, ErrStrips) {
		t.Errorf("輪帶條數不對：%v", err)
	}
}

// 第三款規格 §6.3 的表（neon-geode：5 × 3、trigger 6、respins 3、odds 1/12）：每個起始顆數的 E[L]、E[L²]、全滿機率，到小數第六位。
func TestChainMatchesGeodeSpec(t *testing.T) {
	t.Parallel()
	g := &sim.Title{
		ID: "g", Name: "g", Reels: 5, Rows: 3,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "C", ID: "CLUSTER", Kind: sim.Scatter}},
		Pays:    [][]int64{make([]int64, 6), make([]int64, 6)},
	}
	c, err := New().Compile(g, fakeParams{p: params{Symbol: "CLUSTER", Trigger: 6, Respins: 3, Odds: "1/12", Values: []int64{1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 4, 5, 8}, Full: 120}})
	if err != nil {
		t.Fatal(err)
	}
	m := c.(*compiled).Chain()
	for k, want := range map[int][3]float64{
		6:  {10.187597, 109.800468, 2.354654e-2},
		7:  {10.489737, 114.965358, 2.506245e-2},
		8:  {10.844271, 121.500849, 2.732119e-2},
		9:  {11.255535, 129.647666, 3.080206e-2},
		10: {11.726873, 139.651170, 3.642903e-2},
	} {
		el, _ := m.EL[k].Float64()
		el2, _ := m.EL2[k].Float64()
		full, _ := m.Full[k].Float64()
		if math.Abs(el-want[0]) > 5e-7 || math.Abs(el2-want[1]) > 5e-7 || math.Abs(full-want[2])/want[2] > 5e-7 {
			t.Errorf("k=%d：E[L]=%.6f E[L²]=%.6f P(全滿)=%.6e，規格是 %v", k, el, el2, full, want)
		}
	}
}

// Moments 與「逐一列舉收集總額的完整分布」相同（不經 E[L]、Var(V) 的公式）；Bounds 是那個分布的最小與最大值。
func TestMomentsMatchDistribution(t *testing.T) {
	t.Parallel()
	c := compile(t, base)
	if c.Classes() != 7 || c.Class(syms("CCAAAA")) != 0 || c.Class(syms("CCACAA")) != 3 || c.Class(syms("CCCCCC")) != 6 {
		t.Fatal("類別不對")
	}
	p := big.NewRat(1, 3)
	q := new(big.Rat).Sub(big.NewRat(1, 1), p)
	third := big.NewRat(1, int64(len(base.Values)))
	type state struct {
		f, r int
		s    int64
	}
	for k := base.Trigger; k <= 6; k++ {
		dist := map[state]*big.Rat{{k, base.Respins, 0}: big.NewRat(1, 1)}
		for range k { // 起始的 k 顆各抽一次面額
			next := map[state]*big.Rat{}
			for st, w := range dist {
				for _, v := range base.Values {
					add(next, state{st.f, st.r, st.s + v}, new(big.Rat).Mul(w, third))
				}
			}
			dist = next
		}
		final := map[int64]*big.Rat{} // 收集總額（線注）→ 機率
		for len(dist) > 0 {
			next := map[state]*big.Rat{}
			for st, w := range dist {
				if st.f == 6 || st.r == 0 {
					total := st.s
					if st.f == 6 {
						total += base.Full
					}
					add(final, total*10, w)
					continue
				}
				n := 6 - st.f
				for j := 0; j <= n; j++ { // j 顆新的，每顆各抽面額
					sums := map[int64]*big.Rat{0: new(big.Rat).Mul(w, binom(n, j, p, q))}
					for range j {
						more := map[int64]*big.Rat{}
						for s, x := range sums {
							for _, v := range base.Values {
								add(more, s+v, new(big.Rat).Mul(x, third))
							}
						}
						sums = more
					}
					for s, x := range sums {
						if j > 0 {
							add(next, state{st.f + j, base.Respins, st.s + s}, x)
						} else {
							add(next, state{st.f, st.r - 1, st.s}, x)
						}
					}
				}
			}
			dist = next
		}
		mean, second := new(big.Rat), new(big.Rat)
		low, high := int64(math.MaxInt64), int64(0)
		for f, w := range final {
			x := big.NewRat(f, 1)
			mean.Add(mean, new(big.Rat).Mul(w, x))
			second.Add(second, new(big.Rat).Mul(w, new(big.Rat).Mul(x, x)))
			low, high = min(low, f), max(high, f)
		}
		gotMean, gotSecond := c.Moments(k)
		if gotMean.Cmp(mean) != 0 || gotSecond.Cmp(second) != 0 {
			t.Errorf("k=%d：Moments %v、%v，完整分布 %v、%v", k, gotMean, gotSecond, mean, second)
		}
		if l, h := c.Bounds(k); l != low || h != high {
			t.Errorf("k=%d：Bounds %d、%d，完整分布 %d、%d", k, l, h, low, high)
		}
	}
	for k := range base.Trigger { // 沒觸發（0）與不會出現的類別（1 … trigger−1）都是 0
		m, s := c.Moments(k)
		if l, h := c.Bounds(k); m.Sign() != 0 || s.Sign() != 0 || l != 0 || h != 0 {
			t.Errorf("類別 %d 要是 0：%v %v %d %d", k, m, s, l, h)
		}
	}
}

func add[K comparable](m map[K]*big.Rat, k K, w *big.Rat) {
	if m[k] == nil {
		m[k] = new(big.Rat)
	}
	m[k].Add(m[k], w)
}

// syms 把 "CA…" 轉成測試款式的符號（A = 0、C = 1）。
func syms(s string) []sim.Symbol {
	out := make([]sim.Symbol, len(s))
	for i := range s {
		if s[i] == 'C' {
			out[i] = 1
		}
	}
	return out
}

// 驗收 G4：從資料檔載入時，不合規的參數經載入器包成 engine.ErrMechanic，而且確實是這個機制拒絕的（不是資料檔別處寫錯）。
func TestLoaderRejectsBadParams(t *testing.T) {
	t.Parallel()
	reg, err := engine.NewRegistry(ways.New(), New())
	if err != nil {
		t.Fatal(err)
	}
	for name, params := range map[string]string{
		"符號不是 scatter": `{symbol: ACE, trigger: 3, respins: 2, odds: "1/3", values: [1, 2, 3], full: 7}`,
		"機率不是既約":       `{symbol: CLUSTER, trigger: 3, respins: 2, odds: "2/6", values: [1, 2, 3], full: 7}`,
		"面額有 0":        `{symbol: CLUSTER, trigger: 3, respins: 2, odds: "1/3", values: [1, 0, 3], full: 7}`,
		"多一個欄位":        `{symbol: CLUSTER, trigger: 3, respins: 2, odds: "1/3", values: [1, 2, 3], full: 7, bonus: 1}`,
	} {
		_, bad := engine.Load(titleFS(params), "t", reg)
		if !errors.Is(bad, engine.ErrMechanic) || !errors.Is(bad, ErrParams) {
			t.Errorf("%s：%v", name, bad)
		}
	}
	// 對照：參數合規時過了機制這關，只差宣告的 RTP 不對（資料檔其他地方都沒寫錯，上面的失敗確實來自參數）。
	_, err = engine.Load(titleFS(`{symbol: CLUSTER, trigger: 3, respins: 2, odds: "1/3", values: [1, 2, 3], full: 7}`), "t", reg)
	if !errors.Is(err, engine.ErrRTPMismatch) || errors.Is(err, engine.ErrMechanic) {
		t.Errorf("合規的參數：%v", err)
	}
}

// titleFS 是 3 輪 2 列的合成款式：路數加鎖定重轉，params 是鎖定重轉的參數。
func titleFS(params string) fstest.MapFS {
	return fstest.MapFS{
		"t/title.yaml": {Data: []byte(`schema: slots.title/v1
id: t
name: 測試
grid: {reels: 3, rows: 2}
symbols:
  - {code: A, id: ACE, name: A, kind: normal}
  - {code: C, id: CLUSTER, name: 晶簇, kind: scatter}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: 3, units: 10}
  - id: hold-respin
    params: ` + params + `
paytable: paytable.yaml
versions:
  - {id: v, reels: reels/v.yaml, rtp: "1/2"}
default_version: v
`)},
		"t/paytable.yaml": {Data: []byte("pays:\n  ACE: {3: 5}\n")},
		"t/reels/v.yaml":  {Data: []byte("strips:\n  - \"C C A A\"\n  - \"C C A A\"\n  - \"C C A A\"\n")},
	}
}
