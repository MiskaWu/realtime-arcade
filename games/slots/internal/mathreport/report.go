package mathreport

import (
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/cascade"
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
	Analytic *big.Rat     // 解析式的理論 RTP（全部機制的期望值加總）
	Combos   []mech.Combo // 單一條線的賠付組合表；判獎機制沒有提供時（例如路數）是空的
	Stats    *Stats       // 全窮舉；有追加流程時是基本局的窮舉加上複合和
	Feature  Compound     // 追加流程；只有判獎機制時是 nil
	Samples  []Sample     // 固定種子的蒙地卡羅
	// Fill 與 AtFill 是存起來的追加流程（Banked）的節奏：長期下每局滿格的機率、滿格時總格數的分布；其他時候是 nil。
	Fill   *big.Rat
	AtFill []*big.Rat
	// Cascade 是連消機制載入時的剪枝窮舉（engine.md §5.7）：報告列出掉落次數的分布與碰到上限的組合數，並與全窮舉逐項核對。沒有連消時是 nil。
	Cascade *cascade.Census
}

// censusTaker 是連消機制另外提供的精確統計。
type censusTaker interface {
	Census(strips [][]sim.Symbol) (cascade.Census, error)
}

// Compound 是只看基本局盤面的追加流程（engine.md §11 第 3 項，例如鎖定重轉）：盤面先歸成類別，同一類別的追加贏分同分布、
// 與基本局的贏分只透過類別相關；類別 0 是沒觸發，追加贏分恆為 0。單位是線注。
type Compound interface {
	Classifier
	Moments(class int) (mean, second *big.Rat) // 追加贏分的條件期望值與二階動差
	Bounds(class int) (low, high int64)        // 追加贏分的下限與上限，兩者都要碰得到
	// Describe 是報告裡這個追加流程的名稱，以及「每個類別」那張表多的欄名與值（例如鎖定重轉每個起始顆數的 E[L]）。
	Describe() (name string, columns []string, values func(class int) []*big.Rat)
}

// Banked 是存起來、之後才付的追加流程（第五款的收集條，engine.md §5.8、§13 第 3 項）。類別的「追加贏分」是這一局存入的值，
// 固定（Bounds 的上下限相同），不是這一局入帳的贏分：整局的和、平方和、RTP 與變異數是每局的回報（基本局贏分 + 存入的值）；
// 命中頻率與「贏分 ≥ 總押注」只算基本局；一局最多入帳用 Paid；開獎結果的存入格數（sim.Result.Collected）就是盤面的類別。
type Banked interface {
	Compound
	Paid(class int) int64 // 這一類的局最多付出多少（線注，全程同線注）
	// Fill 是節奏：p[k] 是一局落在類別 k 的機率；回答長期下每局滿格的機率，以及滿格時總格數 j 的分布 at[j]。
	Fill(p []*big.Rat) (rate *big.Rat, at []*big.Rat, err error)
}

// comboTable 是判獎機制可以另外提供的賠付組合表（固定線有、路數沒有）。
type comboTable interface {
	Combos(strips [][]sim.Symbol) []mech.Combo
}

// Analyze 算出一款每個版本的數學，並以窮舉核對解析式；兩者不一致就是 ErrCrossCheck。
// 支援一個判獎機制，或判獎機制加一個只看基本局盤面的追加流程（Compound）：基本局全窮舉，追加流程以複合和合成（engine.md §11 第 3 項）。
// load 每次交出一份新載入的同一款（理由見 Machines）。
func Analyze(load func() (*engine.Title, error), run Runner) (*Report, error) {
	t, err := load()
	if err != nil {
		return nil, err
	}
	feature, err := compound(t)
	if err != nil {
		return nil, err
	}
	table, _ := t.Mechanics[0].(comboTable)
	r := &Report{Title: t, Versions: make([]Version, len(t.Versions))}
	for i, v := range t.Versions {
		out, err := analyze(v, t.Mechanics, table, feature, source{load, i}, run)
		if err != nil {
			return nil, fmt.Errorf("%s 的版本 %s: %w", t.Model.ID, v.ID, err)
		}
		r.Versions[i] = out
	}
	return r, nil
}

