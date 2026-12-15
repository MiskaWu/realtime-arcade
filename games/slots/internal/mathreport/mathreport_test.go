package mathreport_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// parallel 把工作分給全部的核心。
func parallel(n int, job func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				job(i)
			}
		})
	}
	wg.Wait()
}

func serial(n int, job func(i int)) {
	for i := range n {
		job(i)
	}
}

// heavyTitles 是蒙地卡羅每個種子超過 MinSpins 局的款式（變異數大，SpinsFor）：-race 下要好幾分鐘，
// 所以 -race 與 -short 跳過，L1 另跑一次不開 -race 的完整測試（game.mk 的 l1-sim-slots）。
// 沒列在這裡的款式要真的只跑 MinSpins 局，TestHeavyTitlesListed 檢查。
var heavyTitles = map[string]bool{"neon-quarry": true, "neon-geode": true, "neon-glacier": true, "neon-hive": true}

// heavy 在 -race 或 -short 時跳過大款式的分析。
func heavy(tb testing.TB, id string) {
	tb.Helper()
	if heavyTitles[id] && (raceEnabled || testing.Short()) {
		tb.Skipf("%s 每個種子跑一千萬局以上，-race 與 -short 跳過；L1 會跑不開 -race 的完整測試", id)
	}
}

// analyses 把每一款各分析一次（全窮舉加固定種子的蒙地卡羅）；幾個測試共用同一份。
var (
	analysesMu sync.Mutex
	analyses   = map[string]func() (*mathreport.Report, error){}
)

func report(tb testing.TB, id string) *mathreport.Report {
	tb.Helper()
	heavy(tb, id)
	analysesMu.Lock()
	once, ok := analyses[id]
	if !ok {
		once = sync.OnceValues(func() (*mathreport.Report, error) {
			reg, err := engine.NewRegistry(mechset.All()...)
			if err != nil {
				return nil, err
			}
			return mathreport.Analyze(func() (*engine.Title, error) { return engine.Load(titles.FS, id, reg) }, parallel)
		})
		analyses[id] = once
	}
	analysesMu.Unlock()
	r, err := once()
	if err != nil {
		tb.Fatal(err)
	}
	return r
}

func neon(tb testing.TB) *mathreport.Report {
	tb.Helper()
	return report(tb, "neon-orchard")
}

// titleIDs 是全部款式的 id。
func titleIDs(tb testing.TB) []string {
	tb.Helper()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		tb.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		tb.Fatal(err)
	}
	all := cat.Titles()
	ids := make([]string, 0, len(all))
	for _, t := range all {
		ids = append(ids, t.Model.ID)
	}
	return ids
}

// shared 每次都交出同一份；小工作不在乎速度。
func shared(m *sim.Machine) mathreport.Machines {
	return func() (*sim.Machine, error) { return m, nil }
}

// reload 每次重新載入第一款的一個版本；大工作用，-race 之下快很多。
func reload(tb testing.TB, version string) mathreport.Machines {
	tb.Helper()
	return reloadTitle(tb, "neon-orchard", version)
}

// reloadTitle 每次重新載入某一款的一個版本。
func reloadTitle(tb testing.TB, id, version string) mathreport.Machines {
	tb.Helper()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		tb.Fatal(err)
	}
	return func() (*sim.Machine, error) {
		t, err := engine.Load(titles.FS, id, reg)
		if err != nil {
			return nil, err
		}
		v, ok := t.Version(version)
		if !ok {
			return nil, fmt.Errorf("沒有版本 %s", version)
		}
		return v.Machine, nil
	}
}

// neonWant 是 neon-orchard §7.1 與 §8 的全部數字（複核過的規格）。
type neonWant struct {
	rtp        string
	n          int64 // §7.1 的 N
	combos     [8][3]int64
	lineHits   int64
	sum, sumSq string
	hits       int64
	hitRate    string
	atLeastBet int64
	belowBet   int64
	variance   string
	max        [2]int64 // 贏分（線注）、組合數
	buckets    [9]int64
	shares     [8]string // 各符號對 RTP 的貢獻
}

