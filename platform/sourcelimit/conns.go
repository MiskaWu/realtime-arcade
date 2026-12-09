package sourcelimit

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
)

// 錯誤。Acquire 的三種拒絕以 errors.Is 比對；同時符合多種時，依序回 ErrPerSource、ErrSources、ErrPending
// （先看這個來源自己，再看表，最後看全部來源合計的未完成握手）。
var (
	ErrConfig    = errors.New("每來源上限的設定不合理")
	ErrPerSource = errors.New("這個來源的連線數已達上限")
	ErrSources   = errors.New("有連線的來源數已達上限")
	ErrPending   = errors.New("未完成握手的連線已達上限")
)

// ConnConfig 是同時連線的三個上限，全部要是正數。建議值與理由見 README。
type ConnConfig struct {
	PerSource  int // 同一個來源同時幾條連線（含還沒完成握手的）
	Pending    int // 全部來源合計，還沒完成握手的連線
	MaxSources int // 同時有連線的來源數，也就是表的筆數上限
}

// ConnStats 是目前的計數與累計的拒絕次數，給指標用。
type ConnStats struct {
	Sources int // 有連線的來源數
	Conns   int // 連線數
	Pending int // 還沒完成握手的連線數

	RejectedPerSource uint64
	RejectedSources   uint64
	RejectedPending   uint64
}

// Conns 記每個來源同時有幾條連線。可以同時從多個 goroutine 呼叫。
type Conns struct {
	cfg   ConnConfig
	mu    sync.Mutex
	count map[netip.Prefix]int // 只有連線數大於零的來源：釋放到零就刪，筆數不超過 MaxSources
	st    ConnStats
}

// NewConns 建立空的計數；有任何一個上限不是正數回 ErrConfig。
func NewConns(cfg ConnConfig) (*Conns, error) {
	if cfg.PerSource < 1 || cfg.Pending < 1 || cfg.MaxSources < 1 {
		return nil, fmt.Errorf("%w：%+v", ErrConfig, cfg)
	}
	return &Conns{cfg: cfg, count: map[netip.Prefix]int{}}, nil
}

// Acquire 替來自 addr 的一條新連線占一個名額，同時占一個「未完成握手」的名額。
// 放行時回傳票：握手完成時呼叫 Established，連線結束時呼叫 Release（一定要呼叫，可以重複）。
// 被拒時回 ErrPerSource、ErrSources 或 ErrPending，並計數。
func (c *Conns) Acquire(addr netip.Addr) (*Ticket, error) {
	key := Key(addr)
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.count[key]
	switch {
	case n >= c.cfg.PerSource:
		c.st.RejectedPerSource++
		return nil, ErrPerSource
	case n == 0 && len(c.count) >= c.cfg.MaxSources:
		c.st.RejectedSources++
		return nil, ErrSources
	case c.st.Pending >= c.cfg.Pending:
		c.st.RejectedPending++
		return nil, ErrPending
	}
	c.count[key] = n + 1
	c.st.Conns++
	c.st.Pending++
	return &Ticket{c: c, key: key}, nil
}

// Stats 回傳目前的計數。
func (c *Conns) Stats() ConnStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.st
	s.Sources = len(c.count)
	return s
}

type ticketState uint8

const (
	statePending ticketState = iota
	stateEstablished
	stateReleased
)

// Ticket 是一條連線占著的名額。nil 的票可以呼叫任何方法（什麼都不做），處理者不必判斷有沒有經過 Middleware。
type Ticket struct {
	c     *Conns
	key   netip.Prefix
	state ticketState // 由 c.mu 保護
}

// Established 在握手完成時呼叫：歸還「未完成握手」的名額，這條連線仍占著來源的名額。只算第一次；釋放之後呼叫沒有效果。
func (t *Ticket) Established() {
	if t == nil {
		return
	}
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	if t.state == statePending {
		t.state = stateEstablished
		t.c.st.Pending--
	}
}

// Release 在連線結束時呼叫：歸還全部名額（還沒完成握手的話兩種都還）；來源的連線歸零時從表中移除。只算第一次。
func (t *Ticket) Release() {
	if t == nil {
		return
	}
	c := t.c
	c.mu.Lock()
	defer c.mu.Unlock()
	switch t.state {
	case statePending:
		c.st.Pending--
	case stateEstablished:
	case stateReleased:
		return
	}
	t.state = stateReleased
	c.st.Conns--
	if n := c.count[t.key] - 1; n > 0 {
		c.count[t.key] = n
	} else {
		delete(c.count, t.key)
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
