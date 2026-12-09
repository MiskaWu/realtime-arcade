package ways

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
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
		for reel, s := range syms(row) {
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

func win(code string, count int, multiplier int64) sim.Win {
	return sim.Win{Symbol: sim.Symbol(strings.Index(codes, code)), Count: count, Multiplier: multiplier}
}

// 判獎：engine.md §5.4。盤面取自 neon-quarry §11 的測試向量；照符號順序輸出，線號一律 0。
func TestWaysEvaluation(t *testing.T) {
	t.Parallel()
	tt := title()
	c := compile(t, tt, quarry)
	for _, tc := range []struct {
		name, board string
		want        []sim.Win
	}{
		{"nonce 0：連線在第 2、3 輪斷掉，第 4 輪的 W 接不上", "E J K W J / B B E E E / A R J R R", nil},
		{"nonce 1：同一個 W 同時成立三種符號", "Q W W K K / B K E J Q / A J R E D", []sim.Win{win("B", 3, 8), win("A", 3, 4), win("Q", 3, 3)}},
		{"nonce 8 rtp96：第 3 輪的 A 與 W 是 2 路", "Q W A R J / B E W E A / A R K B K", []sim.Win{win("B", 4, 20), win("A", 3, 8), win("Q", 3, 3)}},
		{"nonce 8 rtp94", "Q W A R J / B E W E A / J R K B K", []sim.Win{win("B", 4, 20), win("Q", 3, 3), win("J", 3, 2)}},
		{"nonce 8 rtp92", "Q W A R J / K E W E A / J R K B K", []sim.Win{win("K", 3, 8), win("Q", 3, 3), win("J", 3, 2)}},
		{"nonce 57 免費第 9 轉：DIAMOND 5 連 2×2×2×1×1 路", "R W Q Q R / D W D J R / D J D W D", []sim.Win{win("D", 5, 2400)}},
		{"nonce 7691 免費第 14 轉：兩種符號都是多路", "D W J B Q / D W W A R / B E W R R", []sim.Win{win("D", 3, 160), win("B", 4, 80)}},
		{"nonce 7691 基本局：scatter 不參與路數", "S A J J S / R K S S D / B E Q Q D", nil},
		{"全是 W：每一種一般符號都 5 連 3^5 = 243 路（W 自己不賠）", "W W W W W / W W W W W / W W W W W", []sim.Win{
			win("D", 5, 300*243), win("R", 5, 150*243), win("E", 5, 90*243), win("B", 5, 60*243),
			win("A", 5, 40*243), win("K", 5, 30*243), win("Q", 5, 25*243), win("J", 5, 20*243),
		}},
	} {
		got := evaluate(t, tt, c, tc.board)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s：%s\n得到 %v\n要   %v", tc.name, tc.board, got, tc.want)
		}
	}
}

// 理論期望值：neon-quarry §7.4（基本局路數）與 §7.3（免費一轉，乘 3 之前）的精確值。
func TestExpectedReturnMatchesSpec(t *testing.T) {
	t.Parallel()
	const (
		base2to4 = "W E R A B K J S Q D D A K E J B R Q A W K J E B Q A K D J R E B A K Q J"
		base5    = "E R A B K J Q S D D J A K E Q B R J A K Q E B J A K Q D R J E B A K Q J"
	)
	c := compile(t, title(), quarry)
	for _, tc := range []struct {
		name   string
		strips []string
		want   string
	}{
		{"rtp96", []string{"B E A K Q S R B D D A E J K Q B A E K Q B A J R E K B Q D A E B A K Q J", base2to4, base2to4, base2to4, base5}, "987469/1555200"},
		{"rtp94", []string{"B E A K Q S R B D D J E J K Q B A E K Q B J A J E K B Q D A E B A K Q J", base2to4, base2to4, base2to4, base5}, "3825191/6220800"},
		{"rtp92", []string{"B E A K Q S R B D D J E J K Q B A E K Q K J A J E K B K B A E B A K Q J", base2to4, base2to4, base2to4, base5}, "231319/388800"},
		{"免費輪帶", []string{
			"B E A K Q J R R D D B A K E Q J B A K Q J E R R B A K Q D J E B A K Q J",
			"W W E B A J R R K Q D D E J B A K Q W W J E B A R R K Q D J E B A K Q J",
			"W W E B A R R K Q D D J W W E B A K Q E B J A R R K W W Q D E B A K Q J",
			"W W E B A J R R K Q D D E J B A K Q W W J E B A R R K Q D J E B A K Q J",
			"E A B K J Q R R D D J A K E Q B J A K Q E B J R R A K Q D J E B A K Q J",
		}, "2358059/1244160"},
	} {
		strips := make([][]sim.Symbol, len(tc.strips))
		for i, s := range tc.strips {
			strips[i] = syms(s)
		}
		got, err := c.ExpectedReturn(strips)
		if err != nil {
			t.Fatalf("%s：%v", tc.name, err)
		}
		if got.RatString() != tc.want {
			t.Errorf("%s：期望值 %s，規格是 %s", tc.name, got.RatString(), tc.want)
		}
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

func TestInfo(t *testing.T) {
	t.Parallel()
	got := compile(t, title(), quarry).Info()
	want := mech.Info{Canonical: "min_count=3;units=25", Units: 25}
	if got != want {
		t.Errorf("Info = %+v，要 %+v", got, want)
	}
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
		{"min_count 超過輪數", nil, fakeParams{min: 6, units: 25}, ErrParams},
		{"units 不是正整數", nil, fakeParams{min: 3, units: 0}, ErrParams},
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
