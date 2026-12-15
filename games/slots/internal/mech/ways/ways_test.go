package ways

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// fakeParams 直接把值填進參數結構，不經過 YAML。
type fakeParams struct {
	min   int
	units int64
	err   error
}

func (p fakeParams) Decode(v any) error {
	v.(*params).MinCount = p.min
	v.(*params).Units = p.units
	return p.err
}

func (fakeParams) DecodeFile(name string, _ any) error { return fmt.Errorf("讀了 %q", name) }

var quarry = fakeParams{min: 3, units: 25}

// neonQuarry 經由載入器讀第二款的資料檔（titles/neon-quarry），只註冊路數機制。
// 走載入器而不是手寫參數：資料檔的欄位名與這裡的 yaml 標籤對不上，就在這裡失敗。
func neonQuarry(tb testing.TB) *engine.Title {
	tb.Helper()
	reg, err := engine.NewRegistry(New())
	if err != nil {
		tb.Fatal(err)
	}
	t, err := engine.Load(titles.FS, "neon-quarry", reg)
	if err != nil {
		tb.Fatal(err)
	}
	return t
}

// 合成的款式：neon-quarry 的符號與賠付，另加一個 scatter（S），用來測 scatter 不參與路數與參數檢查。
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

// syms 把以空白分隔的代碼換成符號序號，照 t 的符號表。
func syms(tb testing.TB, t *sim.Title, s string) []sim.Symbol {
	tb.Helper()
	fields := strings.Fields(s)
	out := make([]sim.Symbol, len(fields))
	for i, f := range fields {
		x := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.Code == f })
		if x < 0 {
			tb.Fatalf("%s 沒有代碼 %q", t.ID, f)
		}
		out[i] = sim.Symbol(x)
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

// evaluate 把盤面（上／中／下三列，每列由第 1 輪到最後一輪）放上一台每輪只有那一欄的機器，回傳贏分明細。
func evaluate(tb testing.TB, t *sim.Title, c mech.Compiled, board string) []sim.Win {
	tb.Helper()
	rows := strings.Split(board, "/")
	strips := make([][]sim.Symbol, t.Reels)
	for _, row := range rows {
		for reel, s := range syms(tb, t, row) {
			strips[reel] = append(strips[reel], s)
		}
	}
	m, err := sim.NewMachine(sim.Config{Title: t, Units: c.Info().Units, Strips: strips, Steps: []sim.Step{c}})
	if err != nil {
		tb.Fatalf("NewMachine: %v", err)
	}
	s := m.NewSpin(nil)
	for reel := range t.Reels {
		s.SetStop(reel, 0)
	}
	if _, err := s.Evaluate(); err != nil {
		tb.Fatalf("Evaluate: %v", err)
	}
	return append([]sim.Win(nil), s.Wins()...)
}

// win 是一筆贏分；符號照 t 的代碼。
func win(tb testing.TB, t *sim.Title, code string, count int, multiplier int64) sim.Win {
	tb.Helper()
	return sim.Win{Symbol: syms(tb, t, code)[0], Count: count, Multiplier: multiplier}
}

// 判獎：engine.md §5.4。盤面是 neon-quarry §10 測試向量開出來的盤面，判獎用資料檔載入的機制；照符號順序輸出，線號一律 0。
func TestWaysEvaluation(t *testing.T) {
	t.Parallel()
	q := neonQuarry(t)
	tt, c := q.Model, q.Mechanics[0]
	w := func(code string, count int, multiplier int64) sim.Win { return win(t, tt, code, count, multiplier) }
	for _, tc := range []struct {
		name, board string
		want        []sim.Win
	}{
		{"nonce 0：EMERALD 3 連，第 4 輪接不上", "K R E D B / E E B D A / J J A D R", []sim.Win{w("E", 3, 10)}},
		{"nonce 1：沒有中獎", "R D A K B / Q D K R A / B J R E K", nil},
		{"nonce 41 rtp96：ACE 在第 4 輪有 A 與 W 是 2 路，KING 靠兩個 W 5 連", "A Q B W K / K J A B R / Q W K A E", []sim.Win{w("A", 4, 20), w("K", 5, 30)}},
		{"nonce 41 rtp94、rtp92：第 1 輪換成 J，ACE 不成立", "J Q B W K / K J A B R / Q W K A E", []sim.Win{w("K", 5, 30)}},
		{"nonce 62：同一排 W 同時成立三種符號，QUEEN 在第 2 輪是 2 路", "Q J J A A / K W W Q D / E Q R K D", []sim.Win{w("E", 3, 10), w("K", 4, 9), w("Q", 4, 16)}},
		{"nonce 927：DIAMOND 5 連 2×2×2×2×1 = 16 路", "D K K D D / D D D J Q / A D D W J", []sim.Win{w("D", 5, 4800)}},
	} {
		got := evaluate(t, tt, c, tc.board)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s：%s\n得到 %v\n要   %v", tc.name, tc.board, got, tc.want)
		}
	}
}

