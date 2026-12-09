package ledger

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// Memory 是記憶體版的帳本：platform/ledger 的替身，程序結束就沒了。一把鎖管整本帳，所以每筆交易都是原子的。
type Memory struct {
	mu      sync.Mutex
	wallets map[PlayerID]int64 // 有這個鍵就是發過積分
	house   int64
	granted int64
	rounds  map[RoundID]*roundBook
	bets    map[Ref]*betRecord
}

type roundBook struct {
	closed bool // 託管已關閉
	escrow int64
	bets   []*betRecord // 已生效的，照生效的順序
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

// NewMemory 建一本空的帳。
func NewMemory() *Memory {
	return &Memory{wallets: map[PlayerID]int64{}, rounds: map[RoundID]*roundBook{}, bets: map[Ref]*betRecord{}}
}

// Grant 見 Ledger。
func (m *Memory) Grant(_ context.Context, p PlayerID) error {
	if !validID(string(p)) {
		return fmt.Errorf("發積分給 %q：%w", p, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, done := m.wallets[p]; !done {
		m.wallets[p] = NewPlayerGrant
		m.granted += NewPlayerGrant
	}
	return nil
}

// Balance 見 Ledger。
func (m *Memory) Balance(_ context.Context, p PlayerID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.wallets[p], nil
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
		rec = &betRecord{bet: b}
		m.bets[b.Ref] = rec
		round := m.round(b.Round)
		switch {
		case round.closed:
			rec.rejected = ErrEscrowClosed
		case m.wallets[b.Ref.Player] < b.Stake:
			rec.rejected = ErrInsufficient
		default:
			round.bets = append(round.bets, rec)
			m.post(b, sim.KindBet, sim.BetEntries(b.Stake), 0)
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
	return nil
}

// CloseEscrow 見 Ledger。
func (m *Memory) CloseEscrow(_ context.Context, r RoundID) error {
	if !validID(string(r)) {
		return fmt.Errorf("關閉託管 %q：%w", r, ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.round(r).closed = true
	return nil
}

// OpenBets 見 Ledger。
func (m *Memory) OpenBets(_ context.Context, r RoundID) ([]Bet, error) {
	return m.list(r, func(rec *betRecord) bool { return rec.settled == nil }), nil
}

// RoundBets 見 Ledger。
func (m *Memory) RoundBets(_ context.Context, r RoundID) ([]Bet, error) {
	return m.list(r, func(*betRecord) bool { return true }), nil
}

// RoundTotals 見 Auditor。
func (m *Memory) RoundTotals(_ context.Context, r RoundID) (Totals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.round(r).totals, nil
}

// Escrow 見 Auditor。
func (m *Memory) Escrow(_ context.Context, r RoundID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.round(r).escrow, nil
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

// round 取這局的帳，沒有就建。呼叫端已持有鎖。
func (m *Memory) round(r RoundID) *roundBook {
	b, ok := m.rounds[r]
	if !ok {
		b = &roundBook{}
		m.rounds[r] = b
	}
	return b
}

// post 記一筆交易：分錄與依種類的合計。呼叫端已持有鎖，並已確認它該生效。
func (m *Memory) post(b Bet, kind sim.Kind, entries []sim.Entry, win int64) {
	round := m.round(b.Round)
	wallet := m.wallets[b.Ref.Player]
	accounts := [sim.NumAccounts]*int64{sim.Wallet: &wallet, sim.Escrow: &round.escrow, sim.House: &m.house}
	for _, e := range entries {
		*accounts[e.From] -= e.Amount
		*accounts[e.To] += e.Amount
	}
	m.wallets[b.Ref.Player] = wallet
	t := &round.totals[kind]
	t.Count++
	t.Stake += b.Stake
	t.Win += win
}

func (m *Memory) list(r RoundID, keep func(*betRecord) bool) []Bet {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Bet
	for _, rec := range m.round(r).bets {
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