var neonExhaustive = map[string]neonWant{
	"rtp96": {
		rtp: "24/25", n: 23_328_000, lineHits: 1_010_700,
		combos: [8][3]int64{
			{480, 20, 2},
			{21_060, 2_160, 241},
			{61_620, 7_656, 1_918},
			{61_620, 7_975, 1_598},
			{93_000, 15_500, 3_120},
			{128_880, 23_628, 8_632},
			{235_980, 52_668, 19_200},
			{202_170, 47_173, 14_399},
		},
		sum: "233280000", sumSq: "24213669280",
		hits: 8_280_900, hitRate: "3067/9000", atLeastBet: 7_046_490, belowBet: 1_234_410,
		variance: "137338633/15187500", max: [2]int64{2820, 2},
		buckets: [9]int64{16_019_100, 1_234_410, 3_558_330, 2_396_402, 593_001, 430_109, 46_241, 19_820, 2_587},
		shares:  [8]string{"31/24300", "863/12150", "46579/303750", "26579/243000", "1319/12150", "7349/50625", "3731/16200", "85619/607500"},
	},
	"rtp94": {
		rtp: "47/50", n: 22_842_000, lineHits: 1_000_800,
		combos: [8][3]int64{
			{475, 21, 2},
			{21_060, 2_160, 241},
			{49_140, 6_120, 1_534},
			{74_100, 9_958, 1_534},
			{111_750, 17_880, 4_494},
			{102_960, 19_734, 6_041},
			{235_980, 55_062, 16_800},
			{202_170, 43_071, 18_513},
		},
		sum: "228420000", sumSq: "22275232410",
		hits: 8_160_300, hitRate: "9067/27000", atLeastBet: 6_894_840, belowBet: 1_265_460,
		variance: "670936147/81000000", max: [2]int64{2750, 3},
		buckets: [9]int64{16_139_700, 1_265_460, 3_374_940, 2_436_363, 630_712, 387_152, 47_105, 16_210, 2_358},
		shares:  [8]string{"31/24300", "863/12150", "7439/60750", "155467/1215000", "21629/162000", "4583/40500", "36109/162000", "9971/67500"},
	},
	"rtp92": {
		rtp: "23/25", n: 22_356_000, lineHits: 997_200,
		combos: [8][3]int64{
			{470, 22, 2},
			{21_060, 2_160, 241},
			{36_660, 4_775, 958},
			{74_100, 9_958, 1_534},
			{130_500, 20_880, 5_244},
			{128_880, 23_628, 8_632},
			{168_360, 40_992, 10_284},
			{235_980, 47_880, 24_000},
		},
		sum: "223560000", sumSq: "20574567180",
		hits: 7_990_200, hitRate: "4439/13500", atLeastBet: 6_531_540, belowBet: 1_458_660,
		variance: "102876751/13500000", max: [2]int64{2725, 2},
		buckets: [9]int64{16_309_800, 1_458_660, 3_056_640, 2_347_096, 718_458, 354_908, 41_530, 10_561, 2_347},
		shares:  [8]string{"31/24300", "863/12150", "10759/121500", "155467/1215000", "1403/9000", "7349/50625", "173/1125", "992/5625"},
	},
}

