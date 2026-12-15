package cascade

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/lines"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 原型（games/slots/docs/design/new-mechanics/proto/mech.js）的輪帶與賠付表：第二款 rtp96 的輪帶把部分 J、Q、K 換成不付錢的 O、C。
// 數字由原型的 JS 窮舉 30^5 組停點得到（README §試算），與原型的 Go 試算逐位相等；這裡是第三份獨立的實作。
var protoStrips = []string{
	"K O R O B D D D A C K Q K E J B O A O R K J Q E K B A C Q J",
	"W R B E A K D D D O Q O A C R E J W Q O A O J R E B C K Q J",
	"W R O E O K D D D J Q B A K R C J W O B O K J R E B A C Q J",
	"W R B O A O D D D J W B C Q K R E J B A K W J R C B A O K O",
	"R B O K O D D D Q J C B A R Q E J K B A Q J C R E B O K O J",
}

const protoTitle = `schema: slots.title/v1
id: p
name: 原型
grid: {reels: 5, rows: 3}
symbols:
  - {code: W, id: WILD, name: W, kind: wild}
  - {code: D, id: DIAMOND, name: D, kind: normal}
  - {code: R, id: RUBY, name: R, kind: normal}
  - {code: E, id: EMERALD, name: E, kind: normal}
  - {code: B, id: BELL, name: B, kind: normal}
  - {code: A, id: ACE, name: A, kind: normal}
  - {code: K, id: KING, name: K, kind: normal}
  - {code: Q, id: QUEEN, name: Q, kind: normal}
  - {code: J, id: JACK, name: J, kind: normal}
  - {code: O, id: ORE, name: O, kind: normal}
  - {code: C, id: CART, name: C, kind: normal}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: 3, units: 25}
  - id: cascade
    params: %s
paytable: paytable.yaml
versions:
  - {id: v, reels: reels/v.yaml, rtp: "%s"}
default_version: v
`

const protoPays = `pays:
  DIAMOND: {3: 20, 4: 75, 5: 300}
  RUBY: {3: 15, 4: 45, 5: 150}
  EMERALD: {3: 10, 4: 30, 5: 90}
  BELL: {3: 8, 4: 20, 5: 60}
  ACE: {3: 4, 4: 10, 5: 40}
  KING: {3: 4, 4: 9, 5: 30}
  QUEEN: {3: 3, 4: 8, 5: 25}
  JACK: {3: 2, 4: 6, 5: 20}
`

// protoRTP 是原型的整局 RTP：577,597,890 線注 ÷ (30^5 組 × 25)。
const protoRTP = "19253263/20250000"

func protoFS(params, rtp string) fstest.MapFS {
	var reels strings.Builder
	reels.WriteString("strips:\n")
	for _, s := range protoStrips {
		fmt.Fprintf(&reels, "  - %q\n", s)
	}
	return fstest.MapFS{
		"p/title.yaml":    {Data: []byte(fmt.Sprintf(protoTitle, params, rtp))},
		"p/paytable.yaml": {Data: []byte(protoPays)},
		"p/reels/v.yaml":  {Data: []byte(reels.String())},
	}
}

func registry(tb testing.TB) *engine.Registry {
	tb.Helper()
	reg, err := engine.NewRegistry(lines.New(), ways.New(), New())
	if err != nil {
		tb.Fatal(err)
	}
	return reg
}

// proto 載入原型那一款；載入本身就核對了 V12：路數與連消兩個機制的理論期望值加總，精確等於原型窮舉出的 RTP。
// 同一個測試程式只載入一次（-race 下窮舉一次要幾秒）；拿到的款式不可變，測試之間共用沒問題。
func proto(tb testing.TB) *engine.Title {
	tb.Helper()
	t, err := loadProto()
	if err != nil {
		tb.Fatal(err)
	}
	return t
}

var loadProto = sync.OnceValues(func() (*engine.Title, error) {
	reg, err := engine.NewRegistry(lines.New(), ways.New(), New())
	if err != nil {
		return nil, err
	}
	return engine.Load(protoFS("{ladder: [1, 3, 6, 12, 24, 48], max_drops: 50}", protoRTP), "p", reg)
})

func (c *compiled) String() string { return c.canonical }

// drop 是原型一次掉落之後的樣子：每輪最上面那格在輪帶上的位置、盤面（第 1 輪由上到下，再第 2 輪…）、這一次判獎乘上倍數後的贏分（線注倍數）。
type drop struct {
	top   []int
	cells string
	win   int64
}