// 合成的盤面（第二款沒有 scatter，也不會開出全是 W 的盤面）：判獎的兩個邊界。
func TestWaysEvaluationSynthetic(t *testing.T) {
	t.Parallel()
	tt := title()
	c := compile(t, tt, quarry)
	w := func(code string, count int, multiplier int64) sim.Win { return win(t, tt, code, count, multiplier) }
	for _, tc := range []struct {
		name, board string
		want        []sim.Win
	}{
		{"scatter 不參與路數", "S A J J S / R K S S D / B E Q Q D", nil},
		{"全是 W：每一種一般符號都 5 連 3^5 = 243 路（W 自己不賠）", "W W W W W / W W W W W / W W W W W", []sim.Win{
			w("D", 5, 300*243), w("R", 5, 150*243), w("E", 5, 90*243), w("B", 5, 60*243),
			w("A", 5, 40*243), w("K", 5, 30*243), w("Q", 5, 25*243), w("J", 5, 20*243),
		}},
	} {
		got := evaluate(t, tt, c, tc.board)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s：%s\n得到 %v\n要   %v", tc.name, tc.board, got, tc.want)
		}
	}
}

// engine.md §5.4 第 3 步的「pay(s, n(s)) > 0」：連線數夠、賠付表卻是 0 的那一筆不輸出（不是輸出倍數 0 的贏分）。
func TestZeroPayNoWin(t *testing.T) {
	t.Parallel()
	tt := title()
	k := syms(t, tt, "K")[0]
	tt.Pays[k][4] = 0
	c := compile(t, tt, quarry)
	if got := evaluate(t, tt, c, "K K K K D / R E B A Q / J Q R E B"); got != nil {
		t.Errorf("KING 4 連的賠付是 0，應該沒有贏分，得到 %v", got)
	}
	tt.Pays[k][4] = 9
	if got, want := evaluate(t, tt, c, "K K K K D / R E B A Q / J Q R E B"), []sim.Win{win(t, tt, "K", 4, 9)}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("對照：KING 4 連賠 9，得到 %v", got)
	}
}

// 理論期望值：資料檔的每個版本，解析式等於 neon-quarry §6 的精確值。
func TestExpectedReturnMatchesSpec(t *testing.T) {
	t.Parallel()
	q := neonQuarry(t)
	want := map[string]string{"rtp96": "300001/312500", "rtp94": "587513/625000", "rtp92": "57499/62500"}
	if len(q.Versions) != len(want) {
		t.Fatalf("%d 個版本，規格有 %d 個", len(q.Versions), len(want))
	}
	for _, v := range q.Versions {
		got, err := q.Mechanics[0].ExpectedReturn(v.Machine.Strips())
		if err != nil {
			t.Fatalf("%s：%v", v.ID, err)
		}
		if got.RatString() != want[v.ID] {
			t.Errorf("%s：期望值 %s，規格是 %s", v.ID, got.RatString(), want[v.ID])
		}
	}
}

// 輪帶條數與輪數不符：解析式拒絕計算。
func TestExpectedReturnRejectsStrips(t *testing.T) {
	t.Parallel()
	q := neonQuarry(t)
	strips := q.Default.Machine.Strips()
	for _, bad := range [][][]sim.Symbol{strips[:4], append(slices.Clone(strips), strips[0])} {
		if _, err := q.Mechanics[0].ExpectedReturn(bad); !errors.Is(err, ErrStrips) {
			t.Errorf("%d 條輪帶：錯誤 %v，要包著 ErrStrips", len(bad), err)
		}
	}
}

// 資料檔的參數經由載入器解開（yaml 標籤對得上），標準參數字串照 engine.md §5.4。
func TestLoadedParams(t *testing.T) {
	t.Parallel()
	got := neonQuarry(t).Mechanics[0].Info()
	want := mech.Info{Canonical: "min_count=3;units=25", Units: 25, Judge: "ways"}
	if got != want {
		t.Errorf("Info = %+v，要 %+v", got, want)
	}
}

// 解析式與 Apply 是兩種算法：隨機的小款式上逐一走過所有停點，兩者要逐位相等（engine.md §5.4 的推導）。
func TestExpectedReturnMatchesExhaustion(t *testing.T) {
	t.Parallel()
	for _, seed := range []string{"a", "b", "c", "20261209", "random-" + rand.Text()} {
		rng := &gen{seed: seed}
		for trial := range 40 {
			tt, strips := randomTitle(rng)
			minCount := 2 + rng.IntN(tt.Reels-1)
			for s := range tt.Pays {
				for n := range minCount {
					tt.Pays[s][n] = 0
				}
			}
			c := compile(t, tt, fakeParams{min: minCount, units: int64(1 + rng.IntN(30))})
			want, err := c.ExpectedReturn(strips)
			if err != nil {
				t.Fatalf("種子 %q 第 %d 次：%v", seed, trial, err)
			}
			if got := exhaust(t, tt, c, strips); got.Cmp(want) != 0 {
				t.Fatalf("種子 %q 第 %d 次（%d 輪 %d 列、min_count %d）：窮舉 %s、解析式 %s", seed, trial, tt.Reels, tt.Rows, minCount, got.RatString(), want.RatString())
			}
		}
	}
}