// 憲法第 3 條、驗收條件 B2：走過 24,300,000 個停輪組合，每個都跑真正的判獎，結果與規格 §7.1、§8 的每一個數字相等。
func TestRTPExhaustive(t *testing.T) {
	t.Parallel()
	r := neon(t)
	if len(r.Versions) != len(neonExhaustive) {
		t.Fatalf("有 %d 個版本，應為 %d", len(r.Versions), len(neonExhaustive))
	}
	for _, v := range r.Versions {
		t.Run(v.ID, func(t *testing.T) {
			t.Parallel()
			want, s := neonExhaustive[v.ID], v.Stats
			const cycle = 24_300_000
			positive := func(w int64) bool { return w > 0 }
			bet := func(w int64) bool { return w >= s.Units }
			below := func(w int64) bool { return w > 0 && w < s.Units }
			maxWin, maxCount := s.Max()
			for _, c := range []struct {
				name      string
				got, want any
			}{
				{"停輪組合數", s.Cycle, int64(cycle)},
				{"線數", s.Units, int64(10)},
				{"理論 RTP", v.Analytic.RatString(), want.rtp},
				{"窮舉 RTP", s.RTP().RatString(), want.rtp},
				{"Σ 贏分", s.Sum().String(), want.sum},
				{"Σ 贏分²", s.SumSquares().String(), want.sumSq},
				{"命中組合數", s.Count(positive), want.hits},
				{"命中頻率", s.HitRate().RatString(), want.hitRate},
				{"贏分 ≥ 總押注", s.Count(bet), want.atLeastBet},
				{"0 < 贏分 < 總押注", s.Count(below), want.belowBet},
				{"變異數", s.Variance().RatString(), want.variance},
				{"最大贏分", [2]int64{maxWin, maxCount}, want.max},
			} {
				if c.got != c.want {
					t.Errorf("%s：%v，應為 %v", c.name, c.got, c.want)
				}
			}
			var buckets [9]int64
			for i, b := range s.Buckets() {
				buckets[i] = b.Count
			}
			if buckets != want.buckets {
				t.Errorf("贏分分布 %v，應為 %v", buckets, want.buckets)
			}
			var combos [8][3]int64
			var n, lineHits int64
			for _, c := range v.Combos {
				combos[c.Symbol][c.Count-3] = int64(c.Ways)
				n += int64(c.Ways) * c.Pay
				lineHits += int64(c.Ways)
			}
			if combos != want.combos || n != want.n || lineHits != want.lineHits {
				t.Errorf("賠付組合表 %v、N = %d、單線中獎 %d，應為 %v、%d、%d", combos, n, lineHits, want.combos, want.n, want.lineHits)
			}
			var shares [8]string
			for i, share := range v.Shares() {
				shares[i] = share.RatString()
			}
			if shares != want.shares {
				t.Errorf("各符號對 RTP 的貢獻 %v，應為 %v", shares, want.shares)
			}
		})
	}
}

// neon-orchard §9：第一款是低波動，三個條件在每個版本都要成立，以精確值比較。
func TestNeonOrchardLowVolatility(t *testing.T) {
	t.Parallel()
	r := neon(t)
	for _, v := range r.Versions {
		maxWin, _ := v.Stats.Max()
		if v.Stats.Variance().Cmp(big.NewRat(16, 1)) > 0 || v.Stats.HitRate().Cmp(big.NewRat(3, 10)) < 0 || maxWin > 500*v.Stats.Units {
			t.Errorf("%s 不是低波動：變異數 %s、命中頻率 %s、最大贏分 %d 線注", v.ID, v.Stats.Variance().RatString(), v.Stats.HitRate().RatString(), maxWin)
		}
	}
	if bytes.Contains(r.Markdown(), []byte("不符合")) {
		t.Error("報告寫了低波動的條件不符合")
	}
}

// 驗收條件 B3、neon-orchard §10：走真實的開獎路徑（承諾的金鑰、每局的亂數、拒絕取樣、判獎）一百萬局，
// RTP 與命中頻率落在容許範圍。固定種子在報告裡；這裡另加一個隨機種子，失敗時印出來。
func TestRTPConvergence(t *testing.T) {
	t.Parallel()
	random := randomSeed()
	for _, v := range neon(t).Versions {
		t.Run(v.ID, func(t *testing.T) {
			t.Parallel()
			extra, err := mathreport.Simulate(reload(t, v.ID), random, mathreport.SpinsFor(v.Stats.Variance()), parallel)
			if err != nil {
				t.Fatal(err)
			}
			samples := append(slices.Clone(v.Samples), extra)
			if len(samples) < 3 {
				t.Errorf("只有 %d 個種子，應該至少兩個固定加一個隨機", len(samples))
			}
			for _, s := range samples {
				if s.Spins != mathreport.MinSpins {
					t.Errorf("種子 %s 只跑了 %d 局", s.Seed, s.Spins)
				}
				if rtp, hit := s.Check(v.Stats); !rtp || !hit {
					t.Errorf("種子 %q：贏 %d 線注、命中 %d 局，RTP 在範圍內 = %v、命中頻率在範圍內 = %v（重現：mathreport.Simulate 用這個種子）", s.Seed, s.Won, s.Hits, rtp, hit)
				}
			}
		})
	}
}

