package sourcelimit

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
)

// 錯誤。Acquire 的三種拒絕以 errors.Is 比對；同時符合多種時，依序回 ErrPerSource、ErrBlockSources、ErrSources
// （先看這個來源自己，再看它所在的區塊，最後看全站）。未完成握手滿了不拒絕，改成擠掉最舊的那條。
var (
	ErrConfig       = errors.New("每來源上限的設定不合理")
	ErrPerSource    = errors.New("這個來源的連線數已達上限")
	ErrBlockSources = errors.New("這個區塊有連線的來源數已達上限")
	ErrSources      = errors.New("有連線的來源數已達上限")
)

// ConnConfig 是同時連線的上限，全部要是正數，區塊的上限不得大於全站的。建議值與理由見 README。
//
// 區塊是一個人通常整段拿到的位址範圍（IPv4 /24、IPv6 /48，見 block）。全站的兩個上限所有人共用，
// 沒有區塊的上限時，一個拿到整段 IPv6 的人換著 /64 就能把它們占滿；區塊的上限讓一個區塊最多用掉其中一部分。
type ConnConfig struct {
	PerSource    int // 同一個來源同時幾條連線（含還沒完成握手的）
	Pending      int // 全站合計還沒完成握手的連線；滿了擠掉全站最舊的那條
	MaxSources   int // 全站同時有連線的來源數，也就是表的筆數上限
	BlockPending int // 同一個區塊合計還沒完成握手的連線；滿了擠掉這個區塊最舊的那條
	BlockSources int // 同一個區塊裡同時有連線的來源數
}

// ConnStats 是目前的計數與累計的拒絕、擠掉次數，給指標用。
type ConnStats struct {
	Sources int // 有連線的來源數
	Blocks  int // 有連線的區塊數
	Conns   int // 連線數（含被擠掉、還沒釋放的）
	Pending int // 還沒完成握手的連線數（不含被擠掉的）

	RejectedPerSource    uint64
	RejectedBlockSources uint64
	RejectedSources      uint64
	EvictedBlockPending  uint64 // 區塊的未完成握手滿了，擠掉這個區塊最舊的
	EvictedPending       uint64 // 全站的未完成握手滿了，擠掉全站最舊的
}

// Conns 記每個來源、每個區塊同時有幾條連線。可以同時從多個 goroutine 呼叫。
type Conns struct {
	cfg     ConnConfig
	mu      sync.Mutex
	count   map[netip.Prefix]int        // 只有連線數大於零的來源：釋放到零就刪，筆數不超過 MaxSources
	blocks  map[netip.Prefix]*blockConn // 只有有來源的區塊：來源歸零就刪，筆數不超過來源數
	pending list.List                   // 全站還沒完成握手的票，最舊的在前
	st      ConnStats
}

type blockConn struct {
	sources int
	pending list.List // 這個區塊還沒完成握手的票，最舊的在前
}

// NewConns 建立空的計數；有任何一個上限不是正數、或區塊的上限大於全站的，回 ErrConfig。
func NewConns(cfg ConnConfig) (*Conns, error) {
	if cfg.PerSource < 1 || cfg.Pending < 1 || cfg.MaxSources < 1 || cfg.BlockPending < 1 || cfg.BlockSources < 1 ||
		cfg.BlockPending > cfg.Pending || cfg.BlockSources > cfg.MaxSources {
		return nil, fmt.Errorf("%w：%+v", ErrConfig, cfg)
	}
	return &Conns{cfg: cfg, count: map[netip.Prefix]int{}, blocks: map[netip.Prefix]*blockConn{}}, nil
}

// Acquire 替來自 addr 的一條新連線占一個名額，同時占一個「未完成握手」的名額。
// 放行時回傳票：握手完成時呼叫 Established，連線結束時呼叫 Release（一定要呼叫，可以重複）。
// 被拒時回 ErrPerSource、ErrBlockSources 或 ErrSources，並計數。
// 未完成握手滿了（區塊的或全站的）照樣放行，擠掉最舊的那條：它的 Established 回 false。
// 直接用 Acquire 的人要自己關掉被擠掉的連線；Middleware 會替處理者關掉。
func (c *Conns) Acquire(addr netip.Addr) (*Ticket, error) {
	return c.acquire(addr, nil)
}

func (c *Conns) acquire(addr netip.Addr, onEvict func()) (*Ticket, error) {
	t, victim, err := c.admit(addr, onEvict)
	if victim != nil && victim.onEvict != nil {
		victim.onEvict() // 在鎖外：關連線不該卡住別人取得名額
	}
	return t, err
}

