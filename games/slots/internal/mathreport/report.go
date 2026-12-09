package mathreport

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 產生報告的錯誤。
var (
	ErrCrossCheck  = errors.New("窮舉與解析式不一致")
	ErrUnsupported = errors.New("這一款的機制還不能產生數學報告")
)

// Report 是一款的數學報告。
type Report struct {
	Title    *engine.Title
	Versions []Version
}

// Version 是一個 RTP 版本的數學。
type Version struct {
	*engine.Version
	Analytic   *big.Rat     // 解析式的理論 RTP（全部機制的期望值加總）
	Combos     []mech.Combo // 單一條線的賠付組合表；判獎機制沒有提供時是 nil
	Stats      *Stats       // 基本局的全窮舉（含追加流程在基本局盤面上付的）
	Free       *Stats       // 免費輪帶的全窮舉；沒有追加流程時是 nil
	Multiplier int64        // 免費遊戲贏分的倍數
	Spins      int64        // 蒙地卡羅每個種子的局數
	Samples    []Sample     // 固定種子的蒙地卡羅
}

// comboTable 是判獎機制可以另外提供的賠付組合表。
type comboTable interface {
	Combos(strips [][]sim.Symbol) []mech.Combo
}

// Feature 是追加流程給數學報告的部分（engine.md §10 第 3 項）。追加流程要抽亂數，不能放進全窮舉；
// 它不抽亂數就算得出的基本局部分（scatter 的贏分、給幾轉）在窮舉裡算，免費遊戲另外窮舉免費輪帶，再以獨立性合成。
type Feature interface {
	Award(s *sim.Spin) (int, error) // 把基本局盤面上付的贏分加進 s，回傳給幾轉
	Free() *sim.Machine             // 免費輪帶加判獎機制
	Multiplier() int64
}

// Analyze 算出一款每個版本的數學，並以窮舉核對解析式；兩者不一致就是 ErrCrossCheck。
// 支援一個判獎機制，或判獎機制加一個免費遊戲（Feature）。load 每次交出一份新載入的同一款（理由見 Machines）。
func Analyze(load func() (*engine.Title, error), run Runner) (*Report, error) {
	t, err := load()
	if err != nil {
		return nil, err
	}
	f, err := feature(t)
	if err != nil {
		return nil, err
	}
	var free *Stats // 免費輪帶是機制參數，每個版本都一樣，只窮舉一次
	if f != nil {
		if free, err = Exhaust(source{load, 0}.free, run); err != nil {
			return nil, fmt.Errorf("%s 的免費輪帶: %w", t.Model.ID, err)
		}
	}
	r := &Report{Title: t, Versions: make([]Version, len(t.Versions))}
	for i, v := range t.Versions {
		out, err := analyze(t, v, source{load, i}, free, run)
		if err != nil {
			return nil, fmt.Errorf("%s 的版本 %s: %w", t.Model.ID, v.ID, err)
		}
		r.Versions[i] = out
	}
	return r, nil
}

// feature 是款式的免費遊戲；只有判獎機制時是 nil。其他組合還不支援。
func feature(t *engine.Title) (Feature, error) {
	switch len(t.Mechanics) {
	case 1:
		return nil, nil
	case 2:
		if f, ok := t.Mechanics[1].(Feature); ok {
			return f, nil
		}
	}
	return nil, fmt.Errorf("%s 有 %d 個機制，只支援判獎機制加一個免費遊戲: %w", t.Model.ID, len(t.Mechanics), ErrUnsupported)
}

// source 從新載入的一份款式交出第 i 個版本要的 Machine；每個工作各要一份（理由見 Machines）。
type source struct {
	load func() (*engine.Title, error)
	i    int
}

// full 是開獎用的 Machine。
func (s source) full() (*sim.Machine, error) {
	t, err := s.load()
	if err != nil {
		return nil, err
	}
	return t.Versions[s.i].Machine, nil
}

// base 是窮舉基本局用的：只有判獎機制的 Machine，加上免費遊戲（由窮舉呼叫 Award，不抽亂數）。
func (s source) base() (*sim.Machine, Feature, error) {
	t, err := s.load()
	if err != nil {
		return nil, nil, err
	}
	m := t.Versions[s.i].Machine
	f, err := feature(t)
	if f == nil || err != nil {
		return m, nil, err
	}
	base, err := sim.NewMachine(sim.Config{Title: m.Title(), Units: m.Units(), Strips: m.Strips(), Steps: []sim.Step{t.Mechanics[0]}})
	if err != nil {
		return nil, nil, fmt.Errorf("只有判獎機制的 Machine: %w", err)
	}
	return base, f, nil
}

