package lines

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// fakeParams 直接把值填進參數結構，不經過 YAML。
type fakeParams struct {
	min   int
	lines [][]int
	err   error
}

func (p fakeParams) Decode(v any) error {
	v.(*params).MinCount = p.min
	v.(*params).LinesFile = "lines.yaml"
	return p.err
}

func (p fakeParams) DecodeFile(name string, v any) error {
	if name != "lines.yaml" {
		return fmt.Errorf("讀了 %q", name)
	}
	v.(*linesFile).Lines = p.lines
	return p.err
}

// 符號表照 neon-orchard §2 的順序，賠付照 §3；S 是測試加的 scatter。
const codes = "W7BMGPLCS"

func title() *sim.Title {
	pays := map[byte][3]int64{
		'W': {50, 250, 1000}, '7': {50, 200, 1000}, 'B': {30, 120, 500}, 'M': {25, 80, 300},
		'G': {15, 50, 150}, 'P': {12, 40, 120}, 'L': {10, 25, 100}, 'C': {8, 20, 60},
	}
	t := &sim.Title{ID: "test-title", Reels: 5, Rows: 3}
	for i := range len(codes) {
		kind := sim.Normal
		switch codes[i] {
		case 'W':
			kind = sim.Wild
		case 'S':
			kind = sim.Scatter
		}
		t.Symbols = append(t.Symbols, sim.SymbolDef{Code: codes[i : i+1], ID: codes[i : i+1], Kind: kind})
		p := pays[codes[i]]
		t.Pays = append(t.Pays, []int64{0, 0, 0, p[0], p[1], p[2]})
	}
	return t
}

func syms(s string) []sim.Symbol {
	fields := strings.Fields(s)
	out := make([]sim.Symbol, len(fields))
	for i, f := range fields {
		out[i] = sim.Symbol(strings.Index(codes, f))
	}
	return out
}

func compile(tb testing.TB, t *sim.Title, p fakeParams) mech.Compiled {
	tb.Helper()
	c, err := New().Compile(t, p)
	if err != nil {
		tb.Fatalf("Compile: %v", err)
	}
	return c
}

func machine(tb testing.TB, t *sim.Title, c mech.Compiled, strips [][]sim.Symbol) *sim.Machine {
	tb.Helper()
	m, err := sim.NewMachine(sim.Config{Title: t, Units: c.Info().Units, Strips: strips, Steps: []sim.Step{c}})
	if err != nil {
		tb.Fatalf("NewMachine: %v", err)
	}
	return m
}

var middle = [][]int{{1, 1, 1, 1, 1}}

// 判獎規則：neon-orchard §5 與 engine.md §5.3。每列一條線上的五個符號。
func TestLineEvaluation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line   string
		symbol string // 空字串 = 沒中
		count  int
		pay    int64
	}{
		// neon-orchard §5 的例子。
		{"W L L L L", "L", 5, 100},
		{"W W W 7 7", "7", 5, 1000},
		{"W W W B C", "B", 4, 120},
		{"W W W G C", "W", 3, 50}, // Wild 3 連 50 與 GRAPE 4 連 50 同分，記 WILD
		// Wild 連線。
		{"W W W W W", "W", 5, 1000},
		{"W W W W C", "W", 4, 250}, // Wild 4 連 250 > CHERRY 5 連 60
		{"W W W W 7", "7", 5, 1000},
		{"W W W C L", "W", 3, 50}, // Wild 3 連 50 > CHERRY 4 連 20
		{"W W 7 C C", "7", 3, 50},
		{"W W C 7 7", "C", 3, 8},
		// Wild 在中間與結尾代替。
		{"7 W 7 W 7", "7", 5, 1000},
		{"C C W L L", "C", 3, 8},
		{"C C C C W", "C", 5, 60},
		// 不連續、從第 2 輪才開始、2 連都不賠。
		{"C C L C C", "", 0, 0},
		{"L C C C C", "", 0, 0},
		{"C C 7 7 7", "", 0, 0},
		{"W C L L L", "", 0, 0},
		{"W W S W W", "", 0, 0}, // scatter 不參與，Wild 也不代替它
		{"S S S S S", "", 0, 0},
		{"W W W S S", "W", 3, 50},
		{"C C C S C", "C", 3, 8},
	} {
		tl := title()
		c := compile(t, tl, fakeParams{min: 3, lines: middle})
		strips := make([][]sim.Symbol, 5)
		for i, s := range syms(tc.line) {
			strips[i] = []sim.Symbol{s, s, s}
		}
		s := machine(t, tl, c, strips).NewSpin(nil)
		for reel := range 5 {
			s.SetStop(reel, 0)
		}
		total, err := s.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if total != tc.pay || (tc.pay > 0) != (len(s.Wins()) == 1) {
			t.Errorf("%s：贏 %d 倍（%+v），應為 %d", tc.line, total, s.Wins(), tc.pay)
			continue
		}
		if tc.pay > 0 {
			w := s.Wins()[0]
			if got := tl.Symbols[w.Symbol].Code; got != tc.symbol || w.Count != tc.count || w.Line != 1 {
				t.Errorf("%s：記成線 %d 的 %s %d 連，應為線 1 的 %s %d 連", tc.line, w.Line, got, w.Count, tc.symbol, tc.count)
			}
		}
	}
}