// engine.md §5.7 的每一步，對原型逐步的結果：基本局的贏分、每次掉落後的停點、盤面與乘上倍數的贏分。
// 停點挑過，掉落 0 到 6 次的都有，含第 5 輪連到也被消掉的、補位繞過輪帶開頭的（第 1 輪 0 → 29）。
func TestStepsMatchPrototype(t *testing.T) {
	t.Parallel()
	tl := proto(t)
	v, _ := tl.Version("v")
	codes := func(w []sim.Symbol) string {
		var b strings.Builder
		for _, s := range w {
			b.WriteString(tl.Model.Symbols[s].Code)
		}
		return b.String()
	}
	for _, tc := range []struct {
		stops       []int
		base, total int64
		subs        []drop
	}{
		{stops: []int{0, 0, 0, 0, 0}, base: 1209, total: 1224, subs: []drop{{[]int{28, 28, 28, 28, 29}, "QJOQJBQJOKOBJBO", 15}, {[]int{26, 26, 26, 28, 29}, "ACOCKBACOKOBJBO", 0}}},
		{stops: []int{0, 0, 0, 0, 3}, base: 390, total: 405, subs: []drop{{[]int{28, 28, 28, 28, 2}, "QJOQJBQJOKOBOOD", 15}, {[]int{26, 26, 26, 28, 2}, "ACOCKBACOKOBOOD", 0}}},
		{stops: []int{0, 0, 7, 0, 0}, base: 0, total: 0, subs: []drop{}},
		{stops: []int{0, 0, 14, 0, 0}, base: 600, total: 660, subs: []drop{{[]int{29, 28, 13, 28, 29}, "JKOQJBKCJKOBJBO", 6}, {[]int{28, 27, 12, 28, 29}, "QKOKQBAKCKOBJBO", 54}, {[]int{27, 26, 11, 27, 29}, "CQOCQBBACOOBJBO", 0}}},
		{stops: []int{0, 0, 14, 0, 3}, base: 180, total: 366, subs: []drop{{[]int{29, 28, 13, 28, 3}, "JKOQJBKCJKOBKOD", 6}, {[]int{28, 27, 12, 28, 3}, "QKOKQBAKCKOBKOD", 180}, {[]int{27, 26, 11, 27, 2}, "CQOCQBBACOOBOOD", 0}}},
		{stops: []int{0, 3, 0, 0, 0}, base: 9, total: 9, subs: []drop{{[]int{29, 2, 29, 29, 0}, "JORBEAJROORBRBO", 0}}},
		{stops: []int{21, 1, 0, 0, 0}, base: 30, total: 972, subs: []drop{{[]int{20, 0, 29, 29, 0}, "KJQWRBJROORBRBO", 6}, {[]int{19, 29, 28, 29, 0}, "RKQJRBQROORBRBO", 900}, {[]int{18, 28, 27, 28, 29}, "OKQQJBCQOKOBJBO", 36}, {[]int{17, 27, 26, 28, 29}, "AOKKJBACOKOBJBO", 0}}},
		{stops: []int{23, 27, 28, 0, 0}, base: 9, total: 8190, subs: []drop{{[]int{22, 26, 27, 29, 0}, "QEBCQJCQJORBRBO", 9}, {[]int{21, 25, 26, 29, 0}, "JEBBCJACJORBRBO", 12}, {[]int{20, 24, 25, 29, 0}, "KEBEBCBACORBRBO", 720}, {[]int{19, 23, 24, 28, 29}, "RKERECEACKORJRO", 240}, {[]int{18, 22, 23, 28, 29}, "ORKJRCRACKORJRO", 7200}, {[]int{17, 21, 22, 27, 28}, "AOKOJCJACOKOOJO", 0}}},
	} {
		s := v.Machine.NewSpin(nil)
		for reel, stop := range tc.stops {
			s.SetStop(reel, stop)
		}
		total, err := s.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		var base int64
		for _, w := range s.Wins() {
			base += w.Multiplier
		}
		if base != tc.base || total != tc.total || len(s.Subs()) != len(tc.subs) {
			t.Errorf("停點 %v：基本局 %d、總計 %d、掉落 %d 次，要 %d、%d、%d", tc.stops, base, total, len(s.Subs()), tc.base, tc.total, len(tc.subs))
			continue
		}
		for i, sub := range s.Subs() {
			var win int64
			for _, w := range sub.Wins {
				win += w.Multiplier
			}
			want := tc.subs[i]
			if !slices.Equal(sub.Stops, want.top) || codes(sub.Window) != want.cells || win != want.win || sub.Values != nil {
				t.Errorf("停點 %v 第 %d 次掉落：停點 %v 盤面 %s 贏分 %d 面額 %v，要 %v %s %d nil", tc.stops, i+1, sub.Stops, codes(sub.Window), win, sub.Values, want.top, want.cells, want.win)
			}
		}
	}
}