// 容許範圍的檢查本身要會咬：別的版本的樣本、剛好在邊界與超出一格的樣本。
func TestConvergenceCheckBites(t *testing.T) {
	t.Parallel()
	versions := neon(t).Versions
	if rtp, _ := versions[2].Samples[0].Check(versions[0].Stats); rtp {
		t.Error("rtp92 的樣本通過了 rtp96 的 RTP 檢查")
	}
	coin := &mathreport.Stats{Cycle: 2, Units: 1, Wins: map[int64]int64{0: 1, 2: 1}} // RTP 1、變異數 1、命中 1/2
	for _, tc := range []struct {
		won, hits int64
		rtp, hit  bool
	}{
		{10_000, 5_000, true, true},
		{10_500, 5_250, true, true},
		{9_500, 4_750, true, true},
		{10_501, 5_000, false, true},
		{9_499, 5_000, false, true},
		{10_000, 5_251, true, false},
		{10_000, 4_749, true, false},
	} {
		s := mathreport.Sample{Spins: 10_000, Won: tc.won, Hits: tc.hits}
		if rtp, hit := s.Check(coin); rtp != tc.rtp || hit != tc.hit {
			t.Errorf("贏 %d、命中 %d：%v %v，應為 %v %v", tc.won, tc.hits, rtp, hit, tc.rtp, tc.hit)
		}
	}
}

// 同一個種子，分工方式不影響結果（報告要能逐位元組重現）。
func TestSimulateIsReproducible(t *testing.T) {
	t.Parallel()
	m := shared(neon(t).Versions[0].Machine)
	a, errA := mathreport.Simulate(m, "seed", 5000, parallel)
	b, errB := mathreport.Simulate(m, "seed", 5000, serial)
	c, errC := mathreport.Simulate(m, "other", 5000, serial)
	if err := errors.Join(errA, errB, errC); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("分工不同結果就不同：%+v、%+v", a, b)
	}
	if a.Won == c.Won && a.Hits == c.Hits {
		t.Errorf("換了種子結果卻一樣：%+v", c)
	}
	if a.Spins != 5000 {
		t.Errorf("跑了 %d 局，應為 5000", a.Spins)
	}
}

// 報告檔進版控；資料或產生器改了卻沒重新產生，就在這裡失敗（engine.md §7）。
func TestReportsUpToDate(t *testing.T) {
	t.Parallel()
	for _, id := range titleIDs(t) {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			r := report(t, id)
			path := filepath.Join("..", "..", "titles", r.Title.Model.ID, mathreport.FileName)
			got, err := os.ReadFile(path) //nolint:gosec // 路徑由款式 id 組成
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, r.Markdown()) {
				t.Errorf("%s 過期：跑 go run ./games/slots/cmd/mathreport 重新產生", path)
			}
			// 報告是產生出來的，和產生它的程式逐位元組相同不代表內容對：固定種子的蒙地卡羅有一項超出範圍就是開獎與數學模型不一致。
			if bytes.Contains(got, []byte("超出範圍")) {
				t.Errorf("%s 的蒙地卡羅有超出範圍的種子", path)
			}
		})
	}
}

// heavyTitles 的清單要對：沒列的款式只跑 MinSpins 局，列了的真的超過（列了卻不重，會讓 -race 白白跳過它）。
func TestHeavyTitlesListed(t *testing.T) {
	t.Parallel()
	for _, id := range titleIDs(t) {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			r := report(t, id)
			for _, v := range r.Versions {
				if n := mathreport.SpinsFor(v.Stats.Variance()); (n > mathreport.MinSpins) != heavyTitles[id] {
					t.Errorf("%s 的 %s 每個種子 %d 局，heavyTitles 寫 %v", id, v.ID, n, heavyTitles[id])
				}
			}
		})
	}
}

