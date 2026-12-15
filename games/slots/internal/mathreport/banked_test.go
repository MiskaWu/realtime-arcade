package mathreport_test

import (
	"bytes"
	"errors"
	"math/big"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// bankedFS 是合成款式：3 輪 2 列、每輪「N A A A A A」，路數（ACE 3 連 1 倍、units 10）加收集條（滿 3 格、每顆存 2 倍線注）。
// 路數 RTP 25/54（同 compoundFS）；每局平均 1 顆花蜜（每輪的視窗有 N 的機率 1/3），收集條 1 × 2/10 = 1/5；合計 179/270。
var bankedFS = fstest.MapFS{
	"t/title.yaml": {Data: []byte(`schema: slots.title/v1
id: t
name: 測試
grid: {reels: 3, rows: 2}
symbols:
  - {code: A, id: ACE, name: A, kind: normal}
  - {code: N, id: NECTAR, name: 花蜜, kind: scatter}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: 3, units: 10}
  - id: meter
    params: {symbol: NECTAR, cells: 3, value: 2}
paytable: paytable.yaml
versions:
  - {id: v, reels: reels/v.yaml, rtp: "179/270"}
default_version: v
`)},
	"t/paytable.yaml": {Data: []byte("pays:\n  ACE: {3: 1}\n")},
	"t/reels/v.yaml":  {Data: []byte("strips:\n  - \"N A A A A A\"\n  - \"N A A A A A\"\n  - \"N A A A A A\"\n")},
}

func bankedTitle(tb testing.TB) func() (*engine.Title, error) {
	tb.Helper()
	reg, err := engine.NewRegistry(ways.New(), meter.New())
	if err != nil {
		tb.Fatal(err)
	}
	return func() (*engine.Title, error) { return engine.Load(bankedFS, "t", reg) }
}

// engine.md §13 第 3 項：存起來的追加流程，整局的和、平方和、RTP 與變異數是每局的回報（基本局贏分 + 存入的值）；
// 命中、「贏分 ≥ 總押注」只算基本局；最大入帳是「基本局贏分 + 這一類最多付出」；觸發是有收集符號的局。
// 每一項和「逐一走過 216 組停點手算」相同；滿格的機率是手算的 6859/22869（每局 d 顆的機率 8、12、6、1 / 27，
// 從 m 格起平均還要 T(m) 局：T(2) = 27/19、T(1) = 837/361、T(0) = 22869/6859）。
func TestBankedMatchesPerStop(t *testing.T) {
	t.Parallel()
	r, err := mathreport.Analyze(bankedTitle(t), parallel)
	if err != nil {
		t.Fatal(err)
	}
	v := &r.Versions[0]
	strip := "NAAAAA"
	sum, squares := new(big.Rat), new(big.Rat)
	var hits, geBet, triggers, most, drops int64
	for s0 := range 6 {
		for s1 := range 6 {
			for s2 := range 6 {
				b, k := int64(1), int64(0)
				for _, s := range []int{s0, s1, s2} {
					a := int64(0)
					for row := range 2 {
						if strip[(s+row)%6] == 'A' {
							a++
						} else {
							k++
						}
					}
					b *= a
				}
				x := big.NewRat(b+2*k, 1)
				sum.Add(sum, x)
				squares.Add(squares, new(big.Rat).Mul(x, x))
				if b > 0 {
					hits++
				}
				if b >= 10 {
					geBet++
				}
				paid := int64(0)
				if k > 0 {
					triggers++
					paid = (2 + k) * 2
				}
				most = max(most, b+paid)
				drops += k
			}
		}
	}
	st := v.Stats
	rtp := new(big.Rat).Quo(sum, big.NewRat(216*10, 1))
	variance := new(big.Rat).Quo(squares, big.NewRat(216*100, 1))
	variance.Sub(variance, new(big.Rat).Mul(rtp, rtp))
	for _, c := range []struct {
		name      string
		got, want *big.Rat
	}{
		{"回報的和", st.WholeSum(), sum},
		{"回報的平方和", st.WholeSumSquares(), squares},
		{"RTP", st.RTP(), rtp},
		{"宣告 RTP", v.RTP, big.NewRat(179, 270)},
		{"變異數", st.Variance(), variance},
		{"命中頻率", st.HitRate(), big.NewRat(hits, 216)},
		{"贏分 ≥ 總押注", st.GeBetRate(), big.NewRat(geBet, 216)},
		{"有花蜜的局", st.TriggerRate(), big.NewRat(triggers, 216)},
		{"每局滿格", v.Fill, big.NewRat(6859, 22869)},
		{"每局平均花蜜", big.NewRat(drops, 216), big.NewRat(1, 1)},
	} {
		if c.got == nil || c.got.Cmp(c.want) != 0 {
			t.Errorf("%s：報告 %v，手算 %s", c.name, c.got, c.want.RatString())
		}
	}
	if st.MaxWin() != most {
		t.Errorf("一局最多入帳 %d，逐組停點 %d", st.MaxWin(), most)
	}
	for _, s := range v.Samples {
		if rtp, hit := s.Check(st); !rtp || !hit || !s.CheckTriggers(st) || !s.CheckCollected(st) || s.Triggers == 0 {
			t.Errorf("種子 %q：贏 %d、命中 %d、有花蜜 %d、存入 %v，超出容許範圍", s.Seed, s.Won, s.Hits, s.Triggers, s.Collected)
		}
	}
	md := r.Markdown()
	for _, want := range []string{"## 收集條", "| 其中收集條 |", "| 有收集符號的局 |", "| 每局滿格（長期） |", "| 一局最多入帳（上限，全程同線注） |", "6859/22869", "| 平均收集符號數 |"} {
		if !bytes.Contains(md, []byte(want)) {
			t.Errorf("報告沒有 %q", want)
		}
	}
	// 營運統計照列名讀變異數（opsstats.Variances）：列名不變，值是回報的變異數。
	if row := "| 變異數（總押注²） | " + variance.RatString() + " ≈"; !bytes.Contains(md, []byte(row)) {
		t.Errorf("報告沒有 %q", row)
	}
	for _, unwanted := range []string{"觸發的局", "| 觸發收集條 |"} {
		if bytes.Contains(md, []byte(unwanted)) {
			t.Errorf("報告不該有 %q（存入不是這一局的贏分）", unwanted)
		}
	}
}

// 蒙地卡羅的 RTP 用回報：只看入帳的基本局贏分會短少存入的部分，要判超出範圍；存入格數的總和也核對。
func TestBankedSampleChecks(t *testing.T) {
	t.Parallel()
	r, err := mathreport.Analyze(bankedTitle(t), serial)
	if err != nil {
		t.Fatal(err)
	}
	st, s := r.Versions[0].Stats, r.Versions[0].Samples[0]
	short := s
	short.Collected = nil
	if rtp, _ := short.Check(st); rtp {
		t.Error("少了存入的部分，RTP 還在範圍內")
	}
	if short.CheckCollected(st) {
		t.Error("存入格數全是 0，花蜜數的核對還通過")
	}
	doubled := s
	doubled.Collected = append([]int64(nil), s.Collected...)
	doubled.Collected[1] *= 2
	if doubled.CheckCollected(st) {
		t.Error("1 顆的局數加倍，花蜜數的核對還通過")
	}
}

// 存起來的追加流程每一類的存入要固定（上下限相同），蒙地卡羅才能從存入格數算回報；不是就拒絕產生報告。
func TestBankedNeedsFixedStore(t *testing.T) {
	t.Parallel()
	tt, err := bankedTitle(t)()
	if err != nil {
		t.Fatal(err)
	}
	tt.Mechanics[1] = loose{tt.Mechanics[1], tt.Mechanics[1].(mathreport.Banked)}
	if _, err := mathreport.Analyze(func() (*engine.Title, error) { return tt, nil }, serial); !errors.Is(err, mathreport.ErrUnsupported) {
		t.Errorf("存入不固定：%v", err)
	}
}

type loose struct {
	mech.Compiled
	mathreport.Banked
}

func (l loose) Apply(s *sim.Spin) error { return l.Compiled.Apply(s) }

func (l loose) Bounds(class int) (low, high int64) {
	_, high = l.Banked.Bounds(class)
	return 0, high
}