// 窮舉 30^5 組停點的統計，與原型的 JS 窮舉（每一組都開到停）逐項相等：基本局中獎的組合數、各掉落次數的組合數、
// 掉落後的贏分總和、掉落後還有贏分（掉落 2 次以上）的組合裡最大的總贏分。基本局的贏分總和由 ways 的乘積公式算，也與 JS 相等，兩者相加就是原型的 577,597,890。
func TestCensusMatchesPrototype(t *testing.T) {
	t.Parallel()
	tl := proto(t)
	v, _ := tl.Version("v")
	got, err := tl.Mechanics[1].(*compiled).Census(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	want := Census{
		Combos: 24_300_000, Hits: 7_701_300, Extra: big.NewInt(190_224_300),
		Drops: []int64{16_598_700, 6_112_800, 1_199_700, 277_200, 85_500, 15_300, 9_000, 1_800}, AtCap: 0, MaxTotal: 32_404,
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("窮舉\n得到 %+v\n要   %+v", got, want)
	}
	base, err := tl.Mechanics[0].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if want := big.NewRat(387_373_590, 24_300_000*25); base.Cmp(want) != 0 {
		t.Errorf("路數的乘積公式 %s，窮舉 %s", base.RatString(), want.RatString())
	}
}

// R-04（設計 README）：倍數與贏分不獨立，「平均倍數 × 平均贏分」不是 RTP；精確值只能逐組乘上各自的倍數再加總。
// 這裡把同一組輪帶的倍數軌全換成 1 拿到不乘倍數的贏分，照錯的算法算一次，斷言兩者不同，防止有人改成那種算法。
func TestMeanProductIsNotExact(t *testing.T) {
	t.Parallel()
	tl := proto(t)
	v, _ := tl.Version("v")
	strips := v.Machine.Strips()
	c := tl.Mechanics[1].(*compiled)
	exact, err := c.Census(strips)
	if err != nil {
		t.Fatal(err)
	}
	er, err := tl.Mechanics[0].ExpectedReturn(strips)
	if err != nil {
		t.Fatal(err)
	}
	base := new(big.Int).Div(new(big.Int).Mul(er.Num(), big.NewInt(exact.Combos*25)), er.Denom()) // 基本局的贏分總和
	flat := *c
	flat.ladder = []int64{1}
	raw, err := flat.Census(strips)
	if err != nil {
		t.Fatal(err)
	}
	n := big.NewInt(exact.Combos)
	mean := new(big.Int) // Σ 每一組最後用到的倍數
	for k, cnt := range exact.Drops {
		mean.Add(mean, big.NewInt(cnt*c.ladder[min(k, len(c.ladder)-1)]))
	}
	naive := new(big.Rat).SetFrac(new(big.Int).Mul(mean, new(big.Int).Add(base, raw.Extra)), new(big.Int).Mul(n, n))
	right := new(big.Rat).SetFrac(new(big.Int).Add(base, exact.Extra), n)
	if naive.Cmp(right) == 0 || raw.Extra.Cmp(exact.Extra) >= 0 {
		t.Errorf("平均倍數 × 平均贏分 = %s，精確 %s；不乘倍數的掉落贏分 %s 應小於乘了的 %s", naive.FloatString(4), right.FloatString(4), raw.Extra, exact.Extra)
	}
}

// 掉落次數有上限：每次都中的盤面掉到上限就停，最後一次的盤面照樣付錢（engine.md §5.7 第 4 步），窮舉把它算進「到上限才停」。
func TestStopsAtCap(t *testing.T) {
	t.Parallel()
	c, _, m := synthetic(t, params{Ladder: []int64{1, 2}, MaxDrops: 4}, 5, false, "A A A", "A A A", "A A A")
	s := m.NewSpin(nil)
	for reel := range 3 {
		s.SetStop(reel, 1)
	}
	total, err := s.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	// 每個盤面都是 3×3×3 = 27 路 × 5 = 135；掉落 4 次各乘 2。
	if len(s.Subs()) != 4 || total != 135+4*270 {
		t.Errorf("掉落 %d 次、總計 %d，要 4 次、1215", len(s.Subs()), total)
	}
	for i, sub := range s.Subs() {
		// 每次整盤消除，停點往前挪 3 格，輪帶長 3，繞一圈回到 1。
		if !slices.Equal(sub.Stops, []int{1, 1, 1}) || len(sub.Wins) != 1 || sub.Wins[0].Multiplier != 270 {
			t.Errorf("第 %d 次：停點 %v 贏分 %v，要 [1 1 1]、一筆 270", i+1, sub.Stops, sub.Wins)
		}
	}
	got, err := c.Census(m.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if got.AtCap != 27 || got.Drops[4] != 27 || got.MaxTotal != 1215 {
		t.Errorf("窮舉：到上限 %d 組、掉 4 次 %d 組、最大 %d，要 27、27、1215", got.AtCap, got.Drops[4], got.MaxTotal)
	}
}

// 隨機的小款式（3 或 4 輪；4 輪的一半讓 B 只在 4 連付錢，路數的 Anchor 退成輪數、窮舉不剪枝）：逐一走過全部停點、
// 照開獎的路徑（Spin.Evaluate）開到停，統計與 Census 逐項相等，加總等於路數與連消兩個機制的理論期望值之和。
// 這是剪枝窮舉的對照：開獎的路徑每一組都開到停，不靠「掉落次數只看前 m 輪」。
func TestCensusMatchesSpins(t *testing.T) {
	t.Parallel()
	g := gen{x: 0x5eed}
	for i := range 40 {
		p := params{Ladder: []int64{1, int64(1 + g.IntN(5)), int64(1 + g.IntN(9))}, MaxDrops: 1 + g.IntN(6)}
		reels, late := 3+i%2, i%4 == 3
		var strips []string
		for range reels {
			n := 3 + g.IntN(4)
			cells := make([]string, 0, n)
			for range n {
				cells = append(cells, string("WABC"[g.IntN(4)]))
			}
			strips = append(strips, strings.Join(cells, " "))
		}
		c, judge, m := synthetic(t, p, 5, late, strips...)
		want := Census{Combos: 1, Extra: new(big.Int), Drops: make([]int64, p.MaxDrops+1)}
		total := new(big.Int)
		var walk func(reel int, s *sim.Spin)
		walk = func(reel int, s *sim.Spin) {
			if reel == reels {
				v, err := s.Evaluate()
				if err != nil {
					t.Fatal(err)
				}
				var base int64
				for _, w := range s.Wins() {
					base += w.Multiplier
				}
				subs := s.Subs()
				total.Add(total, big.NewInt(v))
				want.Extra.Add(want.Extra, big.NewInt(v-base))
				want.Drops[len(subs)]++
				if base > 0 {
					want.Hits++
				}
				if len(subs) == p.MaxDrops && len(subs[len(subs)-1].Wins) > 0 {
					want.AtCap++
				}
				if v > base {
					want.MaxTotal = max(want.MaxTotal, v)
				}
				return
			}
			for stop := range m.Strips()[reel] {
				s.SetStop(reel, stop)
				walk(reel+1, s)
			}
		}
		walk(0, m.NewSpin(nil))
		for _, st := range m.Strips() {
			want.Combos *= int64(len(st))
		}
		for len(want.Drops) > 1 && want.Drops[len(want.Drops)-1] == 0 {
			want.Drops = want.Drops[:len(want.Drops)-1]
		}
		got, err := c.Census(m.Strips())
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("第 %d 款 %v %+v Anchor %d：\n窮舉 %+v\n開獎 %+v", i, strips, p, c.judge.Anchor(), got, want)
		}
		er := new(big.Rat)
		for _, x := range []mech.Compiled{judge, c} {
			r, err := x.ExpectedReturn(m.Strips())
			if err != nil {
				t.Fatal(err)
			}
			er.Add(er, r)
		}
		if spins := new(big.Rat).SetFrac(total, big.NewInt(want.Combos*10)); er.Cmp(spins) != 0 {
			t.Errorf("第 %d 款：理論 %s，逐一開獎 %s", i, er.RatString(), spins.RatString())
		}
	}
}

// synthetic 是 3 列的合成款式，輪數 = 輪帶條數：W 是 wild；A、B、C 從 3 連起付錢（3 連各是 aPay、3、2，每多一輪加倍），
// late 時 B 的 3 連不付錢（路數的 Anchor 退成輪數）。路數 min_count 3、units 10，後面接連消。回傳連消、路數與機台。
func synthetic(tb testing.TB, p params, aPay int64, late bool, strips ...string) (*compiled, mech.Compiled, *sim.Machine) {
	tb.Helper()
	reels := len(strips)
	pay := func(three int64) []int64 {
		row := make([]int64, reels+1)
		for n := 3; n <= reels; n++ {
			row[n] = three << (n - 3)
		}
		return row
	}
	b := pay(3)
	if late {
		b[3] = 0
	}
	tl := &sim.Title{
		ID: "s", Name: "合成", Reels: reels, Rows: 3,
		Symbols: []sim.SymbolDef{{Code: "W", ID: "WILD", Kind: sim.Wild}, {Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "B", ID: "BELL", Kind: sim.Normal}, {Code: "C", ID: "CART", Kind: sim.Normal}},
		Pays:    [][]int64{make([]int64, reels+1), pay(aPay), b, pay(2)},
	}
	judge, err := ways.New().Compile(tl, wayParams{})
	if err != nil {
		tb.Fatal(err)
	}
	got, err := New().Compile(tl, fakeParams{p: p})
	if err != nil {
		tb.Fatal(err)
	}
	if err = got.(mech.Binder).Bind(judge); err != nil {
		tb.Fatal(err)
	}
	rs := make([][]sim.Symbol, 0, len(strips))
	for _, s := range strips {
		var r []sim.Symbol
		for _, code := range strings.Fields(s) {
			r = append(r, sim.Symbol(strings.Index("WABC", code)))
		}
		rs = append(rs, r)
	}
	m, err := sim.NewMachine(sim.Config{Title: tl, Version: "v", Units: 10, Strips: rs, Steps: []sim.Step{judge, got}})
	if err != nil {
		tb.Fatal(err)
	}
	return got.(*compiled), judge, m
}

// wayParams 是合成款式的路數參數：min_count 3、units 10（ways 的參數結構不匯出，照資料檔的寫法解）。
type wayParams struct{}

func (wayParams) Decode(v any) error                  { return yaml.Unmarshal([]byte("{min_count: 3, units: 10}"), v) }
func (wayParams) DecodeFile(name string, _ any) error { return fmt.Errorf("讀了 %q", name) }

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

// gen 是固定種子的 xorshift，給隨機款式用（失敗時印出款式本身，不必印種子）。
type gen struct{ x uint64 }

func (g *gen) IntN(n int) int {
	g.x ^= g.x << 13
	g.x ^= g.x >> 7
	g.x ^= g.x << 17
	return int(g.x % uint64(n))
}

// 參數的範圍（engine.md §5.7 V8）：每一種不合規都在 Compile 擋下，錯誤是 ErrParams。
func TestCompileRejects(t *testing.T) {
	t.Parallel()
	long := slices.Repeat([]int64{1}, maxLadder+1)
	for name, p := range map[string]params{
		"倍數軌是空的":     {MaxDrops: 5},
		"倍數軌第一格不是 1": {Ladder: []int64{2, 3}, MaxDrops: 5},
		"倍數軌有 0":     {Ladder: []int64{1, 0}, MaxDrops: 5},
		"倍數超過上限":     {Ladder: []int64{1, maxMul + 1}, MaxDrops: 5},
		"倍數軌太長":      {Ladder: long, MaxDrops: 5},
		"掉落上限是 0":    {Ladder: []int64{1, 2}},
		"掉落上限超過上限":   {Ladder: []int64{1, 2}, MaxDrops: maxDrops + 1},
	} {
		if _, err := New().Compile(&sim.Title{Reels: 3, Rows: 3}, fakeParams{p: p}); !errors.Is(err, ErrParams) {
			t.Errorf("%s：%v", name, err)
		}
	}
	if _, err := New().Compile(&sim.Title{Reels: 3, Rows: 3}, fakeParams{err: errors.New("壞了")}); !errors.Is(err, ErrParams) {
		t.Errorf("參數解不開：%v", err)
	}
}

// 載入器把參數交給機制（V8）：資料檔寫錯時載入失敗；寫對而 RTP 宣告錯時，錯在 V12 而不是參數。
func TestLoaderRejectsBadParams(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]string{
		"倍數軌第一格不是 1": "{ladder: [3, 6], max_drops: 50}",
		"多一個欄位":      "{ladder: [1, 3], max_drops: 50, bonus: 1}",
		"少了掉落上限":     "{ladder: [1, 3]}",
	} {
		if _, err := engine.Load(protoFS(p, protoRTP), "p", registry(t)); !errors.Is(err, engine.ErrMechanic) || !errors.Is(err, ErrParams) {
			t.Errorf("%s：%v", name, err)
		}
	}
	if _, err := engine.Load(protoFS("{ladder: [1, 3, 6, 12, 24, 48], max_drops: 50}", "1/2"), "p", registry(t)); !errors.Is(err, engine.ErrRTPMismatch) {
		t.Errorf("宣告的 RTP 不對：%v", err)
	}
}

