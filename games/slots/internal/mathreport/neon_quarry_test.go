package mathreport_test

import (
	"bytes"
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const quarry = "neon-quarry"

// quarryWant 是 neon-quarry §7 的數字（驗算程式算的，數學複核的對象）。
type quarryWant struct {
	sum, sum2     string
	hits, atLeast int64 // 贏分 > 0、贏分 ≥ 總押注的組合數
	maxWin, maxN  int64
	variance      string
	buckets       []int64  // 0、(0, 1)、[1, 2) … ≥ 100 總押注
	shares        []string // 照符號順序 W D R E B A K Q J
	analytic      string
}

var quarryExhaustive = map[string]quarryWant{
	"rtp96": {
		sum: "583201944", sum2: "703111273224", hits: 12_807_000, atLeast: 5_557_499, maxWin: 72_900, maxN: 1,
		variance: "358913739537419/7910156250000",
		buckets:  []int64{11_493_000, 7_249_501, 2_920_266, 1_954_132, 451_773, 150_225, 52_484, 16_310, 12_309},
		shares:   []string{"0", "617/2000", "267/2500", "123/1250", "1917/15625", "2277/31250", "3843/25000", "89/2000", "4104/78125"},
		analytic: "300001/312500",
	},
	"rtp94": {
		sum: "571062636", sum2: "702512235294", hits: 12_724_200, atLeast: 5_287_554, maxWin: 72_900, maxN: 1,
		variance: "1435608263323811/31640625000000",
		buckets:  []int64{11_575_800, 7_436_646, 2_754_640, 1_854_256, 447_110, 150_497, 52_432, 16_310, 12_309},
		shares:   []string{"0", "617/2000", "267/2500", "123/1250", "1917/15625", "759/15625", "1647/12500", "89/2000", "6156/78125"},
		analytic: "587513/625000",
	},
	"rtp92": {
		sum: "558890280", sum2: "701069591850", hits: 12_402_900, atLeast: 5_065_093, maxWin: 72_900, maxN: 1,
		variance: "7168909780897/158203125000",
		buckets:  []int64{11_897_100, 7_337_807, 2_604_181, 1_800_783, 429_301, 149_001, 53_304, 16_214, 12_309},
		shares:   []string{"0", "617/2000", "267/2500", "41/1250", "2556/15625", "759/15625", "1647/12500", "623/10000", "1026/15625"},
		analytic: "57499/62500",
	},
}

// exhaustQuarry 只做第二款一個版本的全窮舉（不跑蒙地卡羅），-race 下也跑得完。
func exhaustQuarry(tb testing.TB, version string) mathreport.Version {
	tb.Helper()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		tb.Fatal(err)
	}
	t, err := engine.Load(titles.FS, quarry, reg)
	if err != nil {
		tb.Fatal(err)
	}
	v, ok := t.Version(version)
	if !ok {
		tb.Fatalf("沒有版本 %s", version)
	}
	analytic, err := t.Mechanics[0].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		tb.Fatal(err)
	}
	st, err := mathreport.Exhaust(reloadTitle(tb, quarry, version), parallel)
	if err != nil {
		tb.Fatal(err)
	}
	return mathreport.Version{Version: v, Analytic: analytic, Stats: st}
}

