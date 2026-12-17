package settle

import (
	"cmp"
	"context"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
)

// Memory 是記憶體內的 Store：重啟就清空，用在測試與還沒接資料庫的第一版。
// 存的筆數有上限（見 cost），超過時整個移除最久沒動的玩家（連同他的分錄，加總仍然守恆）；被移除的人回來會重新開戶。
// 演練 bot 一律排在真人前面移除，它們自己的寫入也不會把真人移出（evict）。
type Memory struct {
	mu    sync.Mutex
	limit int // 筆數的上限
	used  int // 各玩家 cost 的總和：每次寫入前後相減得來，不在各個寫入點各自加
	// forgottenLimit 是每位玩家最多記住幾個修剪掉的局號；到了就不再開新局。
	// 移除只動最久沒動的玩家、不動正在寫的那一位，所以單一玩家的上限要另外設。
	forgottenLimit int
	seq            uint64
	players        map[string]*memPlayer
	journal        Journal // nil = 不記統計
}

type memPlayer struct {
	bot      bool   // 演練 bot（drill.Of）：移除時排在真人前面
	seq      uint64 // 最後一次寫入的順序
	account  Account
	ledger   []Entry
	rounds   map[string]Round
	order    []string // 局號，由舊到新
	subs     int      // 留下的局的子局總數（算進 cost）
	acked    map[string]bool
	revealed map[uint64][32]byte // 種子期 id → 揭露的 server_seed；只存有局的種子期（紀錄頁驗算用）
	folded   map[route]int64     // 移掉的局的分錄，按付款與收款帳戶併起來
	// forgotten 是修剪掉的局號：紀錄不在了，但結算過的事實要留著（定理 3：同一局號最多結算一次）。
	forgotten map[[16]byte]struct{}
}

// route 是一筆分錄的付款與收款帳戶。
type route struct{ from, to string }

// keptRounds 是每位玩家留下的局紀錄：紀錄頁最多看 MaxHistory 局。修剪的只是紀錄，局號另外記在 forgotten，
// 再送來一律拒絕（Snapshot.Forgotten）；紀錄頁與去重是兩件事，不能用同一份資料。
const keptRounds = MaxHistory

const (
	// forgottenPerUnit 個記住的局號算一筆：一個約 20–40 位元組（map 擴張前後），一局的紀錄約 900 位元組。
	forgottenPerUnit = 16
	// defaultForgottenLimit 約 0.8 MB；照一局 3 秒算，一位訪客要連續玩十幾個小時才會碰到。
	defaultForgottenLimit = 20_000
)

// cost 是一位玩家占的筆數：玩家本身、每一局、每一轉子局、每一個揭露的種子。會隨玩家操作變多的東西都要算在這裡，
// 子局一轉在記憶體裡約 0.8 KB、一般局連同分錄約 1.1 KB（實測），各算一筆：上限照「一筆約 1 KB」訂，全部都是 25 轉免費遊戲的大局（約 21 KB）時也不超出預算；
// 只照局數算的話，最壞是上限乘 21 KB，遠超過容器。
// 否則上限永遠不會觸發移除（資安審查 M1：只換種子、不下注，揭露的種子無限累積）。分錄跟著局走，算在局裡。
func (p *memPlayer) cost() int {
	if p == nil {
		return 0
	}
	return 1 + len(p.order) + p.subs + len(p.revealed) + (len(p.forgotten)+forgottenPerUnit-1)/forgottenPerUnit
}

// forgot 回報這個局號是不是結算過、但紀錄已經修剪掉。
func (p *memPlayer) forgot(roundID string) bool {
	k, ok := roundKey(roundID)
	if !ok {
		return false
	}
	_, gone := p.forgotten[k]
	return gone
}

// roundKey 把局號（小寫 UUID，Spin 已檢查過格式）轉成 16 位元組。
func roundKey(id string) ([16]byte, bool) {
	var k [16]byte
	b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err != nil || len(b) != len(k) {
		return k, false
	}
	copy(k[:], b)
	return k, true
}

