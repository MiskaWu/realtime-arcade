package mathreport_test

import (
	"bytes"
	"errors"
	"math/big"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/holdrespin"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// compoundFS 是合成款式：3 輪 2 列、每輪「C A A A A A」，路數（ACE 3 連 1 倍、units 10）加鎖定重轉（3 顆觸發）。
// 小到可以逐一走過 216 組停點手算；RTP 是路數 25/54 加鎖定重轉的期望值，載入時核對（V12）。
var compoundFS = fstest.MapFS{
	"t/title.yaml": {Data: []byte(`schema: slots.title/v1
id: t
name: 測試
grid: {reels: 3, rows: 2}
symbols:
  - {code: A, id: ACE, name: A, kind: normal}
  - {code: C, id: CLUSTER, name: 晶簇, kind: scatter}
bet:
  line_bet_options: [1]
mechanics:
  - id: ways
    params: {min_count: 3, units: 10}
  - id: hold-respin
    params: {symbol: CLUSTER, trigger: 3, respins: 2, odds: "1/3", values: [1, 2], full: 5}
paytable: paytable.yaml
versions:
  - {id: v, reels: reels/v.yaml, rtp: "8097343/9565938"}
default_version: v
`)},
	"t/paytable.yaml": {Data: []byte("pays:\n  ACE: {3: 1}\n")},
	"t/reels/v.yaml":  {Data: []byte("strips:\n  - \"C A A A A A\"\n  - \"C A A A A A\"\n  - \"C A A A A A\"\n")},
}

func compoundTitle(tb testing.TB) func() (*engine.Title, error) {
	tb.Helper()
	reg, err := engine.NewRegistry(ways.New(), holdrespin.New())
	if err != nil {
		tb.Fatal(err)
	}
	return func() (*engine.Title, error) { return engine.Load(compoundFS, "t", reg) }
}

// engine.md §11 第 3 項：整局的和、平方和、命中、「贏分 ≥ 總押注」、觸發與最大贏分，
// 和「逐一走過每組停點、基本局照路數手算、追加流程乘上那一類的條件動差」相同。
func TestCompoundMatchesPerStop(t *testing.T) {
	t.Parallel()
	r, err := mathreport.Analyze(compoundTitle(t), parallel)
	if err != nil {
		t.Fatal(err)
	}
	v := &r.Versions[0]
	strip := "CAAAAA"
	sum, squares := new(big.Rat), new(big.Rat)
	var hits, geBet, triggers, most int64
	for s0 := range 6 {
		for s1 := range 6 {
			for s2 := range 6 {
				b, k := int64(1), 0
				for _, s := range []int{s0, s1, s2} {
					a := 0
					for row := range 2 {
						if strip[(s+row)%6] == 'A' {
							a++
						} else {
							k++
						}
					}
					b *= int64(a) // ACE 3 連 1 倍 × 路數；有一輪沒有 A 就是 0
				}
				class := 0
				if k >= 3 {
					class = k
				}
				mean, second := v.Feature.Moments(class)
				_, high := v.Feature.Bounds(class)
				x := big.NewRat(b, 1)
				sum.Add(sum, new(big.Rat).Add(x, mean))
				squares.Add(squares, new(big.Rat).Mul(x, x))
				squares.Add(squares, new(big.Rat).Mul(big.NewRat(2*b, 1), mean))
				squares.Add(squares, second)
				if b > 0 || class > 0 {
					hits++
				}
				if b >= 10 || class > 0 {
					geBet++
				}
				if class > 0 {
					triggers++
				}
				most = max(most, b+high)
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
		{"整局和", st.WholeSum(), sum},
		{"整局平方和", st.WholeSumSquares(), squares},
		{"RTP", st.RTP(), rtp},
		{"宣告 RTP", v.RTP, rtp},
		{"變異數", st.Variance(), variance},
		{"命中頻率", st.HitRate(), big.NewRat(hits, 216)},
		{"贏分 ≥ 總押注", st.GeBetRate(), big.NewRat(geBet, 216)},
		{"觸發頻率", st.TriggerRate(), big.NewRat(triggers, 216)},
	} {
		if c.got.Cmp(c.want) != 0 {
			t.Errorf("%s：報告 %s，逐組停點 %s", c.name, c.got.RatString(), c.want.RatString())
		}
	}
	if st.MaxWin() != most || triggers == 0 {
		t.Errorf("最大整局贏分 %d，逐組停點 %d；觸發 %d 組", st.MaxWin(), most, triggers)
	}
	for _, s := range v.Samples {
		if rtp, hit := s.Check(st); !rtp || !hit || !s.CheckTriggers(st) || s.Triggers == 0 {
			t.Errorf("種子 %q：贏 %d、命中 %d、觸發 %d，超出容許範圍", s.Seed, s.Won, s.Hits, s.Triggers)
		}
	}
	md := r.Markdown()
	for _, want := range []string{"## 鎖定重轉", "| 觸發鎖定重轉 |", "| 其中鎖定重轉 |", "## 基本局贏分分布", "| 觸發頻率 |", "| 變異數（總押注²） |"} {
		if !bytes.Contains(md, []byte(want)) {
			t.Errorf("報告沒有 %q", want)
		}
	}
}

// 追加流程的條件期望值錯了，整局 RTP 就和各機制解析式的和對不上，報告產不出來。
func TestCompoundCrossCheckBites(t *testing.T) {
	t.Parallel()
	load := compoundTitle(t)
	wrong := func() (*engine.Title, error) {
		tt, err := load()
		if err == nil {
			tt.Mechanics[1] = offByOne{tt.Mechanics[1], tt.Mechanics[1].(mathreport.Compound)}
		}
		return tt, err
	}
	if _, err := mathreport.Analyze(wrong, serial); !errors.Is(err, mathreport.ErrCrossCheck) {
		t.Errorf("條件期望值錯了：%v", err)
	}
}

type offByOne struct {
	mech.Compiled
	mathreport.Compound
}

func (o offByOne) Apply(s *sim.Spin) error { return o.Compiled.Apply(s) }

func (o offByOne) Moments(class int) (mean, second *big.Rat) {
	mean, second = o.Compound.Moments(class)
	if class > 0 {
		mean = new(big.Rat).Add(mean, big.NewRat(1, 1))
	}
	return mean, second
}

// 觸發的局不一定贏到總押注時，命中頻率與「贏分 ≥ 總押注」不能把觸發的局整個算進去：拒絕產生報告（engine.md §11 第 3 項）。
func TestCompoundNeedsWinOnTrigger(t *testing.T) {
	t.Parallel()
	tt, err := compoundTitle(t)()
	if err != nil {
		t.Fatal(err)
	}
	tt.Mechanics[1] = mayLose{tt.Mechanics[1], tt.Mechanics[1].(mathreport.Compound)}
	if _, err := mathreport.Analyze(func() (*engine.Title, error) { return tt, nil }, serial); !errors.Is(err, mathreport.ErrUnsupported) {
		t.Errorf("觸發的局可能贏不到總押注：%v", err)
	}
}

type mayLose struct {
	mech.Compiled
	mathreport.Compound
}

func (m mayLose) Apply(s *sim.Spin) error { return m.Compiled.Apply(s) }

func (m mayLose) Bounds(class int) (low, high int64) {
	_, high = m.Compound.Bounds(class)
	return 0, high
}

// 追加流程不是只看盤面的那一種（例如另一個判獎機制）時不支援。
func TestCompoundOnlyForClassifiers(t *testing.T) {
	t.Parallel()
	tt, err := compoundTitle(t)()
	if err != nil {
		t.Fatal(err)
	}
	tt.Mechanics = slices.Concat(tt.Mechanics, tt.Mechanics[:1])
	if _, err := mathreport.Analyze(func() (*engine.Title, error) { return tt, nil }, serial); !errors.Is(err, mathreport.ErrUnsupported) {
		t.Errorf("三個機制：%v", err)
	}
}
