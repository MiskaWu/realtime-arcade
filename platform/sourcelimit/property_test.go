package sourcelimit_test

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// seeds 是固定的種子清單（CI 的結果可以重現）加一個每次都不同的種子；失敗訊息一律印出種子。
func seeds(n int) []uint64 {
	out := make([]uint64, n, n+1)
	for i := range out {
		out[i] = uint64(i)*0x51ed27 + 1
	}
	var b [8]byte
	_, _ = crand.Read(b[:]) // Go 1.24 起不會回錯誤
	return append(out, binary.BigEndian.Uint64(b[:]))
}

// rng 是測試用的 splitmix64：全 repo 禁用 math/rand（depguard），測試也一樣。取模的偏差對測試無妨。
type rng struct{ s uint64 }

func newRNG(seed, stream uint64) *rng { return &rng{s: seed ^ stream*0xbf58476d1ce4e5b9} }

func (r *rng) next() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *rng) IntN(n int) int       { return int(r.next() % uint64(n)) }
func (r *rng) Int64N(n int64) int64 { return int64(r.next() % uint64(n)) }

// pool 是性質測試用的位址：有幾組會落在同一個來源（IPv4 與它映射的 IPv6、同一個 /64 的兩個位址、不合法的位址），
// 也有幾組落在同一個區塊（同一個 /24、同一個 /48）。
var pool = []netip.Addr{v4a, v4aMap, v4b, v4c, v4d, v6a, v6aSame, v6b, v6c, invalid}

// block 是參考實作自己算的區塊：IPv4 /24、IPv6 /48、不合法的位址自成一個。
func block(key netip.Prefix) netip.Prefix {
	if !key.IsValid() {
		return netip.Prefix{}
	}
	bits := 48
	if key.Addr().Is4() {
		bits = 24
	}
	p, _ := key.Addr().Prefix(bits)
	return p
}

type ticketState int

const (
	mPending ticketState = iota
	mEstablished
	mEvicted
	mRejected
	mReleased
)

type modelTicket struct {
	tk       *sourcelimit.Ticket
	key, blk netip.Prefix
	state    ticketState
	err      error // 握手完成時被拒的原因
}

// model 是最直接的參考實作：每個來源的連線數與完成握手的連線數、每個區塊的連線數與完成握手的來源數，
// 未完成握手照取得的先後排成一列。
type model struct {
	cfg      sourcelimit.ConnConfig
	count    map[netip.Prefix]int // 來源 → 連線數（含未完成握手、被擠掉或被拒還沒釋放的）
	est      map[netip.Prefix]int // 來源 → 完成握手的連線數
	conns    map[netip.Prefix]int // 區塊 → 連線數
	sources  map[netip.Prefix]int // 區塊 → 完成握手的來源數
	nSources int
	queue    []*modelTicket
	st       sourcelimit.ConnStats
}

func newModel(cfg sourcelimit.ConnConfig) *model {
	return &model{
		cfg: cfg, count: map[netip.Prefix]int{}, est: map[netip.Prefix]int{},
		conns: map[netip.Prefix]int{}, sources: map[netip.Prefix]int{},
	}
}

// full 是這個來源還沒算進來源數、而它的區塊或全站的來源數已滿時的拒絕原因。
func (m *model) full(key, blk netip.Prefix) error {
	switch {
	case m.est[key] > 0:
		return nil
	case m.sources[blk] >= m.cfg.BlockSources:
		m.st.RejectedBlockSources++
		return sourcelimit.ErrBlockSources
	case m.nSources >= m.cfg.MaxSources:
		m.st.RejectedSources++
		return sourcelimit.ErrSources
	}
	return nil
}

func (m *model) acquire(key netip.Prefix) (*modelTicket, error) {
	blk := block(key)
	if m.count[key] >= m.cfg.PerSource {
		m.st.RejectedPerSource++
		return nil, sourcelimit.ErrPerSource
	}
	if err := m.full(key, blk); err != nil {
		return nil, err
	}
	if m.st.Conns >= m.cfg.Pending+m.cfg.MaxSources*m.cfg.PerSource {
		m.st.RejectedConns++
		return nil, sourcelimit.ErrConns
	}
	perBlock := map[netip.Prefix]int{}
	for _, q := range m.queue {
		perBlock[q.blk]++
	}
	switch {
	case perBlock[blk] >= m.cfg.BlockPending:
		m.st.EvictedBlockPending++
		for _, q := range m.queue {
			if q.blk == blk {
				m.evict(q)
				break
			}
		}
	case len(m.queue) >= m.cfg.Pending:
		// 未完成握手最多的區塊裡最舊的那條；一樣多時取最舊的：照先後走，第一條落在最多的區塊的就是它
		most := 0
		for _, n := range perBlock {
			most = max(most, n)
		}
		m.st.EvictedPending++
		for _, q := range m.queue {
			if perBlock[q.blk] == most {
				m.evict(q)
				break
			}
		}
	}
	m.count[key]++
	m.conns[blk]++
	m.st.Conns++
	t := &modelTicket{key: key, blk: blk}
	m.queue = append(m.queue, t)
	return t, nil
}

