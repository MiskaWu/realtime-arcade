package sourcelimit

import (
	"container/heap"
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
)

// 錯誤，以 errors.Is 比對。Acquire 的四種拒絕同時符合多種時，依序回 ErrPerSource、ErrBlockSources、ErrSources、ErrConns
// （先看這個來源自己，再看它所在的區塊，再看全站的來源數，最後看連線總數）。未完成握手滿了不拒絕，改成擠掉一條。
// Established 回 ErrBlockSources、ErrSources（握手完成時才算進來源數，這時滿了）、ErrEvicted 或 ErrReleased。
var (
	ErrConfig       = errors.New("每來源上限的設定不合理")
	ErrPerSource    = errors.New("這個來源的連線數已達上限")
	ErrBlockSources = errors.New("這個區塊完成握手的來源數已達上限")
	ErrSources      = errors.New("完成握手的來源數已達上限")
	ErrConns        = errors.New("連線總數已達上限")
	ErrEvicted      = errors.New("這條連線還沒完成握手就被擠掉了")
	ErrReleased     = errors.New("這條連線已經釋放")
)

// ConnConfig 是同時連線的上限，全部要是正數，區塊的上限不得大於全站的。建議值與理由見 README。
//
// 區塊是一個人通常整段拿到的位址範圍（IPv4 /24、IPv6 /48，見 block）。全站的上限所有人共用，
// 沒有區塊的上限時，一個拿到整段 IPv6 的人換著 /64 就能把它們占滿；區塊的上限讓一個區塊最多用掉其中一部分。
//
// 來源數只算完成握手的連線（握手要驗 token），還沒完成握手的連線只占 Pending 與 BlockPending，
// 所以不送 Hello 的連線再多也占不到來源數，只會互相擠掉。
// 連線總數的上界是 Pending + MaxSources × PerSource：完成握手的最多 MaxSources × PerSource 條、未完成握手的最多 Pending 條，
// 多出來的只會是被擠掉或被拒、還沒釋放的連線；到了上界就拒絕新連線（ErrConns），表與記憶體因此有上界。
type ConnConfig struct {
	PerSource    int // 同一個來源同時幾條連線（含還沒完成握手、被擠掉或被拒還沒釋放的）
	Pending      int // 全站合計還沒完成握手的連線；滿了擠掉未完成握手最多的區塊裡最舊的那條
	MaxSources   int // 全站同時有完成握手的連線的來源數
	BlockPending int // 同一個區塊合計還沒完成握手的連線；滿了擠掉這個區塊最舊的那條
	BlockSources int // 同一個區塊裡同時有完成握手的連線的來源數
}

// ConnStats 是目前的計數與累計的拒絕、擠掉次數，給指標用。
type ConnStats struct {
	Sources int // 有完成握手的連線的來源數
	Blocks  int // 有連線的區塊數（含只有未完成握手的）
	Conns   int // 連線數（含被擠掉或被拒、還沒釋放的）
	Pending int // 還沒完成握手的連線數（不含被擠掉的）

	RejectedPerSource    uint64
	RejectedBlockSources uint64 // 含握手完成時被拒的
	RejectedSources      uint64 // 含握手完成時被拒的
	RejectedConns        uint64
	EvictedBlockPending  uint64 // 區塊的未完成握手滿了，擠掉這個區塊最舊的
	EvictedPending       uint64 // 全站的未完成握手滿了，擠掉未完成握手最多的區塊裡最舊的
}

// Conns 記每個來源、每個區塊同時有幾條連線。可以同時從多個 goroutine 呼叫。
type Conns struct {
	cfg    ConnConfig
	limit  int // 連線總數的上界
	mu     sync.Mutex
	srcs   map[netip.Prefix]source     // 只有有連線的來源：釋放到零就刪，筆數不超過連線數
	blocks map[netip.Prefix]*blockConn // 只有有連線的區塊：釋放到零就刪，筆數不超過連線數
	busy   blockHeap                   // 有未完成握手的區塊
	seq    uint64                      // 取得的先後
	st     ConnStats
}

type source struct {
	conns int // 連線數
	est   int // 完成握手的連線數；大於零才算進來源數
}

type blockConn struct {
	conns   int       // 連線數
	sources int       // 有完成握手的連線的來源數
	pending list.List // 還沒完成握手的票，最舊的在前
	at      int       // 在 busy 裡的位置；沒有未完成握手時是 -1
}

// blockHeap 是有未完成握手的區塊：未完成握手多的在頂端，一樣多時最舊那條較舊的在頂端。給 container/heap 用。
type blockHeap []*blockConn

