// Package lines 是固定線的判獎機制（docs/spec/engine.md §5.3）：左到右連線，wild 代替一般符號，每條線只付最高的一個組合。
package lines

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// ErrParams 是機制參數不合規（engine.md §4 V8）。
var ErrParams = errors.New("lines 機制的參數不合規")

type params struct {
	MinCount  int    `yaml:"min_count"`
	LinesFile string `yaml:"lines_file"`
}

type linesFile struct {
	Lines [][]int `yaml:"lines"`
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 lines 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "lines" }

// Kind 是判獎機制。
func (Mechanic) Kind() mech.Kind { return mech.Evaluator }

// Compile 檢查參數並綁定這一款。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	var file linesFile
	if err := p.DecodeFile(ps.LinesFile, &file); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrParams, ps.LinesFile, err)
	}
	if ps.MinCount < 2 || ps.MinCount > t.Reels {
		return nil, fmt.Errorf("%w: min_count = %d，要在 2 到 %d", ErrParams, ps.MinCount, t.Reels)
	}
	if err := checkLines(t, file.Lines); err != nil {
		return nil, fmt.Errorf("%w: %s 的 %w", ErrParams, ps.LinesFile, err)
	}
	c := &compiled{
		reels:     t.Reels,
		minCount:  ps.MinCount,
		wild:      t.Wild(),
		pays:      make([][]int64, len(t.Symbols)),
		wildPays:  make([]int64, t.Reels+1),
		cells:     make([][]int, len(file.Lines)),
		canonical: canonical(ps.MinCount, file.Lines),
	}
	for s, row := range t.Pays {
		for n := range ps.MinCount {
			if row[n] != 0 {
				return nil, fmt.Errorf("%w: 賠付表的 %s %d 連有賠付，小於 min_count = %d 的要是 0", ErrParams, t.Symbols[s].ID, n, ps.MinCount)
			}
		}
		c.pays[s] = row
		if t.Symbols[s].Kind == sim.Scatter { // scatter 不參與線判獎
			c.pays[s] = make([]int64, t.Reels+1)
		}
	}
	if c.wild != sim.NoSymbol {
		c.wildPays = c.pays[c.wild]
	}
	for i, line := range file.Lines {
		for reel, row := range line {
			c.cells[i] = append(c.cells[i], reel*t.Rows+row)
		}
	}
	return c, nil
}

var errLine = errors.New("線不合規")

func checkLines(t *sim.Title, lines [][]int) error {
	if len(lines) == 0 {
		return fmt.Errorf("lines 是空的: %w", errLine)
	}
	for i, line := range lines {
		if len(line) != t.Reels {
			return fmt.Errorf("lines[%d] 有 %d 格，要 %d: %w", i, len(line), t.Reels, errLine)
		}
		for reel, row := range line {
			if row < 0 || row >= t.Rows {
				return fmt.Errorf("lines[%d][%d] = %d，要在 0 到 %d: %w", i, reel, row, t.Rows-1, errLine)
			}
		}
		if j := slices.IndexFunc(lines[:i], func(o []int) bool { return slices.Equal(o, line) }); j >= 0 {
			return fmt.Errorf("lines[%d] 與 lines[%d] 相同: %w", i, j, errLine)
		}
	}
	return nil
}

// canonical 是進版本雜湊的標準參數（engine.md §3.6）：每條線以逗號分隔，線與線以 / 分隔。
func canonical(minCount int, lines [][]int) string {
	parts := make([]string, len(lines))
	for i, line := range lines {
		cells := make([]string, len(line))
		for j, row := range line {
			cells[j] = strconv.Itoa(row)
		}
		parts[i] = strings.Join(cells, ",")
	}
	return "min_count=" + strconv.Itoa(minCount) + ";lines=" + strings.Join(parts, "/")
}

// compiled 是綁定某一款的 lines 機制。
type compiled struct {
	reels     int
	minCount  int
	wild      sim.Symbol
	pays      [][]int64 // pays[符號][連線數]；scatter 全為 0
	wildPays  []int64   // wild 的那一列；沒有 wild 時全為 0
	cells     [][]int   // 每條線在每一輪的盤面索引（sim.Spin.Window）
	canonical string
}

// Info 見 mech.Info：每條線押一份線注，不再抽樣。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, Units: int64(len(c.cells)), Judge: Mechanic{}.ID()}
}

// Apply 對每條線判獎，贏分大於 0 的照線的順序輸出。
func (c *compiled) Apply(s *sim.Spin) error {
	window := s.Window()
	for i, cells := range c.cells {
		if symbol, count, pay := c.evaluate(window, cells); pay > 0 {
			s.AddWin(sim.Win{Line: i + 1, Symbol: symbol, Count: count, Multiplier: pay})
		}
	}
	return nil
}

