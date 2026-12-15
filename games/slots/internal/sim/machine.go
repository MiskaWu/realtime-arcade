package sim

import (
	"errors"
	"fmt"
	"slices"
)

// 一局計算的錯誤。
var (
	ErrMachine = errors.New("款式模型不完整")
	ErrLineBet = errors.New("線注超出範圍")
)

// Step 是一局裡可替換的一步：判獎或追加流程（engine.md §5）。
// Apply 讀目前的盤面，追加這個機制產生的贏分；需要更多亂數時經 Spin.Draw 依序抽取。實作不得保存狀態。
type Step interface {
	Apply(s *Spin) error
}

// Win 是一筆贏分。
type Win struct {
	Line       int // 線號，1 起；不是線贏分時為 0
	Symbol     Symbol
	Count      int
	Multiplier int64 // 線注倍數
	Amount     int64 // 倍數 × 線注；由 Machine.Spin 填
}

// Sub 是追加流程在同一局裡多轉的一轉：免費遊戲有停點、盤面與贏分（engine.md §5.5 第 3 步），贏分的倍數已乘上追加流程的倍數；
// 鎖定重轉只有這一轉結束時每格的面額（engine.md §5.6 第 3 步、§11 第 2 項）。沒有的欄位是 nil。
type Sub struct {
	Stops  []int
	Window []Symbol
	Wins   []Win
	Values []int64 // 每格的面額（線注倍數），與盤面對齊、空格 0
}

// Result 是一局的結果。
type Result struct {
	Stops     []int    // 每輪的停點
	Window    []Symbol // 停輪當下的盤面：第 1 輪由上到下，再第 2 輪…
	Wins      []Win    // 基本局的贏分（含追加流程在基本局盤面上付的，例如 scatter）
	Values    []int64  // 基本局每格的面額（線注倍數），與盤面對齊、空格 0；沒有追加流程記面額時是 nil（engine.md §11 第 1 項）
	Subs      []Sub    // 子局，照轉次；沒有時是空的
	Collected int      // 存入格數：追加流程記下要存進跨局收集條的格數（engine.md §5.8、§13 第 1 項）；沒有收集條的款式永遠是 0
	LineBet   int64
	TotalBet  int64
	TotalWin  int64
	Draws     int // 用掉的抽樣次數
}

// Config 是建立 Machine 的資料；由 internal/engine 驗證過後填。
type Config struct {
	Title   *Title
	Version string
	Hash    [32]byte
	Strips  [][]Symbol
	Units   int64 // 總押注是線注的幾倍（lines 機制就是線數）
	Steps   []Step
}

// Machine 是一款老虎機的一個 RTP 版本，可以開獎。建立後不可變，可以同時給多個 goroutine 用。
type Machine struct {
	cfg    Config
	tracks [][]Symbol // 每條輪帶接上自己的開頭 Rows−1 格，視窗就是連續的一段
}

// NewMachine 檢查資料齊全並建立 Machine。
func NewMachine(c Config) (*Machine, error) {
	t := c.Title
	if t == nil || t.Reels < 1 || t.Rows < 1 || c.Units < 1 {
		return nil, fmt.Errorf("款式、盤面大小與單位數都要有: %w", ErrMachine)
	}
	if len(c.Strips) != t.Reels || len(t.Pays) != len(t.Symbols) {
		return nil, fmt.Errorf("輪帶 %d 條（要 %d）、賠付表 %d 列（要 %d）: %w", len(c.Strips), t.Reels, len(t.Pays), len(t.Symbols), ErrMachine)
	}
	for i, row := range t.Pays {
		if len(row) != t.Reels+1 {
			return nil, fmt.Errorf("賠付表第 %d 列有 %d 格，要 %d: %w", i, len(row), t.Reels+1, ErrMachine)
		}
	}
	m := &Machine{cfg: c, tracks: make([][]Symbol, t.Reels)}
	for reel, strip := range c.Strips {
		if len(strip) < t.Rows {
			return nil, fmt.Errorf("第 %d 輪只有 %d 格，短於 %d 列: %w", reel+1, len(strip), t.Rows, ErrMachine)
		}
		for _, s := range strip {
			if int(s) >= len(t.Symbols) {
				return nil, fmt.Errorf("第 %d 輪有未宣告的符號 %d: %w", reel+1, s, ErrMachine)
			}
		}
		m.tracks[reel] = slices.Concat(strip, strip[:t.Rows-1])
	}
	return m, nil
}

// Title 是這一款的規則。
func (m *Machine) Title() *Title { return m.cfg.Title }

// Version 是版本 id。
func (m *Machine) Version() string { return m.cfg.Version }

// Hash 是版本雜湊（engine.md §3.6）。
func (m *Machine) Hash() [32]byte { return m.cfg.Hash }

// Units 是總押注對線注的倍數。
func (m *Machine) Units() int64 { return m.cfg.Units }

// Strips 是每一輪的輪帶。呼叫端不得修改。
func (m *Machine) Strips() [][]Symbol { return m.cfg.Strips }

// Steps 是這一版照資料順序的機制（結算要找出跨局收集條的規則，engine.md §5.8）。呼叫端不得修改。
func (m *Machine) Steps() []Step { return m.cfg.Steps }

