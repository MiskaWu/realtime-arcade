// Package cascade 是連消掉落加倍數軌的追加流程（docs/spec/engine.md §5.7）：判獎之後中獎的格子消除，同一輪上方的格子往下掉，
// 空位由輪帶接著往上補（停點往前挪）；再判一次，第 k 次掉落後的贏分乘倍數軌第 k 格（超過就用最後一格）。
// 只由停點決定、不另抽亂數；掉落次數有上限，到了就停。
package cascade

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

// 機制的錯誤。
var (
	ErrParams  = errors.New("cascade 機制的參數不合規") // engine.md §4 V8
	ErrStrips  = errors.New("輪帶條數與輪數不符")
	ErrUnbound = errors.New("cascade 還沒綁定判獎機制")
)

// 參數與窮舉的範圍（engine.md §5.7）。
const (
	maxLadder = 16
	maxMul    = 1_000
	maxDrops  = 100
	maxCombos = 1 << 27                    // 窮舉的停點組合數上限，約 1.3 億（5 輪各 30 格是 2,430 萬）
	maxRound  = (1 << 53) / sim.MaxLineBet // 一局的總倍數（線注倍數）上限：乘上線注上限仍在 2^53 內，前端用 number 重算才精確
	flushAt   = 1 << 61                    // 窮舉的 int64 累加到這裡就併進 big.Int；每組最多加 maxRound（< 2^44），不會溢位
)

type params struct {
	Ladder   []int64 `yaml:"ladder"`
	MaxDrops int     `yaml:"max_drops"`
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 cascade 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "cascade" }

// Kind 是追加流程。
func (Mechanic) Kind() mech.Kind { return mech.Feature }

// Compile 檢查參數（engine.md §5.7 的 V8）。要對掉落後的盤面再判獎，所以開獎與算期望值之前要先 Bind。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	switch {
	case len(ps.Ladder) < 1 || len(ps.Ladder) > maxLadder:
		return nil, fmt.Errorf("%w: ladder 有 %d 格，要 1 到 %d 格", ErrParams, len(ps.Ladder), maxLadder)
	case ps.Ladder[0] != 1:
		return nil, fmt.Errorf("%w: ladder 第一格是 %d，要 1（基本局照判獎機制付，不乘倍數）", ErrParams, ps.Ladder[0])
	case slices.ContainsFunc(ps.Ladder, func(v int64) bool { return v < 1 || v > maxMul }):
		return nil, fmt.Errorf("%w: ladder %v 每格要在 1 到 %d", ErrParams, ps.Ladder, maxMul)
	case ps.MaxDrops < 1 || ps.MaxDrops > maxDrops:
		return nil, fmt.Errorf("%w: max_drops = %d，要在 1 到 %d", ErrParams, ps.MaxDrops, maxDrops)
	}
	steps := make([]string, len(ps.Ladder))
	for i, v := range ps.Ladder {
		steps[i] = strconv.FormatInt(v, 10)
	}
	return &compiled{
		reels: t.Reels, rows: t.Rows, ladder: slices.Clone(ps.Ladder), maxDrops: ps.MaxDrops,
		canonical: "ladder=" + strings.Join(steps, ",") + ";max_drops=" + strconv.Itoa(ps.MaxDrops),
	}, nil
}

// compiled 是綁定某一款的連消。
type compiled struct {
	reels, rows int
	ladder      []int64
	maxDrops    int
	judge       mech.Judge // Bind 之後才有
	units       int64      // 判獎機制的 units；Bind 之後才有
	canonical   string
}

// Info 見 mech.Info：不另抽亂數，不用 scatter。
func (c *compiled) Info() mech.Info { return mech.Info{Canonical: c.canonical} }

// Bind 接上判獎機制：它要能對任意盤面判獎並指出中獎格子（mech.Judge，V8）；期望值的分母要它的 units。
func (c *compiled) Bind(evaluator mech.Compiled) error {
	info := evaluator.Info()
	j, ok := evaluator.(mech.Judge)
	if !ok {
		return fmt.Errorf("%w: 判獎機制 %q 指不出中獎的格子，接不上連消", ErrParams, info.Judge)
	}
	if info.Units < 1 {
		return fmt.Errorf("%w: 判獎機制沒有 units", ErrParams)
	}
	c.judge, c.units = j, info.Units
	return nil
}

// mul 是第 k 次掉落後的倍數（k 從 1 起；超過倍數軌就用最後一格）。
func (c *compiled) mul(k int) int64 { return c.ladder[min(k, len(c.ladder)-1)] }

