package ledger

import (
	"container/list"
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// 記憶體帳本的上界（正式用）。程序常駐在 128 MB 的容器裡，被刻意灌也不能無限長大（lessons L-800）。
// 規格：game-rules §6「記憶體替身只留最近的帳」。
const (
	// KeepRounds 是保留的局數：本局與前 11 局，比牌桌的去重範圍（本局與前 DEDUPE_ROUNDS = 10 局）多一局，
	// 帳本在那段期間仍是最後一道去重。
	KeepRounds = 12
	// MaxBets 是注的紀錄（含被拒的）總數上限：保留的局數 × 每桌 100 座 × 每人每局 64 個注單編號 = 76,800，再留餘裕。
	MaxBets = 100_000
	// MaxPlayers 是錢包數上限。
	MaxPlayers = 20_000
	// MaxForgotten 是記得多少個已忘掉的局號（約 20 小時的局數），讓這些局的新扣款照樣回 ErrEscrowClosed。
	MaxForgotten = 4_096
)

// Limits 是記憶體帳本的上界；NewMemory 用上面的常數，測試可以用小的值。
type Limits struct {
	// KeepRounds：最新的這幾局以外、已經了結完（託管關閉、沒有託管中的注）的局，連同它的注（含被拒的）一起忘掉。
	KeepRounds int
	// MaxBets：注的紀錄總數上限。到了上限先提早忘掉已了結完的局；還是滿的，新的扣款回 ErrFull、不留紀錄。
	MaxBets int
	// MaxPlayers：錢包數上限。到了上限，新玩家進來時移除最久沒動、沒有託管中注的玩家；他的餘額記入 Retired，加總照樣守恆。
	MaxPlayers int
	// MaxForgotten：已忘掉的局號記得幾個。
	MaxForgotten int
}

// Memory 是記憶體版的帳本：platform/ledger 的替身，程序結束就沒了。一把鎖管整本帳，所以每筆交易都是原子的。
// 它只留最近的帳（見 Limits）：忘掉的局查不到注，合計併入 Forgotten；被移除的玩家再進來視同新玩家，和伺服器重啟一樣重新發積分。
type Memory struct {
	mu        sync.Mutex
	lim       Limits
	players   map[PlayerID]*account // 有這個鍵就是發過積分、還沒被移除
	idle      *list.List            // 玩家依最後一次動作排序，最久沒動的在後面；值是 PlayerID
	house     int64
	granted   int64
	retired   int64  // 被移除的玩家帶走的餘額
	archived  Totals // 忘掉的局依種類的合計
	rounds    map[RoundID]*roundBook
	order     []RoundID // 局的建立順序，最舊的在前
	forgotten map[RoundID]struct{}
	forgotLog []RoundID // 環狀，長度 MaxForgotten
	forgotAt  int
	bets      map[Ref]*betRecord
}

type account struct {
	wallet int64
	open   int // 託管中的注數；大於 0 時不會被移除
	elem   *list.Element
}

type roundBook struct {
	closed bool // 託管已關閉
	escrow int64
	open   int          // 託管中的注數
	bets   []*betRecord // 已生效的，照生效的順序
	refs   []Ref        // 這局所有的紀錄（含被拒的），忘掉這局時一起刪
	totals Totals
}

// betRecord 是 bet/… 這個鍵的第一筆；rejected 不是 nil 就是被拒。了結之後 settled 是 close/… 的內容。
type betRecord struct {
	bet      Bet
	rejected error
	settled  *Close
}

var (
	_ Ledger  = (*Memory)(nil)
	_ Auditor = (*Memory)(nil)
)

// NewMemory 建一本空的帳，用正式的上界。
func NewMemory() *Memory {
	return NewMemoryWithLimits(Limits{KeepRounds: KeepRounds, MaxBets: MaxBets, MaxPlayers: MaxPlayers, MaxForgotten: MaxForgotten})
}

// NewMemoryWithLimits 建一本空的帳；每個上界至少是 1。
func NewMemoryWithLimits(l Limits) *Memory {
	l.KeepRounds, l.MaxBets, l.MaxPlayers, l.MaxForgotten = max(l.KeepRounds, 1), max(l.MaxBets, 1), max(l.MaxPlayers, 1), max(l.MaxForgotten, 1)
	return &Memory{
		lim: l, players: map[PlayerID]*account{}, idle: list.New(),
		rounds: map[RoundID]*roundBook{}, forgotten: map[RoundID]struct{}{}, forgotLog: make([]RoundID, l.MaxForgotten),
		bets: map[Ref]*betRecord{},
	}
}

// Size 回報帳本現在留著多少：玩家、局、注的紀錄（含被拒的）。給測試與監控。
func (m *Memory) Size() (players, rounds, bets int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.players), len(m.rounds), len(m.bets)
}