func (h blockHeap) Len() int { return len(h) }

func (h blockHeap) Less(i, j int) bool {
	if a, b := h[i].pending.Len(), h[j].pending.Len(); a != b {
		return a > b
	}
	return h[i].oldest().seq < h[j].oldest().seq
}

func (h blockHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].at, h[j].at = i, j
}

func (h *blockHeap) Push(x any) {
	b := x.(*blockConn) //nolint:forcetypeassert // 只有 requeue 會放，一定是 *blockConn
	b.at = len(*h)
	*h = append(*h, b)
}

func (h *blockHeap) Pop() any {
	old := *h
	b := old[len(old)-1]
	old[len(old)-1] = nil
	b.at = -1
	*h = old[:len(old)-1]
	return b
}

func (b *blockConn) oldest() *Ticket {
	return b.pending.Front().Value.(*Ticket) //nolint:forcetypeassert // 佇列裡只放 *Ticket
}

// NewConns 建立空的計數；有任何一個上限不是正數、或區塊的上限大於全站的，回 ErrConfig。
func NewConns(cfg ConnConfig) (*Conns, error) {
	if cfg.PerSource < 1 || cfg.Pending < 1 || cfg.MaxSources < 1 || cfg.BlockPending < 1 || cfg.BlockSources < 1 ||
		cfg.BlockPending > cfg.Pending || cfg.BlockSources > cfg.MaxSources {
		return nil, fmt.Errorf("%w：%+v", ErrConfig, cfg)
	}
	return &Conns{
		cfg: cfg, limit: cfg.Pending + cfg.MaxSources*cfg.PerSource,
		srcs: map[netip.Prefix]source{}, blocks: map[netip.Prefix]*blockConn{},
	}, nil
}

// Acquire 替來自 addr 的一條新連線占一個名額，同時占一個「未完成握手」的名額；這時還不算進來源數。
// 放行時回傳票：握手完成時呼叫 Established，連線結束時呼叫 Release（一定要呼叫，可以重複）。
// 被拒時回 ErrPerSource、ErrBlockSources、ErrSources 或 ErrConns，並計數；來源數已經滿了的話這裡就先拒絕，不等握手完成。
// 未完成握手滿了（區塊的或全站的）照樣放行，擠掉一條：它的 Established 回 ErrEvicted。
// 直接用 Acquire 的人要自己關掉被擠掉、或握手完成時被拒的連線；Middleware 會替處理者關掉。
func (c *Conns) Acquire(addr netip.Addr) (*Ticket, error) {
	return c.acquire(addr, nil)
}

// acquire 是 Acquire 加上關線的方式：這條連線被擠掉、或握手完成時被拒，就在鎖外呼叫 onClose。
func (c *Conns) acquire(addr netip.Addr, onClose func()) (*Ticket, error) {
	t, victim, err := c.admit(addr, onClose)
	if victim != nil && victim.onClose != nil {
		victim.onClose() // 在鎖外：關連線不該卡住別人取得名額
	}
	return t, err
}

func (c *Conns) admit(addr netip.Addr, onClose func()) (t, victim *Ticket, err error) {
	key := Key(addr)
	blk := block(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.srcs[key]
	b := c.blocks[blk]
	if s.conns >= c.cfg.PerSource {
		c.st.RejectedPerSource++
		return nil, nil, ErrPerSource
	}
	if err := c.full(s, b); err != nil {
		return nil, nil, err
	}
	if c.st.Conns >= c.limit {
		c.st.RejectedConns++
		return nil, nil, ErrConns
	}
	if b == nil {
		b = &blockConn{at: -1}
		c.blocks[blk] = b
	}
	// 一次最多擠一條：擠掉區塊裡的那條時全站也少一條，不會再滿。
	switch {
	case b.pending.Len() >= c.cfg.BlockPending:
		victim = b.oldest()
		c.st.EvictedBlockPending++
	case c.st.Pending >= c.cfg.Pending:
		victim = c.busy[0].oldest()
		c.st.EvictedPending++
	}
	if victim != nil {
		c.unqueue(victim)
		victim.state = stateEvicted
	}
	s.conns++
	c.srcs[key] = s
	b.conns++
	c.st.Conns++
	c.seq++
	t = &Ticket{c: c, key: key, blk: blk, b: b, onClose: onClose, seq: c.seq}
	t.own = b.pending.PushBack(t)
	c.st.Pending++
	c.requeue(b)
	return t, victim, nil
}

// full 回傳這個來源還沒算進來源數、而它的區塊或全站的來源數已滿時的拒絕，並計數。呼叫時要持有 c.mu。
func (c *Conns) full(s source, b *blockConn) error {
	switch {
	case s.est > 0:
		return nil
	case b != nil && b.sources >= c.cfg.BlockSources:
		c.st.RejectedBlockSources++
		return ErrBlockSources
	case c.st.Sources >= c.cfg.MaxSources:
		c.st.RejectedSources++
		return ErrSources
	}
	return nil
}

// unqueue 把還沒完成握手的票從區塊的佇列拿掉。呼叫時要持有 c.mu。
func (c *Conns) unqueue(t *Ticket) {
	t.b.pending.Remove(t.own)
	t.own = nil
	c.st.Pending--
	c.requeue(t.b)
}

// requeue 在區塊的未完成握手變動之後更新它在 busy 裡的位置。呼叫時要持有 c.mu。
func (c *Conns) requeue(b *blockConn) {
	switch {
	case b.pending.Len() > 0 && b.at >= 0:
		heap.Fix(&c.busy, b.at)
	case b.pending.Len() > 0:
		heap.Push(&c.busy, b)
	case b.at >= 0:
		heap.Remove(&c.busy, b.at)
	}
}

// Stats 回傳目前的計數。
func (c *Conns) Stats() ConnStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.st
	s.Blocks = len(c.blocks)
	return s
}

