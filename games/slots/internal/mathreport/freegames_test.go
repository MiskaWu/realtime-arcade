package mathreport_test

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
)

// 免費遊戲的數學報告（engine.md §7、§10 第 3 項）：在一款小到能把「基本局 × 每一轉免費遊戲」整個機率空間逐一列舉的款式上，
// 報告的每個數字都等於列舉的結果。列舉照規格的規則（engine.md §5.4 路數、§5.5 免費遊戲）自己算贏分，
// 不呼叫機制與報告的程式；宣告的 RTP 也由列舉算出，所以載入成功本身就核對了各機制的期望值。
//
// 小款式：3 輪、1 列（路數只有一路，判獎就是從左數連續相同的符號），沒有 wild；
// 2 個 scatter 給 1 轉、3 個給 2 轉，免費遊戲贏分 × 3；總押注是 5 倍線注。
type tinyGame struct {
	base, free []string            // 每輪一條輪帶
	pays       map[string][4]int64 // 符號代碼 → [連線數] 線注倍數
	scatter    [4]int64            // scatter 個數 → 線注倍數
	awards     [4]int              // scatter 個數 → 轉數
	multiplier int64
	units      int64
	minCount   int
}

// tinyDefault 是小款式；每個測試各拿一份，可以改。
func tinyDefault() tinyGame {
	return tinyGame{
		base:       []string{"S A B A", "A S B B", "B A S A"},
		free:       []string{"A B A", "A A B", "B A A"},
		pays:       map[string][4]int64{"A": {2: 2, 3: 6}, "B": {2: 1, 3: 3}},
		scatter:    [4]int64{2: 5, 3: 10},
		awards:     [4]int{2: 1, 3: 2},
		multiplier: 3,
		units:      5,
		minCount:   2,
	}
}

// tinyLine 是一個盤面（每輪一格）的路數贏分（線注）：從第 1 輪數連續相同的符號，scatter 不算。
func (g tinyGame) line(board []string) int64 {
	first := board[0]
	if first == "S" {
		return 0
	}
	k := 1
	for k < len(board) && board[k] == first {
		k++
	}
	if k < g.minCount {
		return 0
	}
	return g.pays[first][k]
}

// boards 列出每輪各停一格的全部盤面，第 1 輪轉得最慢。
func boards(strips []string) [][]string {
	out := [][]string{nil}
	for _, s := range strips {
		var next [][]string
		for _, b := range out {
			for _, c := range strings.Fields(s) {
				next = append(next, append(append([]string(nil), b...), c))
			}
		}
		out = next
	}
	return out
}

// tinyTruth 是逐一列舉得到的精確值。贏分單位是線注；比例是分數。
type tinyTruth struct {
	rtp, variance, hit, big, trigger, perTrigger *big.Rat
	max                                          int64
}

// enumerate 走過基本局的每個盤面，觸發時再走過 N 轉免費遊戲的每一種盤面序列，用權重放到同一個分母上。
func (g tinyGame) enumerate() tinyTruth {
	freeBoards := boards(g.free)
	free := make([]int64, 0, len(freeBoards))
	for _, b := range freeBoards {
		free = append(free, g.line(b))
	}
	maxSpins := 0
	for _, n := range g.awards {
		maxSpins = max(maxSpins, n)
	}
	// sums[n] 是 n 轉免費遊戲贏分（乘倍數前）合計 → 序列數
	sums := []map[int64]int64{{0: 1}}
	for n := 1; n <= maxSpins; n++ {
		next := map[int64]int64{}
		for s, c := range sums[n-1] {
			for _, y := range free {
				next[s+y] += c
			}
		}
		sums = append(sums, next)
	}
	var total, sum1, sum2, hits, bigs, triggers int64
	var featureSum int64 // 觸發的局：scatter 加免費遊戲（線注）× 權重
	var most int64
	pow := func(n int) int64 { // 讓每個基本局盤面的權重相同：補上沒轉的免費遊戲
		out := int64(1)
		for range maxSpins - n {
			out *= int64(len(free))
		}
		return out
	}
	for _, b := range boards(g.base) {
		k := strings.Count(strings.Join(b, ""), "S")
		line, scatter, n := g.line(b), g.scatter[k], g.awards[k]
		for s, c := range sums[n] {
			x, w := line+scatter+g.multiplier*s, c*pow(n)
			total += w
			sum1 += x * w
			sum2 += x * x * w
			if x > 0 {
				hits += w
			}
			if x >= g.units {
				bigs += w
			}
			if n > 0 {
				triggers += w
				featureSum += (scatter + g.multiplier*s) * w
			}
			most = max(most, x)
		}
	}
	u := g.units
	rtp := big.NewRat(sum1, total*u)
	variance := new(big.Rat).Sub(big.NewRat(sum2, total*u*u), new(big.Rat).Mul(rtp, rtp))
	return tinyTruth{
		rtp: rtp, variance: variance, hit: big.NewRat(hits, total), big: big.NewRat(bigs, total),
		trigger: big.NewRat(triggers, total), perTrigger: big.NewRat(featureSum, triggers*u), max: most,
	}
}