// Spin 開一局（engine.md §6）：依序抽停點、組盤面、套用機制、彙總。出錯時不產生結果。
func (m *Machine) Spin(src Source, lineBet int64) (Result, error) {
	if lineBet < 1 || lineBet > MaxLineBet {
		return Result{}, fmt.Errorf("線注 %d 不在 1 到 %d: %w", lineBet, MaxLineBet, ErrLineBet)
	}
	s := m.NewSpin(src)
	for reel, strip := range m.cfg.Strips {
		stop, err := s.Draw(uint64(len(strip)))
		if err != nil {
			return Result{}, fmt.Errorf("抽第 %d 輪的停點: %w", reel+1, err)
		}
		s.SetStop(reel, int(stop))
	}
	// 先留下停輪當下的樣子：追加流程可能用同一個工作區算子局。
	r := Result{Stops: slices.Clone(s.stops), Window: slices.Clone(s.window), LineBet: lineBet, TotalBet: m.cfg.Units * lineBet}
	multiplier, err := s.Evaluate()
	if err != nil {
		return Result{}, err
	}
	r.Wins, r.Values, r.Subs, r.Draws, r.TotalWin = s.wins, s.values, s.subs, s.drawer.Used(), multiplier*lineBet
	r.Collected = s.collected
	fillAmounts(r.Wins, lineBet)
	for i := range r.Subs {
		fillAmounts(r.Subs[i].Wins, lineBet)
	}
	return r, nil
}

func fillAmounts(wins []Win, lineBet int64) {
	for i := range wins {
		wins[i].Amount = wins[i].Multiplier * lineBet
	}
}

// NewSpin 建立一局的工作區。窮舉時以 SetStop 與 Evaluate 反覆使用，走的就是 Machine.Spin 的同一條路；不抽樣時 src 可以是 nil。
func (m *Machine) NewSpin(src Source) *Spin {
	t := m.cfg.Title
	return &Spin{m: m, drawer: NewDrawer(src), stops: make([]int, t.Reels), window: make([]Symbol, t.Reels*t.Rows)}
}

// Spin 是計算中的一局。
type Spin struct {
	m         *Machine
	drawer    Drawer
	stops     []int
	window    []Symbol
	wins      []Win
	values    []int64
	subs      []Sub
	collected int
}

// Title 是這一款的規則。
func (s *Spin) Title() *Title { return s.m.cfg.Title }

// Window 是目前的盤面，索引 = 輪 × 列數 + 列。機制不得修改。
func (s *Spin) Window() []Symbol { return s.window }

// At 是第 reel 輪（0 起）第 row 列（0 = 上）的符號。
func (s *Spin) At(reel, row int) Symbol { return s.window[reel*s.m.cfg.Title.Rows+row] }

// Wins 是到目前為止的贏分。
func (s *Spin) Wins() []Win { return s.wins }

// Draw 從這一局的亂數序列抽一個 0 … n−1 的整數。
func (s *Spin) Draw(n uint64) (uint64, error) { return s.drawer.Draw(n) }

// AddWin 追加一筆贏分。
func (s *Spin) AddWin(w Win) { s.wins = append(s.wins, w) }

// Values 是基本局每格的面額；沒有記時是 nil。
func (s *Spin) Values() []int64 { return s.values }

// SetValues 記下基本局每格的面額（線注倍數，與盤面對齊）；會複製一份。面額本身不算贏分，要付的由機制另外 AddWin。
func (s *Spin) SetValues(v []int64) { s.values = slices.Clone(v) }

// Collected 是到目前為止記下的存入格數。
func (s *Spin) Collected() int { return s.collected }

// SetCollected 記下這一局要存進跨局收集條的格數（engine.md §5.8）；它本身不算贏分，收集條由結算保存。
func (s *Spin) SetCollected(n int) { s.collected = n }

// Subs 是到目前為止的子局。
func (s *Spin) Subs() []Sub { return s.subs }

// AddSub 追加一轉子局；它的贏分算進總贏分。
func (s *Spin) AddSub(sub Sub) { s.subs = append(s.subs, sub) }

// Stops 是目前每一輪的停點。機制不得修改。
func (s *Spin) Stops() []int { return s.stops }

// Strips 是這一版的輪帶（連消沿輪帶往上補位，engine.md §5.7）。機制不得修改。
func (s *Spin) Strips() [][]Symbol { return s.m.cfg.Strips }

// SetStop 把第 reel 輪停在 stop，更新那一輪的盤面。
func (s *Spin) SetStop(reel, stop int) {
	rows := s.m.cfg.Title.Rows
	s.stops[reel] = stop
	copy(s.window[reel*rows:(reel+1)*rows], s.m.tracks[reel][stop:])
}

// Evaluate 對目前的盤面依序套用全部機制，回傳總倍數（含子局）。先前的贏分與子局會清掉。
func (s *Spin) Evaluate() (int64, error) {
	s.wins, s.values, s.subs, s.collected = s.wins[:0], nil, nil, 0
	for _, step := range s.m.cfg.Steps {
		if err := step.Apply(s); err != nil {
			return 0, fmt.Errorf("套用機制: %w", err)
		}
	}
	var total int64
	for i := range s.wins {
		total += s.wins[i].Multiplier
	}
	for i := range s.subs {
		for j := range s.subs[i].Wins {
			total += s.subs[i].Wins[j].Multiplier
		}
	}
	return total, nil
}