// Apply 照 engine.md §5.7 的步驟，接在判獎機制之後：基本局的贏分判獎機制已經付了，這裡只再判一次來找中獎格子；
// 每次掉落記一個子局：掉落後每輪最上面那格在輪帶上的位置、盤面、乘上倍數的贏分。
func (c *compiled) Apply(s *sim.Spin) error {
	if c.judge == nil {
		return ErrUnbound
	}
	r := c.newRun()
	copy(r.window, s.Window())
	copy(r.top, s.Stops())
	strips := s.Strips()
	for k, win := 1, c.judgeBoard(r); k <= c.maxDrops && win > 0; k++ {
		c.fall(strips, r)
		win = c.judgeBoard(r)
		var wins []sim.Win
		for _, w := range r.wins {
			w.Multiplier *= c.mul(k)
			wins = append(wins, w)
		}
		s.AddSub(sim.Sub{Stops: slices.Clone(r.top), Window: slices.Clone(r.window), Wins: wins})
	}
	return nil
}

// run 是一局連消的工作區；開獎與窮舉走同一段流程（judgeBoard、fall），窮舉重複使用同一份、不配置記憶體。
type run struct {
	window []sim.Symbol
	top    []int
	hit    []bool
	wins   []sim.Win
	keep   []sim.Symbol
}

func (c *compiled) newRun() *run {
	n := c.reels * c.rows
	return &run{window: make([]sim.Symbol, n), top: make([]int, c.reels), hit: make([]bool, n), keep: make([]sim.Symbol, 0, c.rows)}
}

// judgeBoard 判目前的盤面、記下中獎格子，回傳贏分總和（線注倍數，還沒乘倍數）。
func (c *compiled) judgeBoard(r *run) int64 {
	clear(r.hit)
	r.wins = c.judge.Judge(r.window, r.hit, r.wins[:0])
	var sum int64
	for _, w := range r.wins {
		sum += w.Multiplier
	}
	return sum
}

// fall 消除中獎的格子，同一輪上方的往下掉，空位由輪帶接著往上補（engine.md §5.7 第 3 步）：
// 消掉 g 格的那一輪，最上面那格的位置往前挪 g（取餘數），新的 g 格是輪帶上從那裡起的連續 g 格，放在最上面。
func (c *compiled) fall(strips [][]sim.Symbol, r *run) {
	for reel, strip := range strips {
		col := r.window[reel*c.rows : (reel+1)*c.rows]
		hit := r.hit[reel*c.rows : (reel+1)*c.rows]
		keep := r.keep[:0]
		for i, x := range col {
			if !hit[i] {
				keep = append(keep, x)
			}
		}
		gone := c.rows - len(keep)
		if gone == 0 {
			continue
		}
		n := len(strip) // ≥ rows ≥ gone（V10）
		r.top[reel] = (r.top[reel] - gone + n) % n
		for j := range gone {
			col[j] = strip[(r.top[reel]+j)%n]
		}
		copy(col[gone:], keep)
	}
}

// Census 是窮舉全部停點組合的統計（engine.md §5.7；理論期望值與數學報告用）。贏分都是線注的倍數。
// 基本局的贏分屬於判獎機制（它的期望值、最大值由它自己算），這裡只有連消多付的部分。
type Census struct {
	Combos   int64    // 停點組合數
	Hits     int64    // 基本局有中獎的組合數（有中獎才會掉落）
	Extra    *big.Int // 掉落後的贏分總和，已乘倍數
	Drops    []int64  // Drops[k] 是剛好掉落 k 次的組合數，到出現過的最多次為止
	AtCap    int64    // 掉到上限才停的組合數：上限那一次的盤面仍有中獎，沒有再消除
	MaxTotal int64    // 掉落後還有贏分的組合裡，單一組合最大的總贏分（基本局加掉落後）；沒有時是 0
}