// counts 把 [個數] → 值寫成 YAML 的 {個數: 值}，略過 0。
func counts[T int | int64](v [4]T) string {
	var parts []string
	for k, n := range v {
		if n != 0 {
			parts = append(parts, fmt.Sprintf("%d: %d", k, n))
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// fs 是小款式的資料檔；宣告的 RTP 用列舉的結果。
func (g tinyGame) fs(rtp *big.Rat) fstest.MapFS {
	quote := func(strips []string) string { return `["` + strings.Join(strips, `", "`) + `"]` }
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	pays := fmt.Sprintf("pays:\n  STAR: %s\n  APPLE: %s\n  BERRY: %s\n", counts(g.scatter), counts(g.pays["A"]), counts(g.pays["B"]))
	return fstest.MapFS{
		"tiny-free/title.yaml": file(`schema: slots.title/v1
id: tiny-free
name: 小款式
grid: {reels: 3, rows: 1}
symbols:
  - {code: S, id: STAR, name: 星星, kind: scatter}
  - {code: A, id: APPLE, name: 蘋果, kind: normal}
  - {code: B, id: BERRY, name: 莓果, kind: normal}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: ` + strconv.Itoa(g.minCount) + `, units: ` + strconv.FormatInt(g.units, 10) + `}
  - id: free-games
    params: {scatter: STAR, awards: ` + counts(g.awards) + `, multiplier: ` + strconv.FormatInt(g.multiplier, 10) + `, strips_file: free-reels.yaml}
paytable: paytable.yaml
versions:
  - {id: only, reels: reels/only.yaml, rtp: "` + rtp.RatString() + `"}
default_version: only
`),
		"tiny-free/paytable.yaml":   file(pays),
		"tiny-free/reels/only.yaml": file("strips: " + quote(g.base) + "\n"),
		"tiny-free/free-reels.yaml": file("strips: " + quote(g.free) + "\n"),
	}
}

func TestFreeGamesReportMatchesEnumeration(t *testing.T) {
	t.Parallel()
	g := tinyDefault()
	want := g.enumerate()
	fsys := g.fs(want.rtp)
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	r, err := mathreport.Analyze(func() (*engine.Title, error) { return engine.Load(fsys, "tiny-free", reg) }, parallel)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Versions[0]
	ratio := func(match func(win int64) bool) *big.Rat {
		return big.NewRat(v.Stats.Count(match), v.Stats.Cycle)
	}
	for _, c := range []struct {
		name      string
		got, want *big.Rat
	}{
		{"RTP（窮舉合成）", v.ExhaustiveRTP(), want.rtp},
		{"RTP（解析式）", v.Analytic, want.rtp},
		{"變異數", v.Variance(), want.variance},
		{"命中頻率", v.HitRate(), want.hit},
		{"贏分 ≥ 總押注", ratio(func(win int64) bool { return win >= v.Stats.Units }), want.big},
		{"觸發頻率", v.TriggerRate(), want.trigger},
		{"每次觸發的平均贏分", v.PerTrigger(), want.perTrigger},
	} {
		if c.got.Cmp(c.want) != 0 {
			t.Errorf("%s：報告 %s，列舉 %s", c.name, c.got.RatString(), c.want.RatString())
		}
	}
	if got := v.MaxWin(); got != want.max {
		t.Errorf("一局理論最大：報告 %d，列舉 %d", got, want.max)
	}
	if v.Multiplier != g.multiplier || v.Free == nil || v.Free.Cycle != 27 || v.Stats.Cycle != 64 {
		t.Errorf("倍數 %d、免費輪帶 %v、基本局組合數 %d", v.Multiplier, v.Free, v.Stats.Cycle)
	}
	// 蒙地卡羅走真實的開獎路徑（免費遊戲接著抽）：固定種子都落在容許範圍內，觸發頻率也是。
	for i, s := range v.Samples {
		if rtp, hit, trigger := s.Check(v.Model()); !rtp || !hit || !trigger {
			t.Errorf("種子 %d（%d 局，觸發 %d 局）：RTP %v、命中 %v、觸發 %v", i, s.Spins, s.Triggers, rtp, hit, trigger)
		}
		if s.Triggers == 0 {
			t.Errorf("種子 %d 一局都沒觸發", i)
		}
	}
	md := string(r.Markdown())
	for _, line := range []string{
		"| 觸發頻率 | " + want.trigger.RatString() + "（",
		"| 變異數（總押注²） | " + want.variance.RatString(),
		fmt.Sprintf("| 一局理論最大 | %d 線注", want.max),
	} {
		if !strings.Contains(md, line) {
			t.Errorf("報告缺 %q", line)
		}
	}
}

// 觸發的局如果基本局沒贏到總押注，命中頻率就不能只看基本局：拒絕產生報告（engine.md §7）。
func TestFreeGamesReportRejectsTriggerBelowTotalBet(t *testing.T) {
	t.Parallel()
	g := tinyDefault()
	g.scatter = [4]int64{2: 4, 3: 10} // 2 個 scatter 只付 4 線注，少於總押注 5
	fsys := g.fs(g.enumerate().rtp)
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	_, err = mathreport.Analyze(func() (*engine.Title, error) { return engine.Load(fsys, "tiny-free", reg) }, parallel)
	if err == nil || !strings.Contains(err.Error(), "命中頻率不能只看基本局") {
		t.Fatalf("錯誤是 %v，應該拒絕產生", err)
	}
}