func (m *model) evict(t *modelTicket) {
	m.unqueue(t)
	t.state = mEvicted
}

func (m *model) unqueue(t *modelTicket) {
	for i, q := range m.queue {
		if q == t {
			m.queue = append(m.queue[:i], m.queue[i+1:]...)
			return
		}
	}
}

func (m *model) stats() sourcelimit.ConnStats {
	s := m.st
	s.Sources, s.Blocks, s.Pending = m.nSources, len(m.conns), len(m.queue)
	return s
}

func (m *model) establish(t *modelTicket) error {
	switch t.state {
	case mPending:
		m.unqueue(t)
		if err := m.full(t.key, t.blk); err != nil {
			t.state, t.err = mRejected, err
			return err
		}
		if m.est[t.key]++; m.est[t.key] == 1 {
			m.sources[t.blk]++
			m.nSources++
		}
		t.state = mEstablished
		return nil
	case mEstablished:
		return nil
	case mEvicted:
		return sourcelimit.ErrEvicted
	case mRejected:
		return t.err
	case mReleased:
	}
	return sourcelimit.ErrReleased
}

func (m *model) release(t *modelTicket) {
	switch t.state {
	case mPending:
		m.unqueue(t)
	case mEstablished:
		if m.est[t.key]--; m.est[t.key] == 0 {
			delete(m.est, t.key)
			m.nSources--
			if m.sources[t.blk]--; m.sources[t.blk] == 0 {
				delete(m.sources, t.blk)
			}
		}
	case mEvicted, mRejected:
	case mReleased:
		return
	}
	t.state = mReleased
	m.st.Conns--
	if m.count[t.key]--; m.count[t.key] == 0 {
		delete(m.count, t.key)
	}
	if m.conns[t.blk]--; m.conns[t.blk] == 0 {
		delete(m.conns, t.blk)
	}
}

// 隨機的取得、握手完成、釋放（含重複呼叫、對已擠掉或已釋放的票呼叫），每一步之後和參考實作比對結果與計數；
// 握手完成的回傳值也要相同，所以擠掉的是哪一條、握手完成時有沒有被拒也會比對到。被擠掉或被拒的票不會自動釋放，
// 連線總數的上限也會碰到。
func TestConnsModel(t *testing.T) {
	t.Parallel()
	for _, seed := range seeds(16) {
		r := newRNG(seed, 0x5eed)
		cfg := sourcelimit.ConnConfig{PerSource: 1 + r.IntN(3), Pending: 1 + r.IntN(5), MaxSources: 1 + r.IntN(4)}
		cfg.BlockPending, cfg.BlockSources = 1+r.IntN(cfg.Pending), 1+r.IntN(cfg.MaxSources)
		c, err := sourcelimit.NewConns(cfg)
		if err != nil {
			t.Fatalf("種子 %d：%v", seed, err)
		}
		m := newModel(cfg)
		var held []*modelTicket
		for step := range 3_000 {
			what := ""
			switch op := r.IntN(10); {
			case op < 5 || len(held) == 0:
				a := pool[r.IntN(len(pool))]
				what = fmt.Sprintf("取得 %s", a)
				mt, want := m.acquire(sourcelimit.Key(a))
				tk, err := c.Acquire(a)
				if (want == nil) != (err == nil) || (want != nil && !errors.Is(err, want)) || (err == nil) != (tk != nil) {
					t.Fatalf("種子 %d 第 %d 步 %s：得到 %v（票 %v），應為 %v；設定 %+v", seed, step, what, err, tk != nil, want, cfg)
				}
				if tk != nil {
					mt.tk = tk
					held = append(held, mt)
				}
			case op < 7:
				h := held[r.IntN(len(held))]
				what = fmt.Sprintf("握手完成 %s（%d）", h.key, h.state)
				if want, got := m.establish(h), h.tk.Established(); (want == nil) != (got == nil) || !errors.Is(got, want) {
					t.Fatalf("種子 %d 第 %d 步 %s：Established() = %v，應為 %v；設定 %+v", seed, step, what, got, want, cfg)
				}
			default:
				i := r.IntN(len(held))
				h := held[i]
				what = fmt.Sprintf("釋放 %s（%d）", h.key, h.state)
				m.release(h)
				h.tk.Release()
				if r.IntN(4) != 0 { // 四次留一次已釋放的票，之後再對它呼叫
					held = append(held[:i], held[i+1:]...)
				}
			}
			if got, want := c.Stats(), m.stats(); got != want {
				t.Fatalf("種子 %d 第 %d 步 %s 之後：Stats() = %+v，應為 %+v；設定 %+v", seed, step, what, got, want, cfg)
			}
			if got, want := c.SourceEntries(), len(m.count); got != want {
				t.Fatalf("種子 %d 第 %d 步 %s 之後：連線表 %d 筆，應為 %d 筆（只放有連線的來源）", seed, step, what, got, want)
			}
		}
		for _, h := range held {
			h.tk.Release()
		}
		if got := c.Stats(); got.Sources != 0 || got.Blocks != 0 || got.Conns != 0 || got.Pending != 0 {
			t.Fatalf("種子 %d：全部釋放之後還有 %+v", seed, got)
		}
	}
}

