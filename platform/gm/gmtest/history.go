package gmtest

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// runHistory 是 RunLedger 裡明細的部分（platform/ledger 的 History）：照序號遞增、每列帶記完之後的餘額與附註、
// 一筆交易一個序號（同一筆的各列同號）、被拒的交易不出現、分頁、參數不合回 ErrLedgerInvalid、讀回的是副本。
func runHistory(t *testing.T, newLedger func(t *testing.T) gm.Ledger) {
	t.Helper()
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	post := func(t *testing.T, l gm.Ledger, tx gm.Tx) error {
		t.Helper()
		tx.At = at
		return l.Post(t.Context(), tx)
	}
	t.Run("明細照序號遞增，每列帶記完之後的餘額與附註", func(t *testing.T) {
		l := newLedger(t)
		for i, amount := range []int64{100, -30, 50} {
			tx := adjust(fmt.Sprintf("k%d", i), "p", amount)
			tx.Note = fmt.Sprintf("第 %d 筆", i)
			if err := post(t, l, tx); err != nil {
				t.Fatal(err)
			}
		}
		if err := post(t, l, adjust("over", "p", -1000)); !errors.Is(err, gm.ErrLedgerInsufficient) {
			t.Fatalf("扣到變負：%v，要 ErrLedgerInsufficient", err)
		}
		got := history(t, l, wallet("p"), 0, gm.MaxPage)
		want := []struct {
			key             string
			amount, balance int64
			note            string
		}{{"k0", 100, 100, "第 0 筆"}, {"k1", -30, 70, "第 1 筆"}, {"k2", 50, 120, "第 2 筆"}}
		if len(got) != len(want) {
			t.Fatalf("明細 %d 列（%+v），要 %d 列；被拒的交易不能出現", len(got), got, len(want))
		}
		for i, w := range want {
			g := got[i]
			if g.Key != w.key || g.Amount != w.amount || g.Balance != w.balance || g.Note != w.note || !g.At.Equal(at) {
				t.Errorf("第 %d 列 %+v，要鍵 %s、金額 %d、餘額 %d、附註 %q、時間 %s", i+1, g, w.key, w.amount, w.balance, w.note, at)
			}
			if (i == 0 && g.Seq < 1) || (i > 0 && g.Seq <= got[i-1].Seq) {
				t.Errorf("第 %d 列的序號 %d 沒有從 1 起遞增", i+1, g.Seq)
			}
		}
		sys := history(t, l, gm.AdjustAccount, 0, gm.MaxPage)
		if len(sys) != len(got) {
			t.Fatalf("對方帳戶明細 %d 列，要 %d 列", len(sys), len(got))
		}
		for i := range sys {
			if sys[i].Seq != got[i].Seq || sys[i].Amount != -got[i].Amount || sys[i].Key != got[i].Key {
				t.Errorf("同一筆交易的兩列：%+v 與 %+v，序號與鍵要相同、金額相反", got[i], sys[i])
			}
		}
	})
	t.Run("分頁：序號大於 after、最多 limit 筆", func(t *testing.T) {
		l := newLedger(t)
		for i := range 7 {
			if err := post(t, l, adjust(fmt.Sprintf("k%d", i), "p", 10)); err != nil {
				t.Fatal(err)
			}
		}
		all := history(t, l, wallet("p"), 0, gm.MaxPage)
		if len(all) != 7 {
			t.Fatalf("明細 %d 列，要 7 列", len(all))
		}
		after := int64(0)
		for _, want := range [][]gm.Line{all[:3], all[3:6], all[6:], nil} {
			page := history(t, l, wallet("p"), after, 3)
			if !sameLines(page, want) {
				t.Fatalf("History(after=%d, limit=3) = %+v，要 %+v", after, page, want)
			}
			if len(page) > 0 {
				after = page[len(page)-1].Seq
			}
		}
	})
	t.Run("分頁參數不合回 ErrLedgerInvalid", func(t *testing.T) {
		l := newLedger(t)
		for _, c := range []struct {
			after int64
			limit int
		}{{-1, 10}, {0, 0}, {0, -1}, {0, gm.MaxPage + 1}} {
			if _, err := l.History(t.Context(), wallet("p"), c.after, c.limit); !errors.Is(err, gm.ErrLedgerInvalid) {
				t.Errorf("History(after=%d, limit=%d) = %v，要 ErrLedgerInvalid", c.after, c.limit, err)
			}
			if err := gm.CheckPage(c.after, c.limit); !errors.Is(err, gm.ErrLedgerInvalid) {
				t.Errorf("CheckPage(%d, %d) = %v，要 ErrLedgerInvalid", c.after, c.limit, err)
			}
		}
		for _, limit := range []int{1, gm.MaxPage} {
			if err := gm.CheckPage(0, limit); err != nil {
				t.Errorf("CheckPage(0, %d) = %v，要 nil", limit, err)
			}
		}
	})
	t.Run("沒用過的帳戶是空的", func(t *testing.T) {
		if got := history(t, newLedger(t), wallet("nobody"), 0, gm.MaxPage); len(got) != 0 {
			t.Fatalf("沒用過的帳戶明細 %+v，要空的", got)
		}
	})
	t.Run("讀回的是副本", func(t *testing.T) {
		l := newLedger(t)
		if err := post(t, l, adjust("k", "p", 10)); err != nil {
			t.Fatal(err)
		}
		first := history(t, l, wallet("p"), 0, gm.MaxPage)
		if len(first) != 1 {
			t.Fatalf("明細 %+v，要 1 列", first)
		}
		first[0].Note, first[0].Amount = "改過", 999
		if again := history(t, l, wallet("p"), 0, gm.MaxPage); len(again) != 1 || again[0].Note != "契約測試" || again[0].Amount != 10 {
			t.Fatalf("改了讀回的明細，存著的也變了：%+v", again[0])
		}
	})
}

func history(t *testing.T, l gm.Ledger, a gm.Account, after int64, limit int) []gm.Line {
	t.Helper()
	ls, err := l.History(t.Context(), a, after, limit)
	if err != nil {
		t.Fatalf("History(%s, %d, %d)：%v", a, after, limit, err)
	}
	return ls
}

func sameLines(a, b []gm.Line) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Seq != b[i].Seq || a[i].Key != b[i].Key || a[i].Amount != b[i].Amount || a[i].Balance != b[i].Balance ||
			a[i].Note != b[i].Note || !a[i].At.Equal(b[i].At) {
			return false
		}
	}
	return true
}