// free 是窮舉免費輪帶用的 Machine。
func (s source) free() (*sim.Machine, error) {
	t, err := s.load()
	if err != nil {
		return nil, err
	}
	f, err := feature(t)
	if f == nil || err != nil {
		return nil, fmt.Errorf("%s 沒有免費遊戲: %w", t.Model.ID, errors.Join(err, ErrUnsupported))
	}
	return f.Free(), nil
}

func analyze(t *engine.Title, v *engine.Version, src source, free *Stats, run Runner) (Version, error) {
	strips := v.Machine.Strips()
	out := Version{Version: v, Analytic: new(big.Rat), Multiplier: 1}
	for _, m := range t.Mechanics {
		r, err := m.ExpectedReturn(strips)
		if err != nil {
			return Version{}, fmt.Errorf("理論期望值: %w", err)
		}
		out.Analytic.Add(out.Analytic, r)
	}
	if table, ok := t.Mechanics[0].(comboTable); ok {
		out.Combos = table.Combos(strips)
	}
	var err error
	if out.Stats, err = exhaust(src.base, run); err != nil {
		return Version{}, err
	}
	var freeStrips [][]sim.Symbol
	if f, _ := feature(t); f != nil {
		out.Multiplier, freeStrips, out.Free = f.Multiplier(), f.Free().Strips(), free
	}
	if err = out.crossCheck(t, freeStrips); err != nil {
		return Version{}, err
	}
	out.Spins = SpinsFor(out.Variance())
	for _, seed := range fixedSeeds() {
		s, err := Simulate(src.full, seed, out.Spins, run)
		if err != nil {
			return Version{}, err
		}
		out.Samples = append(out.Samples, s)
	}
	return out, nil
}

// crossCheck：窮舉的 RTP 等於解析式；判獎機制的部分（基本局、免費輪帶）各自等於它的期望值；
// 有賠付組合表時，每種連線在窮舉裡付錢的筆數等於單線的組合數 × 線數。
func (v *Version) crossCheck(t *engine.Title, freeStrips [][]sim.Symbol) error {
	if got := v.ExhaustiveRTP(); got.Cmp(v.Analytic) != 0 {
		return fmt.Errorf("RTP：窮舉 %s、解析式 %s: %w", got.RatString(), v.Analytic.RatString(), ErrCrossCheck)
	}
	eval, err := t.Mechanics[0].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		return fmt.Errorf("判獎機制的期望值: %w", err)
	}
	if got := v.Evaluated(); got.Cmp(eval) != 0 {
		return fmt.Errorf("判獎機制的部分：窮舉 %s、解析式 %s: %w", got.RatString(), eval.RatString(), ErrCrossCheck)
	}
	if v.Free != nil {
		free, err := t.Mechanics[0].ExpectedReturn(freeStrips)
		if err != nil {
			return fmt.Errorf("免費輪帶的期望值: %w", err)
		}
		if got := v.Free.RTP(); got.Cmp(free) != 0 {
			return fmt.Errorf("免費一轉：窮舉 %s、解析式 %s: %w", got.RatString(), free.RatString(), ErrCrossCheck)
		}
		// 命中頻率與「贏分 ≥ 總押注」只看基本局，前提是觸發的局在基本局就已經贏到總押注。
		for tr := range v.Stats.Triggered {
			if tr.Win < v.Stats.Units {
				return fmt.Errorf("觸發的局基本局只贏 %d 線注，命中頻率不能只看基本局: %w", tr.Win, ErrUnsupported)
			}
		}
	}
	if v.Combos == nil {
		return nil
	}
	var want, got int64
	for _, c := range v.Combos {
		n := int64(c.Ways) * v.Stats.Units
		if counted := v.Stats.Lines[c.Symbol][c.Count]; counted != n {
			return fmt.Errorf("%s 的 %d 連：窮舉 %d 筆、解析式 %d 筆: %w", v.Machine.Title().Symbols[c.Symbol].ID, c.Count, counted, n, ErrCrossCheck)
		}
		want += n
	}
	for _, row := range v.Stats.Lines {
		for _, n := range row {
			got += n
		}
	}
	if got != want {
		return fmt.Errorf("付錢的線：窮舉 %d 筆、解析式 %d 筆: %w", got, want, ErrCrossCheck)
	}
	return nil
}

// Shares 是基本局每個符號對 RTP 的貢獻，照符號的順序；由窮舉裡的贏分歸類。
func (v *Version) Shares() []*big.Rat { return v.Stats.Shares() }