// lastEpoch 回傳最近一局所屬的種子期；沒有局時 ok 為 false。局照時間附加，換掉的種子期若有局，最近一局一定在它裡面。
func (p *memPlayer) lastEpoch() (uint64, bool) {
	if len(p.order) == 0 {
		return 0, false
	}
	return p.rounds[p.order[len(p.order)-1]].EpochID, true
}

// NewMemory 建立空的儲存；limit 是筆數的上限（見 cost）。
func NewMemory(limit int) *Memory {
	return &Memory{limit: limit, forgottenLimit: defaultForgottenLimit, players: map[string]*memPlayer{}}
}

// SetJournal 讓之後每一次生效的寫入都交給 j；在開始服務前呼叫。
func (m *Memory) SetJournal(j Journal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.journal = j
}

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
		snap.Forgotten = snap.Round == nil && p.forgot(roundID)
		snap.Unacked = p.find(acc.Unacked)
		snap.Full = len(p.forgotten) >= m.forgottenLimit
	}
	c, err := fn(snap)
	if err != nil {
		return err
	}
	if c.Account != nil {
		if p == nil {
			p = &memPlayer{
				bot:    drill.Of(player).Bot,
				rounds: map[string]Round{}, acked: map[string]bool{}, revealed: map[uint64][32]byte{},
				folded: map[route]int64{}, forgotten: map[[16]byte]struct{}{},
			}
			m.players[player] = p
		}
		p.account = *c.Account
		m.seq++
		p.seq = m.seq
	}
	if c.Round != nil {
		p.rounds[c.Round.ID] = *c.Round
		p.order = append(p.order, c.Round.ID)
		p.subs += len(c.Round.Subs)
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
	if m.journal != nil && (c.Round != nil || len(c.Entries) > 0) {
		m.journal.Record(player, c.Round, c.Entries)
	}
	if p != nil {
		p.ledger = append(p.ledger, c.Entries...)
		p.trim()
		m.used += p.cost() - before
		m.evict(p)
	}
	return nil
}

// trim 只留最近 keptRounds 局。移掉的局的分錄併進 folded（各帳戶的加總不變）；
// 所屬種子期已經沒有局的揭露種子也移掉。局照時間附加，種子期 id 遞增，所以留下的局最舊的那一局的種子期以前都沒有局了。
func (p *memPlayer) trim() {
	drop := len(p.order) - keptRounds
	if drop <= 0 {
		return
	}
	gone := make(map[string]bool, drop)
	for _, id := range p.order[:drop] {
		gone[id] = true
		p.subs -= len(p.rounds[id].Subs)
		delete(p.rounds, id)
		delete(p.acked, id)
		if k, ok := roundKey(id); ok {
			p.forgotten[k] = struct{}{}
		}
	}
	p.order = slices.Delete(p.order, 0, drop)
	p.ledger = slices.DeleteFunc(p.ledger, func(e Entry) bool {
		if gone[e.Round] {
			p.folded[route{e.From, e.To}] += e.Amount
			return true
		}
		return false
	})
	oldest := p.rounds[p.order[0]].EpochID
	maps.DeleteFunc(p.revealed, func(id uint64, _ [32]byte) bool { return id < oldest })
}

// evict 在超過上限時移除最久沒動的玩家，留一成餘裕；keep 是正在寫的那一位，輪到它就停。
// 先移除演練 bot、再移除真人：真人被移出等於積分與紀錄歸零，演練的流量不能造成這件事。演練 bot 正在寫時，它排在所有真人前面，
// 別的 bot 移完就停，所以輪不到真人；這時超過上限的部分最多是這一個 bot 自己的筆數。
func (m *Memory) evict(keep *memPlayer) {
	if m.used <= m.limit {
		return
	}
	ids := slices.SortedFunc(maps.Keys(m.players), func(a, b string) int {
		pa, pb := m.players[a], m.players[b]
		if pa.bot != pb.bot {
			if pa.bot {
				return -1
			}
			return 1
		}
		return cmp.Compare(pa.seq, pb.seq)
	})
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
		p := m.players[id]
		for _, r := range slices.SortedFunc(maps.Keys(p.folded), func(a, b route) int {
			return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to))
		}) {
			out = append(out, Entry{From: r.from, To: r.to, Amount: p.folded[r]})
		}
		out = append(out, p.ledger...)
	}
	return out
}
