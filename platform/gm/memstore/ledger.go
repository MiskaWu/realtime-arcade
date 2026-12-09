// Package memstore 是 GM 各連接埠的記憶體實作：platform/ledger 與遊戲端點就緒前的替身，程序結束就沒了。
// 每一個都要通過 platform/gm/gmtest 的契約測試；換上真的實作時跑同一套。
package memstore

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Ledger 是記憶體版的一本帳：platform/ledger（#89）合併前的替身，規矩照它的保證寫：
// 複式記帳、同一個交易鍵只有一個結果（被拒的鍵也記住結果）、一般帳戶不為負、上限 2^53−1。
// 合併後刪掉，改用 platform/ledger 的記憶體轉接器。
type Ledger struct {
	mu       sync.Mutex
	balances map[gm.Account]int64
	results  map[string]result // 用過的交易鍵：第一次的內容與結果
	lines    map[gm.Account][]gm.Line
	seq      int64 // 最後一筆生效的交易的序號
}

type result struct {
	tx  gm.Tx // 正規化過的內容
	err error // nil、gm.ErrLedgerInsufficient 或 gm.ErrLedgerLimit
}

const (
	maxEntries  = 16
	maxKeyBytes = 200
)

var _ gm.Ledger = (*Ledger)(nil)

// NewLedger 建一本空的帳。
func NewLedger() *Ledger {
	return &Ledger{balances: map[gm.Account]int64{}, results: map[string]result{}, lines: map[gm.Account][]gm.Line{}}
}

// GrantAccount 是 Grant 發積分用的系統帳戶。
var GrantAccount = gm.SystemAccount("grant")

// Grant 從 GrantAccount 發 amount 給玩家，交易鍵 grant/<玩家>/<n>（測試與本機示範用）。
func (l *Ledger) Grant(ctx context.Context, p gm.PlayerID, amount int64) error {
	wallet, err := gm.PlayerAccount(p)
	if err != nil {
		return fmt.Errorf("發積分給 %q：%w", p, err)
	}
	l.mu.Lock()
	n := len(l.results)
	l.mu.Unlock()
	return l.Post(ctx, gm.Tx{
		Key:     fmt.Sprintf("grant/%s/%d", p, n),
		Entries: []gm.Entry{{Account: wallet, Amount: amount}, {Account: GrantAccount, Amount: -amount}},
	})
}

// Post 見 gm.Ledger。
func (l *Ledger) Post(_ context.Context, tx gm.Tx) error {
	n, err := normalize(tx)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if prior, ok := l.results[n.Key]; ok {
		if !sameContent(prior.tx, n) {
			return fmt.Errorf("交易鍵 %q：%w", n.Key, gm.ErrLedgerKeyConflict)
		}
		return prior.err
	}
	next, err := l.apply(n.Entries)
	l.results[n.Key] = result{tx: n, err: err}
	if err != nil {
		return err
	}
	l.seq++
	for _, e := range n.Entries {
		l.balances[e.Account] = next[e.Account]
		l.lines[e.Account] = append(l.lines[e.Account], gm.Line{Seq: l.seq, Key: n.Key, Amount: e.Amount, Balance: next[e.Account], Note: n.Note, At: n.At})
	}
	return nil
}

// apply 算出記完之後各帳戶的新餘額；會讓一般帳戶變負或任何帳戶超過上限時回確定的錯誤，什麼都不動。
func (l *Ledger) apply(es []gm.Entry) (map[gm.Account]int64, error) {
	next := make(map[gm.Account]int64, len(es))
	for _, e := range es {
		v := l.balances[e.Account] + e.Amount // 兩邊都在 ±2^53 以內，不會溢位
		switch {
		case v > gm.MaxLedgerAmount || v < -gm.MaxLedgerAmount:
			return nil, gm.ErrLedgerLimit
		case v < 0 && !e.Account.IsSystem():
			return nil, gm.ErrLedgerInsufficient
		}
		next[e.Account] = v
	}
	return next, nil
}

// Balance 見 gm.Ledger。
func (l *Ledger) Balance(_ context.Context, a gm.Account) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.balances[a], nil
}

// History 見 gm.Ledger。
func (l *Ledger) History(_ context.Context, a gm.Account, after int64, limit int) ([]gm.Line, error) {
	if err := gm.CheckPage(after, limit); err != nil {
		return nil, fmt.Errorf("%s 的明細：%w", a, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ls := l.lines[a]
	i, _ := slices.BinarySearchFunc(ls, after+1, func(x gm.Line, seq int64) int { return cmp.Compare(x.Seq, seq) })
	return slices.Clone(ls[i:min(len(ls), i+limit)]), nil
}

// normalize 照 platform/ledger 的 Normalize：檢查交易本身，回分錄依帳戶排序的副本。
func normalize(tx gm.Tx) (gm.Tx, error) {
	if !validName(tx.Key) || len(tx.Note) > gm.MaxNoteBytes || !utf8.ValidString(tx.Note) ||
		len(tx.Entries) < 2 || len(tx.Entries) > maxEntries {
		return gm.Tx{}, gm.ErrLedgerInvalid
	}
	out := tx
	out.Entries = slices.Clone(tx.Entries)
	slices.SortFunc(out.Entries, func(a, b gm.Entry) int { return cmp.Compare(a.Account, b.Account) })
	var sum int64
	for i, e := range out.Entries {
		if !validName(string(e.Account)) || e.Amount == 0 || e.Amount > gm.MaxLedgerAmount || e.Amount < -gm.MaxLedgerAmount ||
			(i > 0 && out.Entries[i-1].Account == e.Account) {
			return gm.Tx{}, gm.ErrLedgerInvalid
		}
		sum += e.Amount
	}
	if sum != 0 {
		return gm.Tx{}, gm.ErrLedgerInvalid
	}
	return out, nil
}

func sameContent(a, b gm.Tx) bool {
	return a.Key == b.Key && a.Note == b.Note && slices.Equal(a.Entries, b.Entries)
}

func validName(s string) bool {
	if s == "" || len(s) > maxKeyBytes || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}
