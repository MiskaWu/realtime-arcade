package mathreport

import (
	"bytes"
	"math"
	"math/big"
	"os"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// build 只算一次：窮舉加兩種模擬約數秒，四個測試共用。
var build = sync.OnceValues(Build)

func report(t *testing.T) *Report {
	t.Helper()
	r, err := build()
	if err != nil {
		t.Fatalf("產生報告失敗：%v", err)
	}
	return r
}

// 憲法第 3 條：CI 重新產生數學報告，與提交的不同就失敗。規則數值、結算或模擬改了要重新產生並提交。
func TestReportUpToDate(t *testing.T) {
	got := report(t).Markdown()
	want, err := os.ReadFile("../../docs/math-report.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("games/memory-rush/docs/math-report.md 和程式算出來的不同；在 repo 根目錄執行 `go run ./games/memory-rush/cmd/mathreport` 重新產生並提交（%d 位元組，程式算出 %d 位元組）", len(want), len(got))
	}
}

// game-rules §10 的變異數表（bet = 1），從規格抄來的十進位字串；報告的精確值要逐位相等。
var specVariance = [rules.NumKinds + 1]string{
	rules.KindMemoryCard:   "0.9984",
	rules.KindMemoryModule: "3.8784",
	rules.KindSSD:          "8.6784",
	rules.KindRefurb:       "27.8784",
	rules.KindGPUBoss:      "95.0784",
}

// 精確值對規格：派彩機率 = 擊殺門檻 ÷ 10^6（翻新貨再乘 1 − 假貨機率），每次命中 RTP = 24/25，變異數等於 §10 的表。
func TestExactMatchesSpec(t *testing.T) {
	r := report(t)
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		e := r.Exact[k]
		p := big.NewRat(int64(rules.Kinds[k].KillPPM), ppm)
		if k == rules.KindRefurb {
			p.Mul(p, big.NewRat(ppm-rules.RefurbFakePPM, ppm))
		}
		if e.P.Cmp(p) != 0 {
			t.Errorf("%s：派彩機率 %s，規則數值算出 %s", Names[k], e.P.RatString(), p.RatString())
		}
		if e.RTP.Cmp(big.NewRat(24, 25)) != 0 {
			t.Errorf("%s：每次命中 RTP %s，應為 24/25", Names[k], e.RTP.RatString())
		}
		want, ok := new(big.Rat).SetString(specVariance[k])
		if !ok || e.Var.Cmp(want) != 0 {
			t.Errorf("%s：變異數 %s，§10 的表是 %s", Names[k], e.Var.RatString(), specVariance[k])
		}
		if e.Multiplier != rules.Kinds[k].Multiplier {
			t.Errorf("%s：帳本的派彩倍數 %d，規則是 %d", Names[k], e.Multiplier, rules.Kinds[k].Multiplier)
		}
	}
}

// 兩種模擬都要在 ±4σ 內；種子固定，結果確定，不會偶發失敗。
func TestSimulationsWithinTolerance(t *testing.T) {
	r := report(t)
	if len(r.HitSim) != len(HitSeeds)*rules.NumKinds {
		t.Fatalf("每次命中的模擬應有 %d 列，實際 %d", len(HitSeeds)*rules.NumKinds, len(r.HitSim))
	}
	for _, h := range r.HitSim {
		if h.Hits != HitsPerSeed || math.Abs(h.Sigma) > ToleranceSigma {
			t.Errorf("%s 種子 %d：命中 %d、偏離 %.2fσ", Names[h.Kind], h.Seed+1, h.Hits, h.Sigma)
		}
	}
	for k := rules.Kind(0); k <= rules.NumKinds; k++ {
		rtp, sig := r.Sigma(k)
		if math.Abs(sig) > ToleranceSigma {
			t.Errorf("整局模擬 %s：RTP %.4f、偏離 %.2fσ", Names[k], rtp, sig)
		}
	}
	// 整局模擬要真的打到每一種目標，翻新貨要同時出現真品與假貨，否則上面的斷言是空的。
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		tl := r.Rounds.ByKind[k]
		if tl.Hits == 0 || tl.Kills == 0 || (k == rules.KindRefurb) != (tl.Fakes > 0) {
			t.Errorf("整局模擬 %s：命中 %d、擊殺 %d、假貨 %d", Names[k], tl.Hits, tl.Kills, tl.Fakes)
		}
	}
	if len(r.Rounds.RoundRTPs) != Rounds {
		t.Errorf("整局模擬應有 %d 局的 RTP，實際 %d", Rounds, len(r.Rounds.RoundRTPs))
	}
}