// compound 是款式的追加流程（只看基本局盤面、要抽亂數）；只有判獎機制，或第二個機制是連消時是 nil：
// 連消不抽亂數，整局可以全窮舉，再和它自己載入時的剪枝窮舉逐項核對（crossCheck）。其他組合還不支援。
func compound(t *engine.Title) (Compound, error) {
	switch len(t.Mechanics) {
	case 1:
		return nil, nil
	case 2:
		if c, ok := t.Mechanics[1].(Compound); ok {
			return c, nil
		}
		if _, ok := t.Mechanics[1].(censusTaker); ok {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("%s 有 %d 個機制，只支援判獎機制，或再加一個只看基本局盤面的追加流程: %w", t.Model.ID, len(t.Mechanics), ErrUnsupported)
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

// base 是窮舉基本局用的：只有判獎機制的 Machine（追加流程要抽亂數，不能放進窮舉）。
func (s source) base() (*sim.Machine, error) {
	t, err := s.load()
	if err != nil {
		return nil, err
	}
	m := t.Versions[s.i].Machine
	base, err := sim.NewMachine(sim.Config{Title: m.Title(), Version: m.Version(), Hash: m.Hash(), Strips: m.Strips(), Units: m.Units(), Steps: []sim.Step{t.Mechanics[0]}})
	if err != nil {
		return nil, fmt.Errorf("只有判獎機制的 Machine: %w", err)
	}
	return base, nil
}

func analyze(v *engine.Version, mechanics []mech.Compiled, table comboTable, feature Compound, src source, run Runner) (Version, error) {
	strips := v.Machine.Strips()
	analytic := new(big.Rat)
	for _, m := range mechanics {
		er, err := m.ExpectedReturn(strips)
		if err != nil {
			return Version{}, fmt.Errorf("理論期望值: %w", err)
		}
		analytic.Add(analytic, er)
	}
	out := Version{Version: v, Analytic: analytic, Feature: feature}
	if table != nil {
		out.Combos = table.Combos(strips)
	}
	for _, m := range mechanics {
		if c, ok := m.(censusTaker); ok {
			census, err := c.Census(strips)
			if err != nil {
				return Version{}, fmt.Errorf("連消的窮舉: %w", err)
			}
			out.Cascade = &census
		}
	}
	var err error
	if feature == nil {
		out.Stats, err = Exhaust(src.full, run)
	} else {
		out.Stats, err = exhaust(src.base, feature, run)
	}
	if err != nil {
		return Version{}, err
	}
	if err = out.compound(); err != nil {
		return Version{}, err
	}
	if err = out.crossCheck(); err != nil {
		return Version{}, err
	}
	for _, seed := range fixedSeeds() {
		s, err := Simulate(src.full, seed, SpinsFor(out.Stats.Variance()), run)
		if err != nil {
			return Version{}, err
		}
		out.Samples = append(out.Samples, s)
	}
	return out, nil
}

// compound 把追加流程每個類別的條件分布填進窮舉的類別。觸發的局要一定贏到總押注（下限 ≥ 總押注），
// 命中頻率與「贏分 ≥ 總押注」才能把觸發的局整個算進去；不成立就拒絕產生報告（engine.md §11 第 3 項）。
// 存起來的追加流程（Banked）不付在這一局，命中只算基本局，所以不要求下限；改成要求存入固定，再算節奏（§13 第 3 項）。
func (v *Version) compound() error {
	if v.Feature == nil {
		return nil
	}
	banked, _ := v.Feature.(Banked)
	v.Stats.Banked = banked != nil
	for i := range v.Stats.Classes {
		c := &v.Stats.Classes[i]
		if c.Count == 0 { // 沒有停輪組合落在這一類（例如鎖定重轉 1 … trigger−1 顆），不用它的分布
			continue
		}
		c.Mean, c.Second = v.Feature.Moments(i)
		c.Low, c.High = v.Feature.Bounds(i)
		switch {
		case banked != nil && c.Low != c.High:
			return fmt.Errorf("類別 %d 的存入不固定（%d … %d 線注），蒙地卡羅算不出回報: %w", i, c.Low, c.High, ErrUnsupported)
		case banked != nil:
			c.Pay = banked.Paid(i)
		case i > 0 && c.Low < v.Stats.Units:
			return fmt.Errorf("類別 %d 的追加贏分最少 %d 線注，小於總押注 %d: %w", i, c.Low, v.Stats.Units, ErrUnsupported)
		}
	}
	if banked == nil {
		return nil
	}
	p := make([]*big.Rat, len(v.Stats.Classes))
	for i, c := range v.Stats.Classes {
		p[i] = big.NewRat(c.Count, v.Stats.Cycle)
	}
	var err error
	if v.Fill, v.AtFill, err = banked.Fill(p); err != nil {
		return fmt.Errorf("節奏: %w", err)
	}
	return nil
}

// Stored 是存起來的追加流程每局平均存入的值（線注）；其他時候是 nil。
func (v *Version) Stored() *big.Rat {
	if !v.Stats.Banked {
		return nil
	}
	out := new(big.Rat)
	for _, c := range v.Stats.Classes {
		if c.Count > 0 {
			out.Add(out, new(big.Rat).Mul(big.NewRat(c.Count, v.Stats.Cycle), c.Mean))
		}
	}
	return out
}

// crossCheck：窮舉的 RTP 等於解析式；每筆中獎的倍數加總等於贏分總和；有賠付組合表時，
// 每種連線在窮舉裡付錢的筆數等於單線的組合數 × 線數。
func (v *Version) crossCheck() error {
	if got := v.Stats.RTP(); got.Cmp(v.Analytic) != 0 {
		return fmt.Errorf("RTP：窮舉 %s、解析式 %s: %w", got.RatString(), v.Analytic.RatString(), ErrCrossCheck)
	}
	paid := new(big.Int)
	for _, row := range v.Stats.Pays {
		for _, x := range row {
			paid.Add(paid, big.NewInt(x))
		}
	}
	if paid.Cmp(v.Stats.Sum()) != 0 {
		return fmt.Errorf("每筆中獎的倍數加總 %s、贏分總和 %s: %w", paid, v.Stats.Sum(), ErrCrossCheck)
	}
	if c := v.Cascade; c != nil && (c.Combos != v.Stats.Cycle || !slices.Equal(c.Drops, v.Stats.Subs) || c.Extra.Cmp(big.NewInt(v.Stats.Later)) != 0) {
		return fmt.Errorf("連消：剪枝窮舉 %d 組、掉落次數 %v、掉落後贏分 %s；全窮舉 %d 組、%v、%d: %w",
			c.Combos, c.Drops, c.Extra, v.Stats.Cycle, v.Stats.Subs, v.Stats.Later, ErrCrossCheck)
	}
	if len(v.Combos) == 0 {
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

// FeatureShare 是追加流程對 RTP 的貢獻；沒有追加流程時是 nil。
func (v *Version) FeatureShare() *big.Rat {
	if v.Feature == nil {
		return nil
	}
	whole := v.Stats.WholeSum()
	whole.Sub(whole, new(big.Rat).SetInt(v.Stats.Sum()))
	return whole.Quo(whole, big.NewRat(v.Stats.Cycle*v.Stats.Units, 1))
}

// Shares 是每個符號在基本局對 RTP 的貢獻，照符號的順序；窮舉裡每筆中獎的倍數歸給它的符號。
// 用倍數而不是「筆數 × 賠付表」：路數的一筆是賠付 × 路數。
func (v *Version) Shares() []*big.Rat {
	out := make([]*big.Rat, len(v.Stats.Pays))
	for s := range out {
		sum := new(big.Int)
		for _, x := range v.Stats.Pays[s] {
			sum.Add(sum, big.NewInt(x))
		}
		out[s] = new(big.Rat).SetFrac(sum, big.NewInt(v.Stats.Cycle*v.Stats.Units))
	}
	return out
}