// 連消要對掉落後的盤面再判，判獎機制得指出中獎的格子（mech.Judge）；lines 沒有，綁不上。沒綁就開獎或算期望值是程式錯誤。
func TestBindNeedsJudge(t *testing.T) {
	t.Parallel()
	got, err := New().Compile(&sim.Title{Reels: 3, Rows: 3}, fakeParams{p: params{Ladder: []int64{1, 2}, MaxDrops: 3}})
	if err != nil {
		t.Fatal(err)
	}
	c := got.(*compiled)
	if err := c.Apply(nil); !errors.Is(err, ErrUnbound) {
		t.Errorf("沒綁就開獎：%v", err)
	}
	if _, err := c.ExpectedReturn(nil); !errors.Is(err, ErrUnbound) {
		t.Errorf("沒綁就算期望值：%v", err)
	}
	if err := c.Bind(notJudge{}); !errors.Is(err, ErrParams) {
		t.Errorf("判獎機制指不出中獎格子：%v", err)
	}
}

type notJudge struct{}

func (notJudge) Apply(*sim.Spin) error                           { return nil }
func (notJudge) Info() mech.Info                                 { return mech.Info{Units: 10, Judge: "lines"} }
func (notJudge) ExpectedReturn([][]sim.Symbol) (*big.Rat, error) { return new(big.Rat), nil }

