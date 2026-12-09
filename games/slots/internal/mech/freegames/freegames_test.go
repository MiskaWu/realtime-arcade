package freegames

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// fakeParams 直接把值填進參數結構，不經過 YAML。
type fakeParams struct {
	scatter    string
	awards     [7]int
	multiplier int64
	strips     []string
	err        error
}

func (p fakeParams) Decode(v any) error {
	ps := v.(*params)
	ps.Scatter, ps.Multiplier, ps.StripsFile = p.scatter, p.multiplier, "free-reels.yaml"
	ps.Awards = awards{N1: p.awards[1], N2: p.awards[2], N3: p.awards[3], N4: p.awards[4], N5: p.awards[5], N6: p.awards[6]}
	return p.err
}

func (p fakeParams) DecodeFile(name string, v any) error {
	if name != "free-reels.yaml" {
		return fmt.Errorf("讀了 %q", name)
	}
	v.(*stripsFile).Strips = p.strips
	return nil
}

// waysParams 是 ways 機制的參數。
type waysParams struct {
	min   int
	units int64
}

func (p waysParams) Decode(v any) error {
	e := reflect.ValueOf(v).Elem() // ways 的參數結構不匯出，欄位是匯出的
	e.FieldByName("MinCount").SetInt(int64(p.min))
	e.FieldByName("Units").SetInt(p.units)
	return nil
}

func (waysParams) DecodeFile(string, any) error { return errors.New("ways 不讀檔") }

// 符號表與賠付照 neon-quarry §2、§3。
const codes = "WSDREBAKQJ"