// small 是用第一款的規則配上任意輪帶的小模型；窮舉很快。
func small(tb testing.TB, strips [][]sim.Symbol, wrap func(mech.Compiled) mech.Compiled) *engine.Title {
	tb.Helper()
	base := neon(tb).Title
	mechanics := []mech.Compiled{wrap(base.Mechanics[0])}
	m, err := sim.NewMachine(sim.Config{
		Title: base.Model, Version: "small", Strips: strips,
		Units: mechanics[0].Info().Units, Steps: []sim.Step{mechanics[0]},
	})
	if err != nil {
		tb.Fatal(err)
	}
	v := &engine.Version{ID: "small", RTP: new(big.Rat), Machine: m}
	return &engine.Title{Model: base.Model, LineBets: base.LineBets, Mechanics: mechanics, Versions: []*engine.Version{v}, Default: v}
}

func same(m mech.Compiled) mech.Compiled { return m }

// dice 是測試用的亂數：同一個種子擲出同一串。
func dice(tb testing.TB, seed string) func(n int) int {
	tb.Helper()
	key, err := fair.NewKey(fair.Seed{}, seed)
	if err != nil {
		tb.Fatal(err)
	}
	stream, err := key.Stream(0)
	if err != nil {
		tb.Fatal(err)
	}
	d := sim.NewDrawer(stream)
	return func(n int) int {
		v, err := d.Draw(uint64(n))
		if err != nil {
			tb.Fatal(err)
		}
		return int(v)
	}
}

func randomStrips(roll func(n int) int, t *sim.Title) [][]sim.Symbol {
	strips := make([][]sim.Symbol, t.Reels)
	for reel := range strips {
		strips[reel] = make([]sim.Symbol, t.Rows+roll(5))
		for i := range strips[reel] {
			strips[reel][i] = sim.Symbol(roll(4)) // 前四種符號（含 wild），中獎才夠多
		}
	}
	return strips
}

// randomSeed 是每次都不同的種子；用它的測試失敗時要印出來。
func randomSeed() string { return "random-" + rand.Text() }

// 性質：任意輪帶下，窮舉（逐盤面判獎）與解析式（逐線遞推）逐位相等；把任何一條輪帶轉一個角度，整個贏分分布不變。
func TestExhaustiveProperties(t *testing.T) {
	t.Parallel()
	for _, seed := range []string{"a", "b", "c", "d", "e", "f", "g", "h", randomSeed()} {
		roll := dice(t, seed)
		model := neon(t).Title.Model
		strips := randomStrips(roll, model)
		v := small(t, strips, same).Versions[0]
		base, err := mathreport.Exhaust(shared(v.Machine), parallel)
		if err != nil {
			t.Fatal(err)
		}
		analytic, err := neon(t).Title.Mechanics[0].ExpectedReturn(strips)
		if err != nil {
			t.Fatal(err)
		}
		if base.RTP().Cmp(analytic) != 0 {
			t.Errorf("種子 %s：窮舉 %s、解析式 %s", seed, base.RTP().RatString(), analytic.RatString())
		}
		reel := roll(model.Reels)
		k := 1 + roll(len(strips[reel])-1)
		rotated := slices.Clone(strips)
		rotated[reel] = slices.Concat(strips[reel][k:], strips[reel][:k])
		turned, err := mathreport.Exhaust(shared(small(t, rotated, same).Versions[0].Machine), serial)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(base, turned) {
			t.Errorf("種子 %s：第 %d 輪轉 %d 格，贏分分布變了", seed, reel+1, k)
		}
	}
}