// Evaluated 是判獎機制在基本局的部分（每單位總押注）。
func (v *Version) Evaluated() *big.Rat {
	sum := new(big.Int).Sub(v.Stats.Sum(), big.NewInt(v.Stats.Awarded))
	return new(big.Rat).SetFrac(sum, big.NewInt(v.Stats.Cycle*v.Stats.Units))
}

// Scatter 是追加流程在基本局盤面上付的部分（每單位總押注）。
func (v *Version) Scatter() *big.Rat { return big.NewRat(v.Stats.Awarded, v.Stats.Cycle*v.Stats.Units) }

// FreeGames 是免費遊戲的部分（每單位總押注）：倍數 × E[轉數] × 免費一轉的期望值。
func (v *Version) FreeGames() *big.Rat {
	if v.Free == nil {
		return new(big.Rat)
	}
	n, _, _ := v.Stats.Awards()
	out := new(big.Rat).SetFrac(n, big.NewInt(v.Stats.Cycle))
	return out.Mul(out, v.Free.RTP()).Mul(out, big.NewRat(v.Multiplier, 1))
}

// ExhaustiveRTP 是窮舉算出的一局期望贏分（每單位總押注）；有免費遊戲時以獨立性合成。
func (v *Version) ExhaustiveRTP() *big.Rat {
	if v.Free == nil {
		return v.Stats.RTP()
	}
	return new(big.Rat).Add(v.Stats.RTP(), v.FreeGames())
}

// Variance 是一局贏分的變異數（總押注²）。有免費遊戲時用複合和的公式（neon-quarry §8）：
// E[X²] = (E[b²] + 2m E[bN] E[y] + m² (E[N] Var[y] + E[N²] E[y]²)) / u²。
func (v *Version) Variance() *big.Rat {
	if v.Free == nil {
		return v.Stats.Variance()
	}
	cycle, u, m := big.NewInt(v.Stats.Cycle), big.NewRat(v.Stats.Units, 1), big.NewRat(v.Multiplier, 1)
	mean := func(sum, n *big.Int) *big.Rat { return new(big.Rat).SetFrac(sum, n) }
	n, n2, winN := v.Stats.Awards()
	freeCycle := big.NewInt(v.Free.Cycle)
	y, y2 := mean(v.Free.Sum(), freeCycle), mean(v.Free.SumSquares(), freeCycle)
	varY := new(big.Rat).Sub(y2, new(big.Rat).Mul(y, y))
	second := mean(v.Stats.SumSquares(), cycle)
	second.Add(second, new(big.Rat).Mul(new(big.Rat).Mul(big.NewRat(2, 1), m), new(big.Rat).Mul(mean(winN, cycle), y)))
	inner := new(big.Rat).Add(new(big.Rat).Mul(mean(n, cycle), varY), new(big.Rat).Mul(mean(n2, cycle), new(big.Rat).Mul(y, y)))
	second.Add(second, new(big.Rat).Mul(new(big.Rat).Mul(m, m), inner))
	second.Quo(second, new(big.Rat).Mul(u, u))
	first := v.ExhaustiveRTP()
	return second.Sub(second, first.Mul(first, first))
}

// HitRate 是一局贏分大於 0 的機率；觸發的局在基本局就已經贏到總押注（crossCheck 檢查過），所以只看基本局。
func (v *Version) HitRate() *big.Rat { return v.Stats.HitRate() }

// TriggerRate 是觸發免費遊戲的機率；沒有追加流程時是 0。
func (v *Version) TriggerRate() *big.Rat { return v.Stats.TriggerRate() }

// PerTrigger 是每次觸發的平均贏分（追加流程付的加免費遊戲，總押注）；沒有觸發時是 0。
func (v *Version) PerTrigger() *big.Rat {
	rate := v.TriggerRate()
	if rate.Sign() == 0 {
		return new(big.Rat)
	}
	sum := new(big.Rat).Add(v.Scatter(), v.FreeGames())
	return sum.Quo(sum, rate)
}

// MaxWin 是一局理論上的最大贏分（線注）：基本局的最大，或觸發的局加上每一轉都開出免費一轉的最大。
func (v *Version) MaxWin() int64 {
	most, _ := v.Stats.Max()
	if v.Free == nil {
		return most
	}
	free, _ := v.Free.Max()
	for tr := range v.Stats.Triggered {
		most = max(most, tr.Win+int64(tr.Spins)*free*v.Multiplier)
	}
	return most
}

// Model 是蒙地卡羅比對用的精確值。
func (v *Version) Model() Model {
	return Model{Units: v.Stats.Units, RTP: v.ExhaustiveRTP(), Variance: v.Variance(), HitRate: v.HitRate(), TriggerRate: v.TriggerRate()}
}