// Grant 見 Ledger。
func (m *Memory) Grant(_ context.Context, p PlayerID) error {
	if !validID(string(p)) {
		return fmt.Errorf("發積分給 %q：%w", p, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.players[p]; ok {
		m.idle.MoveToFront(a.elem)
		return nil
	}
	if len(m.players) >= m.lim.MaxPlayers && !m.evictOne() {
		return fmt.Errorf("發積分給 %q：%w", p, ErrFull)
	}
	m.players[p] = &account{wallet: NewPlayerGrant, elem: m.idle.PushFront(p)}
	m.granted += NewPlayerGrant
	return nil
}

// Balance 見 Ledger。
func (m *Memory) Balance(_ context.Context, p PlayerID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.players[p]
	if !ok {
		return 0, nil
	}
	m.idle.MoveToFront(a.elem)
	return a.wallet, nil
}

// PlaceBet 見 Ledger。
func (m *Memory) PlaceBet(_ context.Context, b Bet) error {
	if !validID(string(b.Ref.Player)) || !validID(string(b.Ref.Bet)) || !validID(string(b.Round)) || rules.Limit(b.Area) == 0 || b.Stake <= 0 {
		return fmt.Errorf("扣款 %+v：%w", b, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, seen := m.bets[b.Ref]
	if !seen {
		if len(m.bets) >= m.lim.MaxBets {
			m.forget(true)
		}
		if _, gone := m.forgotten[b.Round]; gone { // 已了結並忘掉的局：託管早就關了
			return fmt.Errorf("扣款 %+v：%w", b, ErrEscrowClosed)
		}
		if len(m.bets) >= m.lim.MaxBets {
			return fmt.Errorf("扣款 %+v：%w", b, ErrFull)
		}
		rec = &betRecord{bet: b}
		m.bets[b.Ref] = rec
		round := m.round(b.Round)
		round.refs = append(round.refs, b.Ref)
		a := m.players[b.Ref.Player]
		switch {
		case round.closed:
			rec.rejected = ErrEscrowClosed
		case a == nil || a.wallet < b.Stake:
			rec.rejected = ErrInsufficient
		default:
			round.bets = append(round.bets, rec)
			round.open++
			a.open++
			m.post(b, sim.KindBet, sim.BetEntries(b.Stake), 0)
		}
		if a != nil {
			m.idle.MoveToFront(a.elem)
		}
	}
	switch {
	case rec.bet != b:
		return fmt.Errorf("扣款 %+v：%w", b, ErrKeyConflict)
	case rec.rejected != nil:
		return fmt.Errorf("扣款 %+v：%w", b, rec.rejected)
	default:
		return nil
	}
}

// CloseBet 見 Ledger。
func (m *Memory) CloseBet(_ context.Context, c Close) error {
	if !validSettlement(c.Settlement) {
		return fmt.Errorf("了結 %+v：%w", c, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, seen := m.bets[c.Ref]
	switch {
	case !seen || rec.rejected != nil:
		return fmt.Errorf("了結 %+v：%w", c, ErrUnknownBet)
	case rec.settled != nil && *rec.settled != c:
		return fmt.Errorf("了結 %+v：%w", c, ErrKeyConflict)
	case rec.settled != nil:
		return nil
	case rec.bet.Round != c.Round || rec.bet.Stake != c.Settlement.Stake:
		return fmt.Errorf("了結 %+v 和那一注 %+v 不符：%w", c, rec.bet, ErrInvalid)
	}
	rec.settled = &c
	m.post(rec.bet, c.Settlement.Kind, c.Settlement.Entries(), c.Settlement.Win)
	m.rounds[rec.bet.Round].open--
	if a := m.players[rec.bet.Ref.Player]; a != nil { // 有託管中的注就不會被移除，所以一定在
		a.open--
		m.idle.MoveToFront(a.elem)
	}
	m.forget(false)
	return nil
}

// CloseEscrow 見 Ledger。
func (m *Memory) CloseEscrow(_ context.Context, r RoundID) error {
	if !validID(string(r)) {
		return fmt.Errorf("關閉託管 %q：%w", r, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, gone := m.forgotten[r]; gone {
		return nil
	}
	m.round(r).closed = true
	m.forget(false)
	return nil
}

// OpenBets 見 Ledger。
func (m *Memory) OpenBets(_ context.Context, r RoundID) ([]Bet, error) {
	return m.list(r, func(rec *betRecord) bool { return rec.settled == nil }), nil
}

// RoundBets 見 Ledger。忘掉的局是空的。
func (m *Memory) RoundBets(_ context.Context, r RoundID) ([]Bet, error) {
	return m.list(r, func(*betRecord) bool { return true }), nil
}

// RoundTotals 見 Auditor。忘掉的局是零。
func (m *Memory) RoundTotals(_ context.Context, r RoundID) (Totals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.rounds[r]; ok {
		return b.totals, nil
	}
	return Totals{}, nil
}

// Escrow 見 Auditor。
func (m *Memory) Escrow(_ context.Context, r RoundID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.rounds[r]; ok {
		return b.escrow, nil
	}
	return 0, nil
}

// House 見 Auditor。
func (m *Memory) House(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.house, nil
}

// Granted 見 Auditor。
func (m *Memory) Granted(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.granted, nil
}

// Retired 見 Auditor。
func (m *Memory) Retired(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retired, nil
}

// Forgotten 見 Auditor。
func (m *Memory) Forgotten(context.Context) (Totals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.archived, nil
}

// round 取這局的帳，沒有就建。呼叫端已持有鎖，並已確認這局沒被忘掉。
func (m *Memory) round(r RoundID) *roundBook {
	b, ok := m.rounds[r]
	if !ok {
		b = &roundBook{}
		m.rounds[r] = b
		m.order = append(m.order, r)
	}
	return b
}

// forget 從最舊的開始，忘掉已了結完的局：託管關閉、沒有託管中的注（這種局不會再有生效的交易）。
// 平常只動最新 KeepRounds 局以外的；force（注的紀錄滿了）時保留範圍內的也動，直到低於上限。呼叫端已持有鎖。
func (m *Memory) forget(force bool) {
	n := len(m.order)
	kept := m.order[:0]
	for i, r := range m.order {
		b := m.rounds[r]
		old := i < n-m.lim.KeepRounds || (force && len(m.bets) >= m.lim.MaxBets)
		if old && b.closed && b.open == 0 {
			m.drop(r, b)
			continue
		}
		kept = append(kept, r)
	}
	clear(m.order[len(kept):])
	m.order = kept
}

// drop 刪掉一局的帳與它所有的注，並記下局號。
func (m *Memory) drop(r RoundID, b *roundBook) {
	for _, ref := range b.refs {
		delete(m.bets, ref)
	}
	for k, t := range b.totals {
		a := &m.archived[k]
		a.Count += t.Count
		a.Stake += t.Stake
		a.Win += t.Win
	}
	delete(m.rounds, r)
	if old := m.forgotLog[m.forgotAt]; old != "" {
		delete(m.forgotten, old)
	}
	m.forgotLog[m.forgotAt] = r
	m.forgotAt = (m.forgotAt + 1) % len(m.forgotLog)
	m.forgotten[r] = struct{}{}
}

// evictOne 移除最久沒動、沒有託管中注的玩家，餘額記入 retired；沒有可以移除的回 false。呼叫端已持有鎖。
func (m *Memory) evictOne() bool {
	for e := m.idle.Back(); e != nil; e = e.Prev() {
		p, _ := e.Value.(PlayerID)
		if a := m.players[p]; a.open == 0 {
			m.retired += a.wallet
			m.idle.Remove(e)
			delete(m.players, p)
			return true
		}
	}
	return false
}

// post 記一筆交易：分錄與依種類的合計。呼叫端已持有鎖，並已確認它該生效（玩家一定在）。
func (m *Memory) post(b Bet, kind sim.Kind, entries []sim.Entry, win int64) {
	round := m.rounds[b.Round]
	a := m.players[b.Ref.Player]
	accounts := [sim.NumAccounts]*int64{sim.Wallet: &a.wallet, sim.Escrow: &round.escrow, sim.House: &m.house}
	for _, e := range entries {
		*accounts[e.From] -= e.Amount
		*accounts[e.To] += e.Amount
	}
	t := &round.totals[kind]
	t.Count++
	t.Stake += b.Stake
	t.Win += win
}

func (m *Memory) list(r RoundID, keep func(*betRecord) bool) []Bet {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.rounds[r]
	if !ok {
		return nil
	}
	var out []Bet
	for _, rec := range b.bets {
		if keep(rec) {
			out = append(out, rec.bet)
		}
	}
	return out
}

func validID(s string) bool { return s != "" && !strings.Contains(s, "/") }

// validSettlement 回報了結的內容合不合 §6 的分錄表：種類是四種了結之一，只有派彩有贏得的積分。
func validSettlement(s sim.Settlement) bool {
	if s.Kind <= sim.KindBet || int(s.Kind) > sim.NumKinds || s.Stake <= 0 || s.Win < 0 {
		return false
	}
	return (s.Kind == sim.KindPayout) == (s.Win > 0)
}