// 多個 goroutine 同時取得、握手完成、釋放：任何時刻都不超過上限，結束後全部歸零（要配 -race）。
// 每個來源的觀察計數在取得成功「之後」才加、釋放「之前」就減，所以永遠不大於限制器裡真正占著的數量。
// 未完成握手的上限很小，會一直有連線被擠掉；被擠掉的在釋放之前仍算在來源裡。
func TestConnsConcurrent(t *testing.T) {
	t.Parallel()
	for _, seed := range seeds(2) {
		cfg := sourcelimit.ConnConfig{PerSource: 3, Pending: 4, MaxSources: 3, BlockPending: 2, BlockSources: 2}
		c, err := sourcelimit.NewConns(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var (
			perKey sync.Map // netip.Prefix → *atomic.Int64
			fail   atomic.Pointer[string]
			wg     sync.WaitGroup
		)
		counter := func(k netip.Prefix) *atomic.Int64 {
			v, _ := perKey.LoadOrStore(k, new(atomic.Int64))
			return v.(*atomic.Int64)
		}
		report := func(format string, args ...any) {
			msg := fmt.Sprintf("種子 %d："+format, append([]any{seed}, args...)...)
			fail.CompareAndSwap(nil, &msg)
		}
		for g := range 16 {
			wg.Go(func() {
				r := newRNG(seed, uint64(g))
				type mine struct {
					tk  *sourcelimit.Ticket
					key netip.Prefix
				}
				var held []mine
				for range 2_000 {
					if r.IntN(2) == 0 || len(held) == 0 {
						a := pool[r.IntN(len(pool))]
						tk, err := c.Acquire(a)
						if err != nil {
							continue
						}
						k := sourcelimit.Key(a)
						if n := counter(k).Add(1); n > int64(cfg.PerSource) {
							report("來源 %s 同時有 %d 條，上限 %d", k, n, cfg.PerSource)
						}
						held = append(held, mine{tk: tk, key: k})
						continue
					}
					i := r.IntN(len(held))
					if r.IntN(2) == 0 {
						_ = held[i].tk.Established() // 被擠掉或被拒時這裡不關，留到釋放：連線總數的上限也會碰到
						continue
					}
					counter(held[i].key).Add(-1)
					held[i].tk.Release()
					held = append(held[:i], held[i+1:]...)
				}
				for _, h := range held {
					counter(h.key).Add(-1)
					h.tk.Release()
				}
			})
		}
		stop, watched := make(chan struct{}), make(chan struct{})
		go func() { // 另一個 goroutine 一直讀計數：表的大小也不能超過
			defer close(watched)
			for {
				select {
				case <-stop:
					return
				default:
				}
				if s := c.Stats(); s.Sources > cfg.MaxSources || s.Blocks > s.Conns || s.Pending > cfg.Pending ||
					s.Conns > cfg.Pending+cfg.MaxSources*cfg.PerSource {
					report("計數超過上限：%+v", s)
				}
			}
		}()
		wg.Wait()
		close(stop)
		<-watched
		if msg := fail.Load(); msg != nil {
			t.Fatal(*msg)
		}
		if s := c.Stats(); s.Sources != 0 || s.Blocks != 0 || s.Conns != 0 || s.Pending != 0 {
			t.Fatalf("種子 %d：全部釋放之後還有 %+v", seed, s)
		}
		if s := c.Stats(); s.EvictedPending+s.EvictedBlockPending == 0 {
			t.Fatalf("種子 %d：一次都沒擠掉，沒測到擠掉與握手完成、釋放同時發生：%+v", seed, s)
		}
	}
}

// 同一張票同時握手完成、釋放、重複釋放，同時還有別的連線在擠它：只算一次。
func TestTicketRace(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(1000, 4, 10))
	var wg sync.WaitGroup
	for range 500 {
		tk := acquire(t, c, v4a)
		wg.Go(func() { _ = tk.Established() })
		wg.Go(tk.Release)
		wg.Go(tk.Release)
	}
	wg.Wait()
	s := c.Stats()
	stats(t, c, sourcelimit.ConnStats{EvictedBlockPending: s.EvictedBlockPending})
}
