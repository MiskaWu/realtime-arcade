package mathreport_test

import (
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
)

const geode = "neon-geode"

// geodeVarianceNum／Den 是第三款整局贏分的變異數（總押注²），既約分數。
const (
	geodeVarianceNum = "" +
		"1101086207343037520831258469540743896409141991480412844169527780557386391119425647808066712319880121" +
		"8172969982905365912100876314406852884763992301007117013761249327163983664948247595524983150008035942" +
		"5427228769259050087670610884909070054368700832316814912167315649435943824747832169958467951153286551"
	geodeVarianceDen = "" +
		"2353982798189026705805228683366082799056286930028807260565399936049019978946666039058860755789910885" +
		"4018445689918671625485903425961860457246253516901789585429414884388484974416201932926670266534846414" +
		"74980772283504557997020221943543007337611299976743694949381326449048088602055435878400000000000000"
)

// neon-geode §7：基本局的全窮舉、晶簇數的分布與整局的複合和，每一個數字（驗收 G7）。
func TestNeonGeodeExhaustive(t *testing.T) {
	t.Parallel()
	v := report(t, geode).Versions[0]
	s := v.Stats
	win, n := s.Max()
	got := fmt.Sprintln(s.Cycle, s.Sum(), s.SumSquares(),
		s.Count(func(w int64) bool { return w > 0 }), s.Count(func(w int64) bool { return w >= s.Units }), win, n,
		s.TriggerRate().RatString(), s.HitRate().RatString(), s.GeBetRate().RatString(), s.MaxWin(), s.RTP().Cmp(v.RTP) == 0)
	want := fmt.Sprintln(int64(24_300_000), "369757548", "475427633324", int64(9_545_400), int64(3_440_120), int64(60_750), int64(1),
		"2917/253125", big.NewRat(9_794_968, 24_300_000).RatString(), big.NewRat(3_715_000, 24_300_000).RatString(), int64(60_750), true)
	if got != want {
		t.Errorf("窮舉\n得到 %s\n要   %s", got, want)
	}
	// 變異數逐位比對精確分數（約 46.7755 總押注²）：數學複核用和實作不同的算法獨立算出同一個分數
	// （games/slots/docs/math-review/neon-geode-2026-12-15.md）；只比小數的話，報告的黃金檔就是唯一的釘子，而它是實作產出的。
	if got := s.Variance().RatString(); got != geodeVarianceNum+"/"+geodeVarianceDen {
		t.Errorf("變異數 %s，應為複核過的精確分數", got)
	}
	if f, _ := s.Variance().Float64(); f < 46.7755-5e-5 || f > 46.7755+5e-5 {
		t.Errorf("變異數 %v，規格約 46.7755", f)
	}
	// 各符號（基本局）加鎖定重轉的貢獻，加總等於理論 RTP。
	total := v.FeatureShare()
	for _, r := range v.Shares() {
		total = new(big.Rat).Add(total, r)
	}
	if total.Cmp(v.Analytic) != 0 {
		t.Errorf("各項貢獻加總 %s，不等於理論 RTP %s", total.RatString(), v.Analytic.RatString())
	}
}

// neon-geode §9（驗收 G8）：變異數約 47 總押注²，每個種子一千萬局；RTP、整局命中頻率與觸發頻率都落在容許範圍。
// 固定種子在報告裡；這裡另加一個隨機種子，失敗時印出來。
func TestNeonGeodeConvergence(t *testing.T) {
	t.Parallel()
	random := randomSeed()
	v := report(t, geode).Versions[0]
	if n := mathreport.SpinsFor(v.Stats.Variance()); n != 10_000_000 {
		t.Fatalf("每個種子 %d 局，規格是一千萬", n)
	}
	extra, err := mathreport.Simulate(reloadTitle(t, geode, v.ID), random, 10_000_000, parallel)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(slices.Clone(v.Samples), extra) {
		if rtp, hit := s.Check(v.Stats); !rtp || !hit || !s.CheckTriggers(v.Stats) {
			t.Errorf("種子 %q：%d 局贏 %d 線注、命中 %d 局、觸發 %d 局，RTP %v、命中 %v、觸發 %v", s.Seed, s.Spins, s.Won, s.Hits, s.Triggers, rtp, hit, s.CheckTriggers(v.Stats))
		}
	}
}