// Census 窮舉全部停點組合（engine.md §5.7 的期望值）。判獎機制的 Anchor 是 m 時，有沒有中獎、前 m 輪哪些格子消除，
// 每一次都只由前 m 輪決定，所以掉落幾次、每次掉落後的盤面有沒有贏分，都只看前 m 輪的停點：每一組前 m 輪先試開一次
// （後面幾輪放在停點 0）；第 1 次掉落後的盤面沒有贏分的（沒中、或掉 1 次就停而且沒到上限），後面幾輪不論怎麼停都一樣，整批計數；
// 其餘的才逐一走過後面幾輪算贏分。
// 組合數超過窮舉上限、或掉落後有贏分的組合總贏分超過一局上限，都是參數不合規（V8）。
func (c *compiled) Census(strips [][]sim.Symbol) (Census, error) {
	if c.judge == nil {
		return Census{}, ErrUnbound
	}
	if len(strips) != c.reels {
		return Census{}, fmt.Errorf("%w: %d 條，要 %d", ErrStrips, len(strips), c.reels)
	}
	m := min(max(c.judge.Anchor(), 1), c.reels)
	combos, suffix := int64(1), int64(1)
	tracks := make([][]sim.Symbol, c.reels) // 每條輪帶接上自己的開頭 rows−1 格，停點起的視窗就是連續的一段
	for reel, strip := range strips {
		if len(strip) < c.rows || combos > maxCombos/int64(len(strip)) {
			return Census{}, fmt.Errorf("%w: 停點組合超過窮舉上限 %d 組（或第 %d 輪短於 %d 列）", ErrParams, maxCombos, reel+1, c.rows)
		}
		combos *= int64(len(strip))
		if reel >= m {
			suffix *= int64(len(strip))
		}
		tracks[reel] = slices.Concat(strip, strip[:c.rows-1])
	}
	out := Census{Combos: combos, Extra: new(big.Int), Drops: make([]int64, c.maxDrops+1)}
	var extra int64
	r := c.newRun()
	stops := make([]int, c.reels)
	for {
		_, _, drops, capped := c.play(strips, tracks, r, stops)
		out.Drops[drops] += suffix
		if drops > 0 {
			out.Hits += suffix
		}
		if capped {
			out.AtCap += suffix
		}
		for drops >= 2 || capped { // 第 1 次掉落後的盤面有贏分
			base, total, _, _ := c.play(strips, tracks, r, stops)
			if total > maxRound {
				return Census{}, fmt.Errorf("%w: 停點 %v 一局贏 %d 倍線注以上，超過上限 %d（乘線注上限 %d 要在 2^53 內）", ErrParams, stops, total, maxRound, sim.MaxLineBet)
			}
			out.MaxTotal = max(out.MaxTotal, total)
			if extra += total - base; extra >= flushAt {
				out.Extra.Add(out.Extra, big.NewInt(extra))
				extra = 0
			}
			if !next(stops[m:], strips[m:]) {
				break
			}
		}
		if !next(stops[:m], strips[:m]) {
			break
		}
	}
	out.Extra.Add(out.Extra, big.NewInt(extra))
	last := len(out.Drops) - 1
	for out.Drops[last] == 0 {
		last--
	}
	out.Drops = out.Drops[:last+1]
	return out, nil
}

// play 從 stops 開一局連消到停（與 Apply 同一段流程），回傳基本局贏分、總贏分、掉落次數、是否到上限才停。
// 總贏分超過一局上限就停在上限之上（呼叫端當成不合規）：每盤的贏分 × 倍數在 int64 內（ways 的溢位論證 × maxMul），相加不會溢位。
func (c *compiled) play(strips, tracks [][]sim.Symbol, r *run, stops []int) (base, total int64, drops int, capped bool) {
	for reel, stop := range stops {
		copy(r.window[reel*c.rows:(reel+1)*c.rows], tracks[reel][stop:])
	}
	copy(r.top, stops)
	base = c.judgeBoard(r)
	total = base
	for win := base; drops < c.maxDrops && win > 0; {
		drops++
		c.fall(strips, r)
		win = c.judgeBoard(r) * c.mul(drops)
		total = min(total+win, maxRound+1)
		capped = win > 0 && drops == c.maxDrops
	}
	return base, total, drops, capped
}

// next 把停點當成里程表進一格（最後一輪最快）；全部走完時回傳 false。
func next(stops []int, strips [][]sim.Symbol) bool {
	for reel := len(stops) - 1; reel >= 0; reel-- {
		if stops[reel]++; stops[reel] < len(strips[reel]) {
			return true
		}
		stops[reel] = 0
	}
	return false
}

// ExpectedReturn 是掉落後的贏分對每單位總押注的期望值：窮舉的總和 ÷（組合數 × units）。
// 基本局的部分屬於判獎機制的期望值，不在這裡；兩者加起來是整局的 RTP（V12）。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	cs, err := c.Census(strips)
	if err != nil {
		return nil, err
	}
	return new(big.Rat).SetFrac(cs.Extra, big.NewInt(cs.Combos*c.units)), nil
}