// evaluate 是 engine.md §5.3 的第 1–3 步。
func (c *compiled) evaluate(window []sim.Symbol, cells []int) (symbol sim.Symbol, count int, pay int64) {
	wilds := 0
	for wilds < len(cells) && window[cells[wilds]] == c.wild {
		wilds++
	}
	if wilds == len(cells) {
		return c.wild, wilds, c.wildPays[wilds]
	}
	x, n := window[cells[wilds]], wilds+1
	for n < len(cells) && (window[cells[n]] == x || window[cells[n]] == c.wild) {
		n++
	}
	if n < c.minCount { // 沒有賠付（Compile 檢查過），不用查表
		return x, n, 0
	}
	return c.better(wilds, x, n)
}

// better 是 wild 連線（wilds 連）與符號連線（x 的 n 連）取大；同分記 wild。
func (c *compiled) better(wilds int, x sim.Symbol, n int) (symbol sim.Symbol, count int, pay int64) {
	if w, p := c.wildPays[wilds], c.pays[x][n]; w < p || w == 0 {
		return x, n, p
	}
	return c.wild, wilds, c.wildPays[wilds]
}

// ExpectedReturn 是單一條線的期望贏分（線注）。每條線的期望值相同、各押一份線注，所以就是每單位總押注的期望贏分（engine.md §5.3）。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	sum, cycle := new(big.Int), big.NewInt(1)
	for _, cb := range c.Combos(strips) {
		sum.Add(sum, new(big.Int).Mul(new(big.Int).SetUint64(cb.Ways), big.NewInt(cb.Pay)))
	}
	for _, strip := range strips {
		cycle.Mul(cycle, big.NewInt(int64(len(strip))))
	}
	return new(big.Rat).SetFrac(sum, cycle), nil
}

// Combos 是單一條線的賠付組合表（neon-orchard §7.1），照符號順序、連線數由小到大，只列有賠付的格子。
// 用遞推，不逐一走過符號組合：連線一斷，後面各輪是什麼都不影響，直接乘上輪帶長度。
// 與 Apply 是兩種算法，全窮舉時互相驗證。組合數的總和不超過各輪長度的乘積，V10 的上限（1000 格、6 輪）下不會溢位 uint64。
func (c *compiled) Combos(strips [][]sim.Symbol) []mech.Combo {
	t := tally{c: c, strips: strips, counts: make([][]uint64, len(strips)), ways: make([]uint64, len(c.pays)*(c.reels+1))}
	for reel, strip := range strips {
		t.counts[reel] = make([]uint64, len(c.pays))
		for _, s := range strip {
			t.counts[reel][s]++
		}
	}
	t.leading(0, 1)
	var out []mech.Combo
	for s := range c.pays {
		for n, pay := range c.pays[s] {
			if pay > 0 {
				out = append(out, mech.Combo{Symbol: sim.Symbol(s), Count: n, Pay: pay, Ways: t.ways[s*(c.reels+1)+n]})
			}
		}
	}
	return out
}

// tally 累計組合數；weight 是走到目前為止的組合數。
type tally struct {
	c      *compiled
	strips [][]sim.Symbol
	counts [][]uint64 // counts[輪][符號]
	ways   []uint64   // ways[符號 × (輪數+1) + 連線數]
}

// leading：前 reel 輪都是 wild。
func (t *tally) leading(reel int, weight uint64) {
	if reel == len(t.strips) {
		t.add(t.c.wild, reel, t.c.wildPays[reel], weight)
		return
	}
	for s, n := range t.counts[reel] {
		if n == 0 {
			continue
		}
		if sim.Symbol(s) == t.c.wild {
			t.leading(reel+1, weight*n)
		} else {
			t.run(reel, sim.Symbol(s), reel+1, weight*n)
		}
	}
}

// run：開頭 wilds 個 wild，接著符號 x，前 reel 輪都連著。
func (t *tally) run(wilds int, x sim.Symbol, reel int, weight uint64) {
	symbol, count, pay := t.c.better(wilds, x, reel)
	if reel == len(t.strips) {
		t.add(symbol, count, pay, weight)
		return
	}
	match := t.counts[reel][x]
	if t.c.wild != sim.NoSymbol {
		match += t.counts[reel][t.c.wild]
	}
	if match > 0 {
		t.run(wilds, x, reel+1, weight*match)
	}
	weight *= uint64(len(t.strips[reel])) - match
	for _, rest := range t.strips[reel+1:] {
		weight *= uint64(len(rest))
	}
	t.add(symbol, count, pay, weight)
}

func (t *tally) add(symbol sim.Symbol, count int, pay int64, weight uint64) {
	if pay > 0 {
		t.ways[int(symbol)*(t.c.reels+1)+count] += weight
	}
}