// 窮舉的兩道上限：組合數太多算不完；一局可能贏到的倍數乘上線注上限超過 2^53，前端用 number 重算會失真。都在載入時擋下。
func TestEnumerationLimits(t *testing.T) {
	t.Parallel()
	c, _, m := synthetic(t, params{Ladder: []int64{1, 2}, MaxDrops: 3}, 5, false, "A B C", "A B C", "A B C")
	if _, err := c.ExpectedReturn(m.Strips()[:2]); !errors.Is(err, ErrStrips) {
		t.Errorf("輪帶條數不符：%v", err)
	}
	huge := make([][]sim.Symbol, 3)
	for i := range huge {
		huge[i] = make([]sim.Symbol, 1000)
	}
	if _, err := c.ExpectedReturn(huge); !errors.Is(err, ErrParams) {
		t.Errorf("10^9 組：%v", err)
	}
	// 每盤 27 路 × 10^9 = 2.7×10^10 線注；掉 2 次各乘 1,000，一局約 5.4×10^13，超過一局上限 2^53 ÷ 1,000 ≈ 9.007×10^12。
	over, _, om := synthetic(t, params{Ladder: []int64{1, maxMul}, MaxDrops: 2}, sim.MaxPay, false, "A A A", "A A A", "A A A")
	if _, err := over.ExpectedReturn(om.Strips()); !errors.Is(err, ErrParams) {
		t.Errorf("一局超過上限：%v", err)
	}
	// 對照：同一款上限 1 次，掉落後的盤面照樣付錢但不再消除，一局 5.4×10^10，在上限內（上面的失敗確實來自一局上限）。
	under, _, um := synthetic(t, params{Ladder: []int64{1}, MaxDrops: 1}, sim.MaxPay, false, "A A A", "A A A", "A A A")
	if _, err := under.ExpectedReturn(um.Strips()); err != nil {
		t.Errorf("在上限內：%v", err)
	}
}

// 標準參數進版本雜湊；連消不另抽亂數，也不用 scatter。
func TestInfo(t *testing.T) {
	t.Parallel()
	got := proto(t).Mechanics[1].Info()
	if want := (mech.Info{Canonical: "ladder=1,3,6,12,24,48;max_drops=50"}); got != want {
		t.Errorf("%+v，要 %+v", got, want)
	}
}

// 窮舉一次原型那一款（2,430 萬組）的時間：載入時 V12 要算一次。
func BenchmarkCensus(b *testing.B) {
	tl := proto(b)
	v, _ := tl.Version("v")
	c := tl.Mechanics[1].(*compiled)
	for b.Loop() {
		if _, err := c.Census(v.Machine.Strips()); err != nil {
			b.Fatal(err)
		}
	}
}