type ticketState uint8

const (
	statePending ticketState = iota
	stateEstablished
	stateEvicted  // 還沒完成握手就被擠掉：不再算未完成握手，但釋放之前仍占著來源的名額與連線總數
	stateRejected // 握手完成時來源數已滿：同上
	stateReleased
)

// Ticket 是一條連線占著的名額。nil 的票可以呼叫任何方法，處理者不必判斷有沒有經過 Middleware。
type Ticket struct {
	c        *Conns
	key, blk netip.Prefix
	b        *blockConn
	onClose  func()
	seq      uint64        // 取得的先後，擠掉時比新舊
	state    ticketState   // 以下由 c.mu 保護
	err      error         // 握手完成時被拒的原因
	own      *list.Element // 還沒完成握手時，在區塊佇列裡的位置
}

// Established 在握手完成時呼叫：歸還「未完成握手」的名額，並把這個來源算進區塊與全站的來源數。
// 這時區塊或全站的來源數已滿，就拒絕這條，回 ErrBlockSources 或 ErrSources（Middleware 會關掉它）；
// 回 ErrEvicted 表示這條連線已經被擠掉，回 ErrReleased 表示已經釋放。回錯誤時不能當成完成握手，處理者要關線結束。
// 重複呼叫回同樣的結果，只算第一次。nil 的票回 nil（沒有上限）。
func (t *Ticket) Established() error {
	if t == nil {
		return nil
	}
	rejected, err := t.establish()
	if rejected && t.onClose != nil {
		t.onClose() // 在鎖外，和擠掉一樣
	}
	return err
}

func (t *Ticket) establish() (rejected bool, err error) {
	c := t.c
	c.mu.Lock()
	defer c.mu.Unlock()
	switch t.state {
	case statePending:
		c.unqueue(t)
		s := c.srcs[t.key]
		if err := c.full(s, t.b); err != nil {
			t.state, t.err = stateRejected, err
			return true, err
		}
		if s.est++; s.est == 1 {
			t.b.sources++
			c.st.Sources++
		}
		c.srcs[t.key] = s
		t.state = stateEstablished
		return false, nil
	case stateEstablished:
		return false, nil
	case stateEvicted:
		return false, ErrEvicted
	case stateRejected:
		return false, t.err
	case stateReleased:
	}
	return false, ErrReleased
}

// Release 在連線結束時呼叫：歸還全部名額（還沒完成握手的話也還那一個）；來源、區塊的連線歸零時從表中移除。只算第一次。
func (t *Ticket) Release() {
	if t == nil {
		return
	}
	c := t.c
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.srcs[t.key]
	switch t.state {
	case statePending:
		c.unqueue(t)
	case stateEstablished:
		if s.est--; s.est == 0 {
			t.b.sources--
			c.st.Sources--
		}
	case stateEvicted, stateRejected:
	case stateReleased:
		return
	}
	t.state = stateReleased
	c.st.Conns--
	if s.conns--; s.conns > 0 {
		c.srcs[t.key] = s
	} else {
		delete(c.srcs, t.key)
	}
	if t.b.conns--; t.b.conns == 0 { // 區塊裡沒有連線：佇列一定是空的，也不在 busy 裡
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