// 沒有 wild 的款式照樣判獎。
func TestTitleWithoutWild(t *testing.T) {
	t.Parallel()
	tl := title()
	tl.Symbols[0].Kind = sim.Normal
	c := compile(t, tl, fakeParams{min: 3, lines: middle})
	strips := make([][]sim.Symbol, 5)
	for i, s := range syms("W W W C C") {
		strips[i] = []sim.Symbol{s, s, s}
	}
	s := machine(t, tl, c, strips).NewSpin(nil)
	for reel := range 5 {
		s.SetStop(reel, 0)
	}
	if total, err := s.Evaluate(); err != nil || total != 50 {
		t.Errorf("W 當一般符號的 3 連贏 %d 倍（%v），應為 50", total, err)
	}
}

// 每條線各取自己的列，線號 1 起、照宣告順序輸出。
func TestLinesPickTheirRows(t *testing.T) {
	t.Parallel()
	tl := title()
	c := compile(t, tl, fakeParams{min: 3, lines: [][]int{{0, 0, 0, 0, 0}, {2, 2, 2, 2, 2}, {0, 1, 2, 1, 0}, {1, 1, 1, 1, 1}}})
	s := machine(t, tl, c, [][]sim.Symbol{syms("7 C L"), syms("B 7 L"), syms("G P 7"), syms("M C P"), syms("B B B")}).NewSpin(nil)
	for reel := range 5 {
		s.SetStop(reel, 0)
	}
	total, err := s.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	// 第 3 條線是 7 7 7 C B：SEVEN 3 連。
	if total != 50 || len(s.Wins()) != 1 || s.Wins()[0].Line != 3 {
		t.Errorf("贏 %d 倍、明細 %+v，應為線 3 贏 50", total, s.Wins())
	}
}

func TestCanonicalParams(t *testing.T) {
	t.Parallel()
	info := compile(t, title(), fakeParams{min: 3, lines: [][]int{{1, 1, 1, 1, 1}, {0, 1, 2, 1, 0}}}).Info()
	if want := "min_count=3;lines=1,1,1,1,1/0,1,2,1,0"; info.Canonical != want {
		t.Errorf("標準參數 %q，應為 %q", info.Canonical, want)
	}
	if info.Units != 2 || info.MaxDraws != 0 || info.UsesScatter {
		t.Errorf("宣告 %+v：兩條線的單位數應為 2、不再抽樣、不用 scatter", info)
	}
}

// engine.md §4 V8：每一種不合規的參數都被擋下。
func TestCompileRejectsBadParams(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("讀檔失敗")
	for name, tc := range map[string]struct {
		p      fakeParams
		mutate func(*sim.Title)
	}{
		"線太短":       {p: fakeParams{min: 3, lines: [][]int{{1, 1, 1, 1}}}},
		"線太長":       {p: fakeParams{min: 3, lines: [][]int{{1, 1, 1, 1, 1, 1}}}},
		"列超出盤面":     {p: fakeParams{min: 3, lines: [][]int{{1, 1, 3, 1, 1}}}},
		"列是負的":      {p: fakeParams{min: 3, lines: [][]int{{1, 1, -1, 1, 1}}}},
		"線重複":       {p: fakeParams{min: 3, lines: [][]int{{1, 1, 1, 1, 1}, {0, 0, 0, 0, 0}, {1, 1, 1, 1, 1}}}},
		"沒有線":       {p: fakeParams{min: 3}},
		"最少連線數太小":   {p: fakeParams{min: 1, lines: middle}},
		"最少連線數太大":   {p: fakeParams{min: 6, lines: middle}},
		"賠付小於最少連線數": {p: fakeParams{min: 4, lines: middle}},
		"2 連有賠付":    {p: fakeParams{min: 3, lines: middle}, mutate: func(t *sim.Title) { t.Pays[7][2] = 1 }},
		"參數讀不出來":    {p: fakeParams{min: 3, lines: middle, err: errBoom}},
	} {
		tl := title()
		if tc.mutate != nil {
			tc.mutate(tl)
		}
		_, err := New().Compile(tl, tc.p)
		if !errors.Is(err, ErrParams) {
			t.Errorf("%s：錯誤是 %v，應為 ErrParams", name, err)
		}
		if tc.p.err != nil && !errors.Is(err, errBoom) {
			t.Errorf("%s：錯誤 %v 沒有包著原因", name, err)
		}
	}
}