// 性質：贏分與線注成正比；停點、盤面、中獎的線與線注無關（neon-orchard §7）。
func TestWinScalesWithLineBet(t *testing.T) {
	t.Parallel()
	for _, v := range neon(t).Versions {
		won := 0
		for nonce := range uint64(300) {
			play := func(bet int64) fair.Round {
				r, err := fair.Play(v.Machine, fair.Seed{9}, fair.Input{ClientSeed: "scale", Nonce: nonce, LineBet: bet})
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			one := play(1)
			if one.TotalWin > 0 {
				won++
			}
			for _, bet := range []int64{2, 5, 10, 777, sim.MaxLineBet} {
				r := play(bet)
				if r.TotalBet != bet*one.TotalBet || r.TotalWin != bet*one.TotalWin {
					t.Fatalf("%s 序號 %d 線注 %d：押 %d 贏 %d，線注 1 是押 %d 贏 %d", v.ID, nonce, bet, r.TotalBet, r.TotalWin, one.TotalBet, one.TotalWin)
				}
				if !slices.Equal(r.Stops, one.Stops) || !slices.Equal(r.Window, one.Window) || len(r.Wins) != len(one.Wins) {
					t.Fatalf("%s 序號 %d：線注 %d 改變了開獎結果", v.ID, nonce, bet)
				}
			}
		}
		if won < 30 {
			t.Errorf("%s 只有 %d 局有贏分，測試沒有涵蓋到", v.ID, won)
		}
	}
}

// wrongCombos 的解析式少算一個組合；wrongApply 的判獎漏掉第 1 條線；drawing 在判獎之外又抽樣。
type (
	wrongCombos struct{ mech.Compiled }
	wrongApply  struct{ mech.Compiled }
	drawing     struct{ mech.Compiled }
)

type comboTable interface {
	Combos(strips [][]sim.Symbol) []mech.Combo
}

func (w wrongCombos) Combos(strips [][]sim.Symbol) []mech.Combo {
	out := w.Compiled.(comboTable).Combos(strips)
	out[len(out)-1].Ways++
	return out
}

func (w wrongApply) Combos(strips [][]sim.Symbol) []mech.Combo {
	return w.Compiled.(comboTable).Combos(strips)
}

func (w wrongApply) Apply(s *sim.Spin) error {
	if s.At(0, 0) == s.At(1, 0) && s.At(1, 0) == s.At(2, 0) {
		return nil
	}
	return w.Compiled.Apply(s)
}

func (d drawing) Combos(strips [][]sim.Symbol) []mech.Combo {
	return d.Compiled.(comboTable).Combos(strips)
}

func (d drawing) Apply(s *sim.Spin) error {
	_, err := s.Draw(2)
	return err
}

// 判獎實作與解析式互相驗證：任何一邊錯了，報告產不出來。對照是 neon 本身：沒改的機制產得出來。
func TestCrossCheckBites(t *testing.T) {
	t.Parallel()
	strips := make([][]sim.Symbol, 5)
	for i := range strips {
		strips[i] = []sim.Symbol{0, 1, 2, 3}
	}
	for _, tc := range []struct {
		name string
		wrap func(mech.Compiled) mech.Compiled
		want error
	}{
		{"解析式錯", func(m mech.Compiled) mech.Compiled { return wrongCombos{m} }, mathreport.ErrCrossCheck},
		{"判獎錯", func(m mech.Compiled) mech.Compiled { return wrongApply{m} }, mathreport.ErrCrossCheck},
		{"判獎機制另外抽樣", func(m mech.Compiled) mech.Compiled { return drawing{m} }, sim.ErrNoSource},
	} {
		title := small(t, strips, tc.wrap)
		_, err := mathreport.Analyze(func() (*engine.Title, error) { return title, nil }, parallel)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s：錯誤是 %v，應為 %v", tc.name, err, tc.want)
		}
	}
	two := small(t, strips, same)
	two.Mechanics = append(two.Mechanics, two.Mechanics[0])
	if _, err := mathreport.Analyze(func() (*engine.Title, error) { return two, nil }, serial); !errors.Is(err, mathreport.ErrUnsupported) {
		t.Errorf("有追加流程的款式：錯誤是 %v，應為 ErrUnsupported", err)
	}
}
