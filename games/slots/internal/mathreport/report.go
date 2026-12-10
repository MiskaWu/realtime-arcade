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
	Analytic *big.Rat     // 解析式的理論 RTP
	Combos   []mech.Combo // 單一條線的賠付組合表；判獎機制沒有提供時（例如路數）是空的
	Stats    *Stats       // 全窮舉
	Samples  []Sample     // 固定種子的蒙地卡羅
}

// comboTable 是判獎機制可以另外提供的賠付組合表（固定線有、路數沒有）。
type comboTable interface {
	Combos(strips [][]sim.Symbol) []mech.Combo
}

// Analyze 算出一款每個版本的數學，並以窮舉核對解析式；兩者不一致就是 ErrCrossCheck。
// 目前只支援單一判獎機制：有追加流程的款式無法全窮舉（engine.md §10 第 3 項）。
// load 每次交出一份新載入的同一款（理由見 Machines）。
func Analyze(load func() (*engine.Title, error), run Runner) (*Report, error) {
	t, err := load()
	if err != nil {
		return nil, err
	}
	if len(t.Mechanics) != 1 {
		return nil, fmt.Errorf("%s 有 %d 個機制，只支援一個判獎機制: %w", t.Model.ID, len(t.Mechanics), ErrUnsupported)
	}
	table, _ := t.Mechanics[0].(comboTable)
	r := &Report{Title: t, Versions: make([]Version, len(t.Versions))}
	for i, v := range t.Versions {
		machines := func() (*sim.Machine, error) {
			fresh, err := load()
			if err != nil {
				return nil, err
			}
			return fresh.Versions[i].Machine, nil
		}
		out, err := analyze(v, t.Mechanics[0], table, machines, run)
		if err != nil {
			return nil, fmt.Errorf("%s 的版本 %s: %w", t.Model.ID, v.ID, err)
		}
		r.Versions[i] = out
	}
	return r, nil
}

func analyze(v *engine.Version, m mech.Compiled, table comboTable, machines Machines, run Runner) (Version, error) {
	strips := v.Machine.Strips()
	analytic, err := m.ExpectedReturn(strips)
	if err != nil {
		return Version{}, fmt.Errorf("理論期望值: %w", err)
	}
	out := Version{Version: v, Analytic: analytic}
	if table != nil {
		out.Combos = table.Combos(strips)
	}
	if out.Stats, err = Exhaust(machines, run); err != nil {
		return Version{}, err
	}
	if err = out.crossCheck(); err != nil {
		return Version{}, err
	}
	for _, seed := range fixedSeeds() {
		s, err := Simulate(machines, seed, SpinsFor(out.Stats.Variance()), run)
		if err != nil {
			return Version{}, err
		}
		out.Samples = append(out.Samples, s)
	}
	return out, nil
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

// Shares 是每個符號對 RTP 的貢獻，照符號的順序；窮舉裡每筆中獎的倍數歸給它的符號。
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