// 解析式的組合表對照暴力法：逐一走過全部符號組合，用真正的 Apply 判獎、以輪帶上的符號數加權。
func TestCombosMatchBruteForce(t *testing.T) {
	t.Parallel()
	strips := [][]sim.Symbol{
		syms("W 7 B C C L"), syms("W W 7 C L"), syms("7 C W S C C"), syms("C L W B"), syms("W C 7 7 L L S"),
	}
	tl := title()
	c := compile(t, tl, fakeParams{min: 3, lines: [][]int{{1, 1, 1, 1, 1}, {0, 2, 1, 0, 2}}})

	type key struct {
		symbol sim.Symbol
		count  int
	}
	want := make(map[key]uint64)
	single := compile(t, tl, fakeParams{min: 3, lines: middle})
	wantSum, cycle := int64(0), int64(1)
	for _, s := range strips {
		cycle *= int64(len(s))
	}
	var walk func(line []sim.Symbol)
	walk = func(line []sim.Symbol) {
		if len(line) < len(strips) {
			for _, s := range strips[len(line)] {
				walk(append(line, s))
			}
			return
		}
		cols := make([][]sim.Symbol, len(line))
		for i, s := range line {
			cols[i] = []sim.Symbol{s, s, s}
		}
		sp := machine(t, tl, single, cols).NewSpin(nil)
		for reel := range cols {
			sp.SetStop(reel, 0)
		}
		total, err := sp.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		wantSum += total
		for _, w := range sp.Wins() {
			want[key{w.Symbol, w.Count}]++
		}
	}
	walk(make([]sim.Symbol, 0, len(strips)))

	got := make(map[key]uint64)
	for _, cb := range c.(*compiled).Combos(strips) {
		got[key{cb.Symbol, cb.Count}] += cb.Ways
		if cb.Pay != tl.Pays[cb.Symbol][cb.Count] {
			t.Errorf("%+v 的倍數與賠付表不符", cb)
		}
	}
	if len(want) < 8 {
		t.Fatalf("暴力法只走到 %d 種中獎組合，測試資料太單調", len(want))
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("符號 %s %d 連：解析式 %d 種，暴力法 %d 種", tl.Symbols[k.symbol].Code, k.count, got[k], n)
		}
	}
	for k, n := range got {
		if n > 0 && want[k] == 0 {
			t.Errorf("符號 %s %d 連：解析式有 %d 種，暴力法沒有", tl.Symbols[k.symbol].Code, k.count, n)
		}
	}

	// 期望值與線數、線的形狀無關：兩條線的 RTP 等於一條線的。
	rtp, err := c.ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	if w := big.NewRat(wantSum, cycle); rtp.Cmp(w) != 0 {
		t.Errorf("理論 RTP %s，暴力法 %s", rtp, w)
	}
}

// 理論 RTP 只看每輪的符號數：輪帶旋轉或重排都不改變它（neon-orchard §7）。
func TestExpectedReturnDependsOnlyOnCounts(t *testing.T) {
	t.Parallel()
	base := [][]sim.Symbol{syms("W 7 B C C L M"), syms("W G 7 C L"), syms("7 C W P C C"), syms("C L W B"), syms("W C 7 7 L L")}
	c := compile(t, title(), fakeParams{min: 3, lines: middle})
	want, err := c.ExpectedReturn(base)
	if err != nil || want.Sign() <= 0 {
		t.Fatalf("基準的 RTP 是 %v（%v）", want, err)
	}
	for reel := range base {
		for k := range base[reel] {
			rotated := append(append([]sim.Symbol{}, base[reel][k:]...), base[reel][:k]...)
			strips := append([][]sim.Symbol{}, base...)
			strips[reel] = rotated
			if got, err := c.ExpectedReturn(strips); err != nil || got.Cmp(want) != 0 {
				t.Fatalf("第 %d 輪旋轉 %d 格：RTP %v（%v），應為 %v", reel+1, k, got, err, want)
			}
		}
	}
}