// neon-quarry §7：全窮舉的每一個數字，以及各符號的貢獻加總等於理論 RTP。
// 路數的一筆中獎是賠付 × 路數，貢獻要按倍數累計；只數筆數再乘賠付表會少算（#103 的審查）。
func TestNeonQuarryExhaustive(t *testing.T) {
	t.Parallel()
	for id, want := range quarryExhaustive {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			v := exhaustQuarry(t, id)
			s := v.Stats
			win, n := s.Max()
			all := s.Buckets()
			buckets := make([]int64, 0, len(all))
			for _, b := range all {
				buckets = append(buckets, b.Count)
			}
			got := fmt.Sprintln(s.Cycle, s.Sum(), s.SumSquares(), s.Count(func(w int64) bool { return w > 0 }),
				s.Count(func(w int64) bool { return w >= s.Units }), win, n, s.Variance().RatString(), buckets, v.Analytic.RatString(), s.RTP().RatString())
			wantText := fmt.Sprintln(int64(24_300_000), want.sum, want.sum2, want.hits, want.atLeast, want.maxWin, want.maxN, want.variance, want.buckets, want.analytic, want.analytic)
			if got != wantText {
				t.Errorf("窮舉\n得到 %s\n要   %s", got, wantText)
			}
			total := new(big.Rat)
			vs := v.Shares()
			shares := make([]string, 0, len(vs))
			for _, r := range vs {
				total.Add(total, r)
				shares = append(shares, r.RatString())
			}
			if !slices.Equal(shares, want.shares) {
				t.Errorf("各符號的貢獻 %v，規格是 %v", shares, want.shares)
			}
			if total.Cmp(v.Analytic) != 0 {
				t.Errorf("各符號的貢獻加總 %s，不等於理論 RTP %s", total.RatString(), v.Analytic.RatString())
			}
		})
	}
}

// neon-quarry §9：變異數約 45 總押注²，每個種子一千萬局（SpinsFor）；RTP 與命中頻率落在容許範圍。
// 固定種子在報告裡；這裡另加一個隨機種子，失敗時印出來。
func TestNeonQuarryConvergence(t *testing.T) {
	t.Parallel()
	random := randomSeed()
	for _, v := range report(t, quarry).Versions {
		t.Run(v.ID, func(t *testing.T) {
			t.Parallel()
			if n := mathreport.SpinsFor(v.Stats.Variance()); n != 10_000_000 {
				t.Fatalf("每個種子 %d 局，規格是一千萬", n)
			}
			extra, err := mathreport.Simulate(reloadTitle(t, quarry, v.ID), random, 10_000_000, parallel)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range append(slices.Clone(v.Samples), extra) {
				if rtp, hit := s.Check(v.Stats); !rtp || !hit {
					t.Errorf("種子 %q：%d 局贏 %d 線注、命中 %d 局，RTP 在範圍內 = %v、命中頻率在範圍內 = %v", s.Seed, s.Spins, s.Won, s.Hits, rtp, hit)
				}
			}
		})
	}
}

// SpinsFor：變異數 16（第一款的低波動上限）是一百萬局，45 是一千萬局，極大時停在上限。
func TestSpinsFor(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		variance *big.Rat
		want     int64
	}{
		{big.NewRat(9, 1), 1_000_000},
		{big.NewRat(16, 1), 1_000_000},
		{big.NewRat(17, 1), 10_000_000},
		{big.NewRat(45, 1), 10_000_000},
		{big.NewRat(161, 1), 100_000_000},
		{big.NewRat(1_000_000, 1), mathreport.MaxSpins},
	} {
		if got := mathreport.SpinsFor(tc.variance); got != tc.want {
			t.Errorf("變異數 %s：%d 局，應為 %d", tc.variance.RatString(), got, tc.want)
		}
	}
}

// 路數沒有賠付組合表：照樣產得出報告，不寫組合表那一節；固定線的第一款要寫（engine.md §7）。
// 用真的款式而不是合成的小模型：小模型的變異數很大，SpinsFor 會給它上億局。
func TestCombosSectionOnlyWithTable(t *testing.T) {
	t.Parallel()
	const section = "## 賠付組合表"
	q := report(t, quarry)
	if q.Versions[0].Combos != nil || bytes.Contains(q.Markdown(), []byte(section)) {
		t.Error("路數的報告不該有賠付組合表")
	}
	if !bytes.Contains(neon(t).Markdown(), []byte(section)) {
		t.Error("固定線的報告要有賠付組合表")
	}
}