func (c *Conns) admit(addr netip.Addr, onEvict func()) (t, victim *Ticket, err error) {
	key := Key(addr)
	blk := block(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.count[key]
	b := c.blocks[blk]
	switch {
	case n >= c.cfg.PerSource:
		c.st.RejectedPerSource++
		return nil, nil, ErrPerSource
	case n == 0 && b != nil && b.sources >= c.cfg.BlockSources:
		c.st.RejectedBlockSources++
		return nil, nil, ErrBlockSources
	case n == 0 && len(c.count) >= c.cfg.MaxSources:
		c.st.RejectedSources++
		return nil, nil, ErrSources
	}
	if b == nil {
		b = &blockConn{}
		c.blocks[blk] = b
	}
	// 一次最多擠一條：擠掉區塊裡的那條時全站也少一條，不會再滿。
	switch {
	case b.pending.Len() >= c.cfg.BlockPending:
		victim = b.pending.Front().Value.(*Ticket)
		c.st.EvictedBlockPending++
	case c.pending.Len() >= c.cfg.Pending:
		victim = c.pending.Front().Value.(*Ticket)
		c.st.EvictedPending++
	}
	if victim != nil {
		c.unqueue(victim)
		victim.state = stateEvicted
	}
	if n == 0 {
		b.sources++
	}
	c.count[key] = n + 1
	c.st.Conns++
	t = &Ticket{c: c, key: key, blk: blk, onEvict: onEvict}
	t.all = c.pending.PushBack(t)
	t.own = b.pending.PushBack(t)
	return t, victim, nil
}

// unqueue 把還沒完成握手的票從全站與區塊的佇列拿掉。呼叫時要持有 c.mu。
func (c *Conns) unqueue(t *Ticket) {
	c.pending.Remove(t.all)
	c.blocks[t.blk].pending.Remove(t.own)
	t.all, t.own = nil, nil
}

// Stats 回傳目前的計數。
func (c *Conns) Stats() ConnStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.st
	s.Sources, s.Blocks, s.Pending = len(c.count), len(c.blocks), c.pending.Len()
	return s
}

type ticketState uint8

const (
	statePending ticketState = iota
	stateEstablished
	stateEvicted // 還沒完成握手就被擠掉：不再算未完成握手，但釋放之前仍占著來源的名額
	stateReleased
)

// Ticket 是一條連線占著的名額。nil 的票可以呼叫任何方法，處理者不必判斷有沒有經過 Middleware。
type Ticket struct {
	c        *Conns
	key, blk netip.Prefix
	onEvict  func()
	state    ticketState   // 以下由 c.mu 保護
	all, own *list.Element // 還沒完成握手時，在全站與區塊佇列裡的位置
}

// Established 在握手完成時呼叫：歸還「未完成握手」的名額，這條連線仍占著來源的名額。只算第一次。
// 回 false 表示這條連線已經被擠掉或釋放，不能當成完成握手，處理者要關掉它；nil 的票回 true（沒有上限）。
func (t *Ticket) Established() bool {
	if t == nil {
		return true
	}
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	switch t.state {
	case statePending:
		t.c.unqueue(t)
		t.state = stateEstablished
		return true
	case stateEstablished:
		return true
	case stateEvicted, stateReleased:
	}
	return false
}

// Release 在連線結束時呼叫：歸還全部名額（還沒完成握手的話兩種都還）；來源的連線歸零時從表中移除，
// 區塊的來源歸零時也移除。只算第一次。
func (t *Ticket) Release() {
	if t == nil {
		return
	}
	c := t.c
	c.mu.Lock()
	defer c.mu.Unlock()
	switch t.state {
	case statePending:
		c.unqueue(t)
	case stateEstablished, stateEvicted:
	case stateReleased:
		return
	}
	t.state = stateReleased
	c.st.Conns--
	if n := c.count[t.key] - 1; n > 0 {
		c.count[t.key] = n
		return
	}
	delete(c.count, t.key)
	b := c.blocks[t.blk]
	if b.sources--; b.sources == 0 { // 區塊裡沒有來源，佇列一定是空的
		delete(c.blocks, t.blk)
	}
}

// Source 是這條連線的來源（Key 的結果），給遊戲自己以來源為鍵的規則用，例如百家樂「同一來源在同一桌最多幾席」。
// nil 的票回零值。
func (t *Ticket) Source() netip.Prefix {
	if t == nil {
		return netip.Prefix{}
	}
	return t.key // 建立後不再改，不必上鎖
}

type ticketKey struct{}

// WithTicket 把票放進 context；Middleware 用它交給後面的處理者。
func WithTicket(ctx context.Context, t *Ticket) context.Context {
	return context.WithValue(ctx, ticketKey{}, t)
}

// FromContext 取出 WithTicket 放的票；沒有時回 nil（nil 的票可以照常呼叫）。
func FromContext(ctx context.Context) *Ticket {
	t, _ := ctx.Value(ticketKey{}).(*Ticket)
	return t
}