// randomTitle 造一款 3–5 輪、1–3 列的小款式：符號照 codes（含 W 與 S），賠付隨機，每輪 3–7 格。
func randomTitle(rng *gen) (*sim.Title, [][]sim.Symbol) {
	tt := title()
	tt.Reels, tt.Rows = 3+rng.IntN(3), 1+rng.IntN(3)
	for s := range tt.Pays {
		tt.Pays[s] = make([]int64, tt.Reels+1)
		if tt.Symbols[s].Kind == sim.Normal {
			for n := 1; n <= tt.Reels; n++ {
				tt.Pays[s][n] = int64(rng.IntN(50))
			}
		}
	}
	strips := make([][]sim.Symbol, tt.Reels)
	for r := range strips {
		for range tt.Rows + rng.IntN(5) {
			strips[r] = append(strips[r], sim.Symbol(rng.IntN(len(codes))))
		}
	}
	return tt, strips
}

func exhaust(tb testing.TB, tt *sim.Title, c mech.Compiled, strips [][]sim.Symbol) *big.Rat {
	tb.Helper()
	m, err := sim.NewMachine(sim.Config{Title: tt, Units: c.Info().Units, Strips: strips, Steps: []sim.Step{c}})
	if err != nil {
		tb.Fatalf("NewMachine: %v", err)
	}
	s, stops, cycle, sum := m.NewSpin(nil), make([]int, len(strips)), int64(1), int64(0)
	for _, strip := range strips {
		cycle *= int64(len(strip))
	}
	for range cycle {
		for reel, stop := range stops {
			s.SetStop(reel, stop)
		}
		total, err := s.Evaluate()
		if err != nil {
			tb.Fatalf("Evaluate: %v", err)
		}
		sum += total
		for reel := len(stops) - 1; reel >= 0; reel-- {
			if stops[reel] = (stops[reel] + 1) % len(strips[reel]); stops[reel] != 0 {
				break
			}
		}
	}
	return big.NewRat(sum, cycle*c.Info().Units)
}

// V8：參數與賠付表不合規就拒絕載入。
func TestCompileRejects(t *testing.T) {
	t.Parallel()
	boom := errors.New("壞掉的參數")
	for _, tc := range []struct {
		name  string
		edit  func(*sim.Title)
		p     fakeParams
		cause error
	}{
		{"參數解不開", nil, fakeParams{min: 3, units: 25, err: boom}, boom},
		{"min_count 太小", nil, fakeParams{min: 1, units: 25}, ErrParams},
		// 賠付全為 0：「min_count 以下有賠付」那條擋不到，只剩範圍檢查。
		{"min_count 超過輪數", noPays, fakeParams{min: 6, units: 25}, ErrParams},
		{"units 不是正整數", nil, fakeParams{min: 3, units: 0}, ErrParams},
		{"units 超過上限", nil, fakeParams{min: 3, units: sim.MaxUnits + 1}, ErrParams},
		{"wild 有賠付", func(t *sim.Title) { t.Pays[0][5] = 1 }, quarry, ErrParams},
		{"一般符號在 min_count 以下有賠付", func(t *sim.Title) { t.Pays[2][2] = 1 }, quarry, ErrParams},
	} {
		tt := title()
		if tc.edit != nil {
			tc.edit(tt)
		}
		_, err := New().Compile(tt, tc.p)
		if !errors.Is(err, tc.cause) {
			t.Errorf("%s：錯誤 %v，要包著 %v", tc.name, err, tc.cause)
		}
	}
	// 對照：邊界上的值要編譯得過，上面的列才證明擋下的是規則本身。
	for _, tc := range []struct {
		name string
		edit func(*sim.Title)
		p    fakeParams
	}{
		{"min_count 等於輪數", noPays, fakeParams{min: 5, units: 25}},
		{"units 剛好在上限", nil, fakeParams{min: 3, units: sim.MaxUnits}},
	} {
		tt := title()
		if tc.edit != nil {
			tc.edit(tt)
		}
		if _, err := New().Compile(tt, tc.p); err != nil {
			t.Errorf("對照 %s：%v", tc.name, err)
		}
	}
	// scatter 那一列由追加流程解讀（engine.md §5.5），min_count 以下有賠付也不影響路數。
	tt := title()
	tt.Pays[1][1] = 7
	if _, err := New().Compile(tt, quarry); err != nil {
		t.Errorf("scatter 在 min_count 以下有賠付不該拒絕：%v", err)
	}
}

func TestIdentity(t *testing.T) {
	t.Parallel()
	if New().ID() != "ways" || New().Kind() != mech.Evaluator {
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

// noPays 把一般符號的賠付全改成 0。
func noPays(t *sim.Title) {
	for s := range t.Pays {
		if t.Symbols[s].Kind == sim.Normal {
			clear(t.Pays[s])
		}
	}
}