func title() *sim.Title {
	pays := map[byte][3]int64{
		'S': {125, 500, 2500}, 'D': {20, 75, 300}, 'R': {15, 45, 150}, 'E': {10, 30, 90},
		'B': {8, 20, 60}, 'A': {4, 10, 40}, 'K': {4, 9, 30}, 'Q': {3, 8, 25}, 'J': {2, 6, 20},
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

// neon-quarry §5、§6.2。
var (
	quarryFree = []string{
		"B E A K Q J R R D D B A K E Q J B A K Q J E R R B A K Q D J E B A K Q J",
		"W W E B A J R R K Q D D E J B A K Q W W J E B A R R K Q D J E B A K Q J",
		"W W E B A R R K Q D D J W W E B A K Q E B J A R R K W W Q D E B A K Q J",
		"W W E B A J R R K Q D D E J B A K Q W W J E B A R R K Q D J E B A K Q J",
		"E A B K J Q R R D D J A K E Q B J A K Q E B J R R A K Q D J E B A K Q J",
	}
	quarry = fakeParams{scatter: "S", awards: [7]int{3: 10, 4: 15, 5: 25}, multiplier: 3, strips: quarryFree}
)

// build 編譯一組 ways + free-games，並接上判獎機制（載入器做的事）。
func build(tb testing.TB, t *sim.Title, ev mech.Compiled, p fakeParams) mech.Compiled {
	tb.Helper()
	c, err := New().Compile(t, p)
	if err != nil {
		tb.Fatalf("Compile: %v", err)
	}
	if err := c.(mech.Binder).Bind(ev); err != nil {
		tb.Fatalf("Bind: %v", err)
	}
	return c
}

func quarryWays(tb testing.TB, t *sim.Title) mech.Compiled {
	tb.Helper()
	ev, err := ways.New().Compile(t, waysParams{min: 3, units: 25})
	if err != nil {
		tb.Fatalf("ways: %v", err)
	}
	return ev
}

// 理論期望值：neon-quarry §7.2–7.4，CART 賠付加免費遊戲。
func TestExpectedReturnMatchesSpec(t *testing.T) {
	t.Parallel()
	tt := title()
	ev := quarryWays(t, tt)
	c := build(t, tt, ev, quarry)
	base := []string{
		"B E A K Q S R B D D A E J K Q B A E K Q B A J R E K B Q D A E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"E R A B K J Q S D D J A K E Q B R J A K Q E B J A K Q D R J E B A K Q J",
	}
	strips := make([][]sim.Symbol, len(base))
	for i, s := range base {
		strips[i] = syms(s)
	}
	got, err := c.ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	want := new(big.Rat).Add(big.NewRat(3625, 124416), big.NewRat(3053686405, 10319560704))
	if got.Cmp(want) != 0 {
		t.Errorf("期望值 %s，規格是 3625/124416 + 3053686405/10319560704 = %s", got.RatString(), want.RatString())
	}
	baseWays, err := ev.ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	if total := new(big.Rat).Add(got, baseWays); total.RatString() != "247668217597/257989017600" {
		t.Errorf("rtp96 合計 %s", total.RatString())
	}
	info := c.Info()
	if info.MaxDraws != 125 || !info.UsesScatter || info.Units != 0 {
		t.Errorf("Info = %+v", info)
	}
	wantCanonical := "scatter=S;awards=3:10,4:15,5:25;multiplier=3;strips=" + strings.Join(quarryFree, "/")
	if info.Canonical != wantCanonical {
		t.Errorf("標準參數\n得到 %s\n要   %s", info.Canonical, wantCanonical)
	}
}

// script 是照順序給定的亂數：值小於 n 時 Draw(n) 一定接受，抽到的就是這個值。用完之後都是 0。
type script []uint64

func (s script) Uint64(draw uint16) uint64 {
	if int(draw) < len(s) {
		return s[draw]
	}
	return 0
}

// 解析式與實際開獎是兩種算法：隨機的小款式上，基本局的每一組停點、接著每一轉免費遊戲的每一組停點全部走過一遍，
// 平均贏分要逐位等於判獎機制與 free-games 的期望值相加（engine.md §5.5 的獨立性推導）。
func TestExpectedReturnMatchesExhaustion(t *testing.T) {
	t.Parallel()
	for _, seed := range []string{"a", "b", "c", "20261209", "random-" + rand.Text()} {
		g := &gen{seed: seed}
		for trial := range 30 {
			tt, base, p, units, minCount := randomCase(g)
			ev, err := ways.New().Compile(tt, waysParams{min: minCount, units: units})
			if err != nil {
				t.Fatalf("種子 %q 第 %d 次 ways: %v", seed, trial, err)
			}
			fg := build(t, tt, ev, p)
			want, err := fg.ExpectedReturn(base)
			if err != nil {
				t.Fatalf("種子 %q 第 %d 次: %v", seed, trial, err)
			}
			baseWays, err := ev.ExpectedReturn(base)
			if err != nil {
				t.Fatal(err)
			}
			want.Add(want, baseWays)
			if got := exhaust(t, tt, ev, fg, base, p, units); got.Cmp(want) != 0 {
				t.Fatalf("種子 %q 第 %d 次（%d 列、awards %v、×%d）：窮舉 %s、解析式 %s", seed, trial, tt.Rows, p.awards, p.multiplier, got.RatString(), want.RatString())
			}
		}
	}
}

// randomCase 造一款 3 輪、1–2 列的小款式：符號 W、S（scatter）、X、Y。基本局每輪 2–4 格，scatter 間距至少列數；免費輪帶沒有 scatter。
func randomCase(g *gen) (*sim.Title, [][]sim.Symbol, fakeParams, int64, int) {
	const smallCodes = "WSXY"
	tt := &sim.Title{ID: "small", Reels: 3, Rows: 1 + g.IntN(2)}
	for i, kind := range []sim.SymbolKind{sim.Wild, sim.Scatter, sim.Normal, sim.Normal} {
		tt.Symbols = append(tt.Symbols, sim.SymbolDef{Code: smallCodes[i : i+1], ID: smallCodes[i : i+1], Kind: kind})
		tt.Pays = append(tt.Pays, make([]int64, tt.Reels+1))
	}
	minCount := 2 + g.IntN(2)
	for n := 1; n <= tt.Reels; n++ {
		tt.Pays[1][n] = int64(g.IntN(20)) // scatter 照個數付
		if n >= minCount {
			tt.Pays[2][n], tt.Pays[3][n] = int64(g.IntN(30)), int64(g.IntN(30))
		}
	}
	base := make([][]sim.Symbol, tt.Reels)
	for r := range base {
		for {
			base[r] = base[r][:0]
			for range 2 + g.IntN(3) {
				base[r] = append(base[r], sim.Symbol(g.IntN(4)))
			}
			if len(base[r]) >= tt.Rows && spaced(base[r], tt.Rows) {
				break
			}
		}
	}
	p := fakeParams{scatter: "S", multiplier: int64(1 + g.IntN(3))}
	for k := 1; k <= tt.Reels; k++ {
		p.awards[k] = g.IntN(3)
	}
	for range tt.Reels {
		var b strings.Builder
		for i := range tt.Rows + g.IntN(2) {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteByte("WXY"[g.IntN(3)])
		}
		p.strips = append(p.strips, b.String())
	}
	return tt, base, p, int64(1 + g.IntN(5)), minCount
}

// spaced：任兩個 scatter 的循環距離至少 rows。
func spaced(strip []sim.Symbol, rows int) bool {
	var at []int
	for i, s := range strip {
		if s == 1 {
			at = append(at, i)
		}
	}
	for i := range at {
		for j := range i {
			d := at[i] - at[j]
			if min(d, len(strip)-d) < rows {
				return false
			}
		}
	}
	return true
}

func exhaust(tb testing.TB, tt *sim.Title, ev, fg mech.Compiled, base [][]sim.Symbol, p fakeParams, units int64) *big.Rat {
	tb.Helper()
	m, err := sim.NewMachine(sim.Config{Title: tt, Units: units, Strips: base, Steps: []sim.Step{ev, fg}})
	if err != nil {
		tb.Fatal(err)
	}
	freeLens := make([]int, tt.Reels)
	for r, s := range p.strips {
		freeLens[r] = len(strings.Fields(s))
	}
	sum, total := new(big.Rat), new(big.Rat)
	for _, stops := range product(lens(base)) {
		// 先看這組停點給幾轉，再走過那幾轉的全部停點。
		first, err := m.Spin(append(script(nil), toU(stops)...), 1)
		if err != nil {
			tb.Fatal(err)
		}
		spins := len(first.Subs)
		var free []int
		for range spins {
			free = append(free, freeLens...)
		}
		seqs := product(free)
		var won int64
		for _, seq := range seqs {
			r, err := m.Spin(script(toU(append(slices.Clone(stops), seq...))), 1)
			if err != nil {
				tb.Fatal(err)
			}
			if len(r.Subs) != spins || !slices.Equal(r.Stops, stops) {
				tb.Fatalf("停點 %v：子局 %d 轉，要 %d", r.Stops, len(r.Subs), spins)
			}
			won += r.TotalWin
		}
		sum.Add(sum, big.NewRat(won, int64(len(seqs))))
		total.Add(total, big.NewRat(1, 1))
	}
	return sum.Quo(sum, total.Mul(total, big.NewRat(units, 1)))
}

func lens(strips [][]sim.Symbol) []int {
	out := make([]int, len(strips))
	for i, s := range strips {
		out[i] = len(s)
	}
	return out
}

// product 列出每一位在 0 … sizes[i]−1 的所有組合；sizes 是空的時只有一個空組合。
func product(sizes []int) [][]int {
	out := [][]int{nil}
	for _, n := range sizes {
		var next [][]int
		for _, prefix := range out {
			for v := range n {
				next = append(next, append(slices.Clone(prefix), v))
			}
		}
		out = next
	}
	return out
}

func toU(v []int) []uint64 {
	out := make([]uint64, len(v))
	for i, x := range v {
		out[i] = uint64(x)
	}
	return out
}

// 開獎：觸發時先付 scatter，子局的停點接著基本局抽，贏分乘上倍數（engine.md §5.5 的步驟）。
func TestApply(t *testing.T) {
	t.Parallel()
	tt := title()
	ev := quarryWays(t, tt)
	c := build(t, tt, ev, quarry)
	// 基本局：第 1、5 輪不會出 S；第 2–4 輪各停在 S（索引 7）上一格，S 在中列 → K = 3，10 轉。
	base := []string{
		"B E A K Q S R B D D A E J K Q B A E K Q B A J R E K B Q D A E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J",
		"E R A B K J Q S D D J A K E Q B R J A K Q E B J A K Q D R J E B A K Q J",
	}
	strips := make([][]sim.Symbol, len(base))
	for i, s := range base {
		strips[i] = syms(s)
	}
	m, err := sim.NewMachine(sim.Config{Title: tt, Units: 25, Strips: strips, Steps: []sim.Step{ev, c}})
	if err != nil {
		t.Fatal(err)
	}
	draws := make(script, 0, 55)
	draws = append(draws, 12, 6, 6, 6, 0)
	for range 10 { // 每一轉都停在免費輪帶的索引 8：第 1、5 輪 D D J、第 2、4 輪 B A K…
		draws = append(draws, 8, 8, 8, 8, 8)
	}
	r, err := m.Spin(draws, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Wins) == 0 || r.Wins[len(r.Wins)-1] != (sim.Win{Symbol: 1, Count: 3, Multiplier: 125, Amount: 250}) {
		t.Fatalf("基本局的 scatter 贏分 %+v", r.Wins)
	}
	if len(r.Subs) != 10 || r.Draws != 55 {
		t.Fatalf("子局 %d 轉、抽樣 %d 次，要 10、55", len(r.Subs), r.Draws)
	}
	plain, err := sim.NewMachine(sim.Config{Title: tt, Units: 25, Strips: freeSyms(), Steps: []sim.Step{ev}})
	if err != nil {
		t.Fatal(err)
	}
	one, err := plain.Spin(script{8, 8, 8, 8, 8}, 2)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for i, sub := range r.Subs {
		if !slices.Equal(sub.Stops, []int{8, 8, 8, 8, 8}) || !slices.Equal(sub.Window, one.Window) || len(sub.Wins) != len(one.Wins) {
			t.Fatalf("第 %d 轉 %+v，要停點全是 8、盤面 %v", i+1, sub, one.Window)
		}
		for j, w := range sub.Wins {
			if w.Multiplier != one.Wins[j].Multiplier*3 || w.Amount != one.Wins[j].Amount*3 {
				t.Fatalf("第 %d 轉的贏分 %+v 沒有乘 3（原本 %+v）", i+1, w, one.Wins[j])
			}
			sum += w.Amount
		}
	}
	if sum == 0 {
		t.Fatal("免費遊戲一轉都沒有贏分，這個測試沒有測到乘倍數")
	}
	var baseSum int64
	for _, w := range r.Wins {
		baseSum += w.Amount
	}
	if r.TotalWin != baseSum+sum {
		t.Fatalf("總贏分 %d，要基本局 %d + 免費遊戲 %d", r.TotalWin, baseSum, sum)
	}
}

func freeSyms() [][]sim.Symbol {
	out := make([][]sim.Symbol, len(quarryFree))
	for i, s := range quarryFree {
		out[i] = syms(s)
	}
	return out
}

// V8：參數、輪帶與賠付表不合規就拒絕載入；還沒接上判獎機制就不能開獎。
func TestRejects(t *testing.T) {
	t.Parallel()
	boom := errors.New("壞掉的參數")
	with := func(edit func(*fakeParams)) fakeParams {
		p := quarry
		p.strips = slices.Clone(quarryFree)
		edit(&p)
		return p
	}
	for _, tc := range []struct {
		name  string
		p     fakeParams
		cause error
	}{
		{"參數解不開", with(func(p *fakeParams) { p.err = boom }), boom},
		{"scatter 不存在", with(func(p *fakeParams) { p.scatter = "NOPE" }), ErrParams},
		{"scatter 不是 scatter 種類", with(func(p *fakeParams) { p.scatter = "D" }), ErrParams},
		{"個數超過輪數", with(func(p *fakeParams) { p.awards[6] = 1 }), ErrParams},
		{"次數是負的", with(func(p *fakeParams) { p.awards[3] = -1 }), ErrParams},
		{"倍數小於 1", with(func(p *fakeParams) { p.multiplier = 0 }), ErrParams},
		{"免費輪帶條數不對", with(func(p *fakeParams) { p.strips = p.strips[:4] }), ErrParams},
		{"免費輪帶有 scatter", with(func(p *fakeParams) { p.strips[2] = "S " + p.strips[2] }), ErrParams},
		{"免費輪帶有沒宣告的代碼", with(func(p *fakeParams) { p.strips[0] = "Z " + p.strips[0] }), ErrParams},
		{"免費輪帶有兩個空白", with(func(p *fakeParams) { p.strips[0] = "D  " + p.strips[0] }), ErrParams},
		{"免費輪帶短於列數", with(func(p *fakeParams) { p.strips[1] = "D J" }), ErrParams},
	} {
		_, err := New().Compile(title(), tc.p)
		if !errors.Is(err, tc.cause) {
			t.Errorf("%s：錯誤 %v，要包著 %v", tc.name, err, tc.cause)
		}
	}

	tt := title()
	c, err := New().Compile(tt, quarry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ExpectedReturn(freeSyms()); !errors.Is(err, ErrUnbound) {
		t.Errorf("沒接上判獎機制算期望值：%v", err)
	}
	if err := c.Apply(nil); !errors.Is(err, ErrUnbound) {
		t.Errorf("沒接上判獎機制開獎：%v", err)
	}
	c = build(t, tt, quarryWays(t, tt), quarry)
	crowded := freeSyms()
	crowded[0] = syms("S J S Q Q Q") // 兩個 scatter 相距 2 < 3 列：一個視窗可能有兩個
	if _, err := c.ExpectedReturn(crowded); !errors.Is(err, ErrStrips) {
		t.Errorf("scatter 太近：%v", err)
	}
}

func TestIdentity(t *testing.T) {
	t.Parallel()
	if New().ID() != "free-games" || New().Kind() != mech.Feature {
		t.Errorf("ID = %q、Kind = %v", New().ID(), New().Kind())
	}
}

// gen 是測試用的可重現產生器：SHA-256(種子 ‖ 計數)。不用 math/rand（depguard）；隨機種子由 crypto/rand 給，失敗時印出種子。
type gen struct {
	seed string
	n    uint64
}

func (g *gen) IntN(n int) int {
	h := sha256.Sum256(binary.BigEndian.AppendUint64([]byte(g.seed), g.n))
	g.n++
	return int(binary.BigEndian.Uint64(h[:8]) % uint64(n))
}
