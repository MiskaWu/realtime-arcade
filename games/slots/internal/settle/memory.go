package settle

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
)

// Memory 是記憶體內的 Store：重啟就清空，用在測試與還沒接資料庫的第一版。
// 紀錄的總數有上限，超過時整個移除最久沒動的玩家（連同他的分錄，加總仍然守恆）；被移除的人回來會重新開戶。
type Memory struct {
	mu      sync.Mutex
	limit   int // 局紀錄加玩家數的上限
	used    int
	seq     uint64
	players map[string]*memPlayer
}

type memPlayer struct {
	seq      uint64 // 最後一次寫入的順序
	account  Account
	ledger   []Entry
	rounds   map[string]Round
	order    []string // 局號，由舊到新
	acked    map[string]bool
	revealed map[uint64][32]byte // 種子期 id → 揭露的 server_seed
}

// NewMemory 建立空的儲存；limit 是局紀錄加玩家數的上限。
func NewMemory(limit int) *Memory { return &Memory{limit: limit, players: map[string]*memPlayer{}} }

// Update 實作 Store。
func (m *Memory) Update(ctx context.Context, player, roundID string, fn func(Snapshot) (Change, error)) error {
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // 直接回報取消
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.players[player]
	var snap Snapshot
	if p != nil {
		acc := p.account
		snap.Account = &acc
		snap.Round = p.find(roundID)
		snap.Unacked = p.find(acc.Unacked)
	}
	c, err := fn(snap)
	if err != nil {
		return err
	}
	if c.Account != nil {
		if p == nil {
			p = &memPlayer{rounds: map[string]Round{}, acked: map[string]bool{}, revealed: map[uint64][32]byte{}}
			m.players[player] = p
			m.used++
		}
		p.account = *c.Account
		m.seq++
		p.seq = m.seq
	}
	if c.Round != nil {
		m.used++
		p.rounds[c.Round.ID] = *c.Round
		p.order = append(p.order, c.Round.ID)
	}
	if c.Ack != "" {
		p.acked[c.Ack] = true
	}
	if c.Ended != nil {
		p.revealed[c.Ended.ID] = c.Ended.Seed
	}
	if p != nil {
		p.ledger = append(p.ledger, c.Entries...)
		m.evict(p)
	}
	return nil
}

// evict 在超過上限時移除最久沒動的玩家，留一成餘裕；keep 是正在寫的那一位。
func (m *Memory) evict(keep *memPlayer) {
	if m.used <= m.limit {
		return
	}
	ids := slices.SortedFunc(maps.Keys(m.players), func(a, b string) int { return cmp.Compare(m.players[a].seq, m.players[b].seq) })
	for _, id := range ids {
		p := m.players[id]
		if m.used <= m.limit-m.limit/10 || p == keep {
			return
		}
		m.used -= 1 + len(p.order)
		delete(m.players, id)
	}
}

func (p *memPlayer) find(id string) *Round {
	r, ok := p.rounds[id]
	if !ok {
		return nil
	}
	return &r
}

// History 實作 Store。
func (m *Memory) History(_ context.Context, player string, limit int) ([]HistoryRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.players[player]
	if p == nil {
		return nil, nil
	}
	ids := p.order[max(0, len(p.order)-limit):]
	out := make([]HistoryRow, 0, len(ids))
	for _, id := range slices.Backward(ids) {
		r := p.rounds[id]
		row := HistoryRow{Round: r, Acked: p.acked[id]}
		if seed, ok := p.revealed[r.EpochID]; ok {
			row.Seed = &seed
		}
		out = append(out, row)
	}
	return out, nil
}

// Entries 回傳全部分錄的副本（對帳與測試用）；同一位玩家的分錄照寫入順序。
func (m *Memory) Entries() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Entry
	for _, id := range slices.Sorted(maps.Keys(m.players)) {
		out = append(out, m.players[id].ledger...)
	}
	return out
}
