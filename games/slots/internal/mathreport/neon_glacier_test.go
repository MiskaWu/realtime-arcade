package mathreport_test

import (
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
)

const glacier = "neon-glacier"

// neon-glacier §7：30^5 組每一組開到停的全窮舉，每一個數字（驗收 G7）。期望的數字來自另一條獨立的算法
// （作者暫存區的 Node 程式，照 engine.md §5.7 每一組開到停、不剪枝），不是從實作抄的。
func TestNeonGlacierExhaustive(t *testing.T) {
	t.Parallel()
	v := report(t, glacier).Versions[0]
	s := v.Stats
	win, n := s.Max()
	got := fmt.Sprintln(s.Cycle, s.Sum(), s.SumSquares(), s.Later,
		s.Count(func(w int64) bool { return w > 0 }), s.Count(func(w int64) bool { return w >= s.Units }), win, n,
		s.Subs, s.RTP().Cmp(v.RTP) == 0)
	want := fmt.Sprintln(int64(24_300_000), "583186011", "1059263400235", int64(114_288_351),
		int64(7_701_300), int64(3_452_100), int64(87_480), int64(1),
		[]int64{16_598_700, 6_112_800, 1_199_700, 277_200, 85_500, 15_300, 9_000, 1_800}, true)
	if got != want {
		t.Errorf("窮舉\n得到 %s\n要   %s", got, want)
	}
	if got := s.Variance().RatString(); got != "2822221633587156431/41006250000000000" {
		t.Errorf("變異數 %s，應為 2822221633587156431/41006250000000000（約 68.8242 總押注²）", got)
	}
	// 連消的剪枝窮舉（載入時的期望值）與逐一開到停的窮舉逐項相同；碰到上限的組合是 0（R-02）。
	c := v.Cascade
	if c == nil {
		t.Fatal("報告沒有連消的統計")
	}
	if c.AtCap != 0 || c.MaxTotal != 25_968 || !slices.Equal(c.Drops, s.Subs) || c.Extra.Int64() != s.Later {
		t.Errorf("連消統計：上限 %d、掉落後還有贏分的最大一局 %d、掉落次數 %v、掉落後贏分 %s", c.AtCap, c.MaxTotal, c.Drops, c.Extra)
	}
	total := new(big.Rat)
	for _, r := range v.Shares() {
		total.Add(total, r)
	}
	if total.Cmp(v.Analytic) != 0 {
		t.Errorf("各符號的貢獻加總 %s，不等於理論 RTP %s", total.RatString(), v.Analytic.RatString())
	}
}

// neon-glacier §9（驗收 G7）：變異數約 69 總押注²，每個種子一千萬局；RTP、命中頻率與有掉落的局數都落在容許範圍。
// 固定種子在報告裡；這裡另加一個隨機種子，失敗時印出來。
func TestNeonGlacierConvergence(t *testing.T) {
	t.Parallel()
	random := randomSeed()
	v := report(t, glacier).Versions[0]
	if n := mathreport.SpinsFor(v.Stats.Variance()); n != 10_000_000 {
		t.Fatalf("每個種子 %d 局，規格是一千萬", n)
	}
	extra, err := mathreport.Simulate(reloadTitle(t, glacier, v.ID), random, 10_000_000, parallel)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(slices.Clone(v.Samples), extra) {
		if rtp, hit := s.Check(v.Stats); !rtp || !hit || !s.CheckTriggers(v.Stats) {
			t.Errorf("種子 %q：%d 局贏 %d 線注、命中 %d 局、有掉落 %d 局，RTP %v、命中 %v、掉落 %v", s.Seed, s.Spins, s.Won, s.Hits, s.Triggers, rtp, hit, s.CheckTriggers(v.Stats))
		}
	}
}
