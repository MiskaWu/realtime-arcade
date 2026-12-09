package ledger

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
)

// Memory 是記憶體轉接器：一把鎖保護全部狀態，程序結束就消失。給測試、本機與預備環境的介面替身用。
type Memory struct {
	mu       sync.Mutex
	seq      int64
	outcomes map[string]outcome // 用過的鍵：生效的交易，或確定的拒絕
	balances map[Account]int64
	lines    map[Account][]Line
}

type outcome struct {
	tx  Tx    // 正規化過的內容
	err error // nil 是生效
}

var _ Ledger = (*Memory)(nil)

// NewMemory 建立一本空的帳。
func NewMemory() *Memory {
	return &Memory{outcomes: map[string]outcome{}, balances: map[Account]int64{}, lines: map[Account][]Line{}}
}

// Post 見 Ledger.Post。
func (m *Memory) Post(ctx context.Context, tx Tx) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	n, err := Normalize(tx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if o, ok := m.outcomes[n.Key]; ok {
		if !SameContent(o.tx, n) {
			return ErrKeyConflict
		}
		return o.err
	}
	err = m.check(n)
	if err == nil {
		m.apply(n)
	}
	m.outcomes[n.Key] = outcome{tx: n, err: err}
	return err
}

// ctxErr 是呼叫端已取消或逾時：結果不明，以同一個鍵重送。
func ctxErr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("帳本: %w", err)
	}
	return nil
}

// check 看全部分錄記下去之後有沒有帳戶越界；不改任何狀態。
func (m *Memory) check(tx Tx) error {
	for _, e := range tx.Entries {
		b := m.balances[e.Account] + e.Amount // 兩者都在 2^53 以內，不會溢位
		if b > MaxAmount || b < -MaxAmount {
			return ErrLimit
		}
		if b < 0 && !e.Account.IsSystem() {
			return ErrInsufficient
		}
	}
	return nil
}

func (m *Memory) apply(tx Tx) {
	m.seq++
	for _, e := range tx.Entries {
		b := m.balances[e.Account] + e.Amount
		m.balances[e.Account] = b
		m.lines[e.Account] = append(m.lines[e.Account], Line{Seq: m.seq, Key: tx.Key, Amount: e.Amount, Balance: b, Note: tx.Note, At: tx.At})
	}
}

// Balance 見 Ledger.Balance。
func (m *Memory) Balance(ctx context.Context, a Account) (int64, error) {
	if err := ctxErr(ctx); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.balances[a], nil
}

// Get 見 Ledger.Get。
func (m *Memory) Get(ctx context.Context, key string) (Tx, error) {
	if err := ctxErr(ctx); err != nil {
		return Tx{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.outcomes[key]
	if !ok || o.err != nil {
		return Tx{}, ErrNotFound
	}
	tx := o.tx
	tx.Entries = slices.Clone(o.tx.Entries)
	return tx, nil
}

// History 見 Ledger.History。
func (m *Memory) History(ctx context.Context, a Account, after int64, limit int) ([]Line, error) {
	if err := CheckPage(after, limit); err != nil {
		return nil, err
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ls := m.lines[a]
	i, _ := slices.BinarySearchFunc(ls, after+1, func(l Line, seq int64) int { return cmp.Compare(l.Seq, seq) })
	end := min(i+limit, len(ls))
	return slices.Clone(ls[i:end]), nil
}
