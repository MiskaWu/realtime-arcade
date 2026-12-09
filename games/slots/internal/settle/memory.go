package settle

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
)

// Memory 是記憶體內的 Store：重啟就清空，用在測試與還沒接資料庫的第一版。
// 存的筆數有上限（見 cost），超過時整個移除最久沒動的玩家（連同他的分錄，加總仍然守恆）；被移除的人回來會重新開戶。
type Memory struct {
	mu      sync.Mutex
	limit   int // 筆數的上限
	used    int // 各玩家 cost 的總和：每次寫入前後相減得來，不在各個寫入點各自加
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
	revealed map[uint64][32]byte // 種子期 id → 揭露的 server_seed；只存有局的種子期（紀錄頁驗算用）
}

// cost 是一位玩家占的筆數：玩家本身、每一局、每一個揭露的種子。會隨玩家操作變多的東西都要算在這裡，
// 否則上限永遠不會觸發移除（資安審查 M1：只換種子、不下注，揭露的種子無限累積）。分錄跟著局走，算在局裡。
func (p *memPlayer) cost() int {
	if p == nil {
		return 0
	}
	return 1 + len(p.order) + len(p.revealed)
}

// lastEpoch 回傳最近一局所屬的種子期；沒有局時 ok 為 false。局照時間附加，換掉的種子期若有局，最近一局一定在它裡面。
func (p *memPlayer) lastEpoch() (uint64, bool) {
	if len(p.order) == 0 {
		return 0, false
	}
	return p.rounds[p.order[len(p.order)-1]].EpochID, true
}

// NewMemory 建立空的儲存；limit 是筆數的上限（見 cost）。
func NewMemory(limit int) *Memory { return &Memory{limit: limit, players: map[string]*memPlayer{}} }

// Update 實作 Store。
func (m *Memory) Update(ctx context.Context, player, roundID string, fn func(Snapshot) (Change, error)) error {
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // 直接回報取消
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.players[player]
	before := p.cost()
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
		}
		p.account = *c.Account
		m.seq++
		p.seq = m.seq
	}
	if c.Round != nil {
		p.rounds[c.Round.ID] = *c.Round
		p.order = append(p.order, c.Round.ID)
	}
	if c.Ack != "" {
		p.acked[c.Ack] = true
	}
	if c.Ended != nil {
		// 沒有局的種子期沒有東西要驗算，揭露的種子只在回應裡給玩家，不存。
		if id, ok := p.lastEpoch(); ok && id == c.Ended.ID {
			p.revealed[c.Ended.ID] = c.Ended.Seed
		}
	}
	if p != nil {
		p.ledger = append(p.ledger, c.Entries...)
		m.used += p.cost() - before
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
		m.used -= p.cost()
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
