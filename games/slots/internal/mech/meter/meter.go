// Package meter 是跨局收集條的追加流程（docs/spec/engine.md §5.8）：盤面上每一顆收集符號存「固定倍數 × 這一局的線注」積分，
// 格數到門檻就把存量一次付出、歸零。機制本身只數盤面、不抽亂數；跨局的狀態由結算保存，轉移規則是這個套件的純函式 Rule.Next。
package meter

import (
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 機制的錯誤。
var (
	ErrParams  = errors.New("meter 機制的參數不合規") // engine.md §4 V8
	ErrStrips  = errors.New("輪帶條數與輪數不符")
	ErrUnbound = errors.New("meter 還沒綁定判獎機制")
)

// 參數的範圍（engine.md §5.8）。
const (
	minCells = 2
	maxCells = 100
	maxValue = 10_000
)

type params struct {
	Symbol string `yaml:"symbol"`
	Cells  int    `yaml:"cells"`
	Value  int64  `yaml:"value"`
}

// Rule 是一款收集條的規則：滿格的門檻與每一顆存入的值（線注的倍數）。
type Rule struct {
	Cells int
	Value int64
}

// State 是一條收集條：目前的格數與存量（積分）。
type State struct {
	Cells  int
	Banked int64
}

// Next 是 engine.md §5.8 的狀態轉移：存入 d 顆、每顆 Value × 線注；格數到門檻就付出全部存量（含這一局存入的）並歸零，溢出的格數不留。
// 溢位：存量上界 (Cells − 1) × Value × 線注，付出上界 (Cells − 1 + 盤面格數) × Value × 線注，最大約 1.3 × 10⁹，遠小於 int64 與 2^53。
func (r Rule) Next(s State, d int, lineBet int64) (State, int64) {
	next := State{Cells: s.Cells + d, Banked: s.Banked + int64(d)*r.Value*lineBet}
	if next.Cells >= r.Cells {
		return State{}, next.Banked
	}
	return next, 0
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 meter 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "meter" }

// Kind 是追加流程。
func (Mechanic) Kind() mech.Kind { return mech.Feature }

// Compile 檢查參數並綁定這一款（engine.md §5.8 的 V8）。期望值要除以判獎機制的 units，所以算期望值之前要先 Bind。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	sym := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.ID == ps.Symbol })
	switch {
	case sym < 0:
		return nil, fmt.Errorf("%w: symbol %q 不在符號表", ErrParams, ps.Symbol)
	case t.Symbols[sym].Kind != sim.Scatter:
		return nil, fmt.Errorf("%w: symbol %q 不是 scatter", ErrParams, ps.Symbol)
	case slices.ContainsFunc(t.Pays[sym], func(v int64) bool { return v != 0 }):
		return nil, fmt.Errorf("%w: %q 不經判獎付錢，賠付表那一列要全是 0", ErrParams, ps.Symbol)
	case ps.Cells < minCells || ps.Cells > maxCells:
		return nil, fmt.Errorf("%w: cells = %d，要在 %d 到 %d", ErrParams, ps.Cells, minCells, maxCells)
	case ps.Value < 1 || ps.Value > maxValue:
		return nil, fmt.Errorf("%w: value = %d，要在 1 到 %d", ErrParams, ps.Value, maxValue)
	}
	return &compiled{
		reels: t.Reels, rows: t.Rows, symbol: sim.Symbol(sym), rule: Rule{Cells: ps.Cells, Value: ps.Value},
		canonical: fmt.Sprintf("symbol=%s;cells=%d;value=%d", ps.Symbol, ps.Cells, ps.Value),
	}, nil
}

// compiled 是綁定某一款的 meter。
type compiled struct {
	reels, rows int
	symbol      sim.Symbol
	rule        Rule
	units       int64 // 判獎機制的 units；Bind 之後才有
	canonical   string
}

// Info 見 mech.Info：不抽亂數（V13 = 0）。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, UsesScatter: true}
}

// Rule 是這一款收集條的規則；結算用它轉移收集條（game-rules §6 第 8 步、§9.4）。
func (c *compiled) Rule() Rule { return c.rule }

// Bind 記下判獎機制的 units。判獎機制只接 ways 或 lines（V8 最後一項）：收集條只看基本局盤面，別種判獎的盤面與 units 意思未定。
func (c *compiled) Bind(evaluator mech.Compiled) error {
	info := evaluator.Info()
	if !slices.Contains(judges(), info.Judge) {
		return fmt.Errorf("%w: 判獎機制是 %q，只接 %v", ErrParams, info.Judge, judges())
	}
	if info.Units < 1 {
		return fmt.Errorf("%w: 判獎機制沒有 units", ErrParams)
	}
	c.units = info.Units
	return nil
}

// judges 是收集條接得上的判獎機制；機制不留套件層狀態，所以寫成函式。
func judges() []string { return []string{"lines", "ways"} }

// Apply 數基本局盤面上收集符號的格數，記成存入格數；不產生贏分、不抽亂數。
func (c *compiled) Apply(s *sim.Spin) error {
	n := 0
	for _, x := range s.Window() {
		if x == c.symbol {
			n++
		}
	}
	s.SetCollected(n)
	return nil
}

// ExpectedReturn = E[d] × value / units，E[d] = Σ_r rows × count_r / L_r：視窗的每一列都是均勻停點的平移（engine.md §5.8）。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	if c.units == 0 {
		return nil, ErrUnbound
	}
	if len(strips) != c.reels {
		return nil, fmt.Errorf("%d 條，要 %d 條: %w", len(strips), c.reels, ErrStrips)
	}
	ed := new(big.Rat)
	for _, strip := range strips {
		n := 0
		for _, x := range strip {
			if x == c.symbol {
				n++
			}
		}
		ed.Add(ed, big.NewRat(int64(c.rows*n), int64(len(strip))))
	}
	return ed.Mul(ed, big.NewRat(c.rule.Value, c.units)), nil
}
