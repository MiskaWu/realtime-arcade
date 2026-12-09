// Package gmtest 是 GM 連接埠的契約測試：記憶體替身與日後換上的真實作（platform/ledger 的轉接器等）跑同一套。
package gmtest

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

const game gm.GameID = "contract-game"

func adjust(key string, p gm.PlayerID, amount int64) gm.Tx {
	return gm.Tx{
		Key: key, Note: "契約測試",
		Entries: []gm.Entry{{Account: wallet(p), Amount: amount}, {Account: gm.AdjustAccount, Amount: -amount}},
	}
}

func balance(t *testing.T, l gm.Ledger, a gm.Account) int64 {
	t.Helper()
	v, err := l.Balance(t.Context(), a)
	if err != nil {
		t.Fatalf("查 %s 的餘額：%v", a, err)
	}
	return v
}

// RunLedger 跑 GM 依賴的帳本規矩（platform/ledger 的保證裡 GM 用到的那幾條）：只收合計為零的交易、
// 同一個交易鍵只有一個結果（被拒的鍵也一樣，不會晚一步生效）、一般帳戶不為負而系統帳戶可以、上限 2^53−1、同時送只生效一次。
// newLedger 回一本空的帳。
func RunLedger(t *testing.T, newLedger func(t *testing.T) gm.Ledger) {
	t.Helper()
	t.Run("只收合計為零的交易", func(t *testing.T) {
		l := newLedger(t)
		p := wallet("p")
		bad := []gm.Tx{
			{Key: "k", Entries: []gm.Entry{{Account: p, Amount: 5}, {Account: gm.AdjustAccount, Amount: -4}}},
			{Key: "k", Entries: []gm.Entry{{Account: p, Amount: 5}}},
			{Key: "k", Entries: []gm.Entry{{Account: p, Amount: 0}, {Account: gm.AdjustAccount, Amount: 0}}},
			{Key: "k", Entries: []gm.Entry{{Account: p, Amount: 5}, {Account: p, Amount: -5}}},
			{Key: "k", Entries: []gm.Entry{{Account: "", Amount: 5}, {Account: gm.AdjustAccount, Amount: -5}}},
			{Key: "", Entries: adjust("x", "p", 5).Entries},
			{Key: "k", Entries: adjust("x", "p", 5).Entries, Note: strings.Repeat("a", gm.MaxNoteBytes+1)},
			{Key: "k", Entries: adjust("x", "p", 5).Entries, Note: "\xff"},
		}
		for _, tx := range bad {
			if err := l.Post(t.Context(), tx); !errors.Is(err, gm.ErrLedgerInvalid) {
				t.Errorf("Post(%+v) = %v，要 ErrLedgerInvalid", tx, err)
			}
		}
		if got := balance(t, l, p); got != 0 {
			t.Errorf("被拒的交易改到了餘額：%d", got)
		}
		mustPost(t, l, adjust("k", "p", 5)) // 不合規定的交易不佔用鍵
	})
	t.Run("同一個鍵只生效一次", func(t *testing.T) {
		l := newLedger(t)
		tx := adjust("gm/c1", "p", 300)
		for i := range 3 {
			tx.At = time.Unix(int64(i), 0) // 重送的時間不同，內容相同
			if err := l.Post(t.Context(), tx); err != nil {
				t.Fatalf("第 %d 次 Post：%v", i+1, err)
			}
		}
		if got := balance(t, l, wallet("p")); got != 300 {
			t.Errorf("同一個鍵送三次，玩家餘額 %d，要 300", got)
		}
		otherNote := adjust("gm/c1", "p", 300)
		otherNote.Note = "別的原因"
		for name, tx := range map[string]gm.Tx{"金額不同": adjust("gm/c1", "p", 301), "附註不同": otherNote} {
			if err := l.Post(t.Context(), tx); !errors.Is(err, gm.ErrLedgerKeyConflict) {
				t.Errorf("同一個鍵、%s：%v，要 ErrLedgerKeyConflict", name, err)
			}
		}
		if got := balance(t, l, gm.AdjustAccount); got != -300 {
			t.Errorf("GM 調整帳戶 %d，要 -300", got)
		}
	})
	t.Run("玩家帳戶不為負，系統帳戶可以", func(t *testing.T) {
		l := newLedger(t)
		mustPost(t, l, adjust("gm/a", "p", 100))
		if err := l.Post(t.Context(), adjust("gm/b", "p", -101)); !errors.Is(err, gm.ErrLedgerInsufficient) {
			t.Fatalf("扣到變負：%v，要 ErrLedgerInsufficient", err)
		}
		if got := balance(t, l, wallet("p")); got != 100 {
			t.Errorf("被拒之後玩家餘額 %d，要 100", got)
		}
		if got := balance(t, l, gm.AdjustAccount); got != -100 {
			t.Errorf("被拒之後 GM 調整帳戶 %d，要 -100（整筆都不動）", got)
		}
	})
	t.Run("被拒的鍵重送回同一個錯，不會晚一步生效", func(t *testing.T) {
		l := newLedger(t)
		if err := l.Post(t.Context(), adjust("gm/x", "p", -1)); !errors.Is(err, gm.ErrLedgerInsufficient) {
			t.Fatalf("扣空帳戶：%v，要 ErrLedgerInsufficient", err)
		}
		mustPost(t, l, adjust("gm/top-up", "p", 10))
		if err := l.Post(t.Context(), adjust("gm/x", "p", -1)); !errors.Is(err, gm.ErrLedgerInsufficient) {
			t.Errorf("餘額夠了之後重送：%v，要同一個 ErrLedgerInsufficient", err)
		}
		if got := balance(t, l, wallet("p")); got != 10 {
			t.Errorf("玩家餘額 %d，要 10", got)
		}
	})
	t.Run("超過上限被拒", func(t *testing.T) {
		l := newLedger(t)
		mustPost(t, l, adjust("gm/big", "p", gm.MaxLedgerAmount))
		if err := l.Post(t.Context(), adjust("gm/more", "p", 1)); !errors.Is(err, gm.ErrLedgerLimit) {
			t.Errorf("超過 2^53−1：%v，要 ErrLedgerLimit", err)
		}
		if got := balance(t, l, wallet("p")); got != gm.MaxLedgerAmount {
			t.Errorf("被拒之後玩家餘額 %d", got)
		}
	})
	t.Run("同一個鍵同時送只生效一次", func(t *testing.T) {
		l := newLedger(t)
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() { _ = l.Post(t.Context(), adjust("gm/race", "p", 40)) })
		}
		wg.Wait()
		if got := balance(t, l, wallet("p")); got != 40 {
			t.Errorf("同時送 16 次，餘額 %d，要 40", got)
		}
	})
}

func mustPost(t *testing.T, l gm.Ledger, tx gm.Tx) {
	t.Helper()
	if err := l.Post(t.Context(), tx); err != nil {
		t.Fatalf("Post(%s)：%v", tx.Key, err)
	}
}

func record(cmd string, p gm.PlayerID) gm.Record {
	return gm.Record{
		At: time.Unix(1_700_000_000, 0).UTC(), Actor: "op-1", Roles: []gm.Role{gm.RoleSupport}, Command: gm.CommandID(cmd),
		Action: gm.ActionAdjust, Input: gm.Input{Game: game, Player: p, Amount: 5, Reason: "契約"}, Outcome: gm.OutcomeDone,
	}
}

// RunAudit 跑稽核紀錄的契約：只能附加、序號連續、雜湊串得起來、同一個指令編號最多一筆意圖（applying）與一筆結果、拿出來的是副本、舊紀錄不會變。
func RunAudit(t *testing.T, newAudit func(t *testing.T) gm.Audit) {
	t.Helper()
	t.Run("附加後序號連續且雜湊串得起來", func(t *testing.T) {
		a := newAudit(t)
		var before []gm.Record
		for i := range 5 {
			got, err := a.Append(t.Context(), record(fmt.Sprintf("c%d", i), "p"))
			if err != nil {
				t.Fatal(err)
			}
			if got.Seq != uint64(i)+1 || got.Hash == "" {
				t.Fatalf("第 %d 筆：序號 %d、雜湊 %q", i+1, got.Seq, got.Hash)
			}
			all := list(t, a, gm.Filter{})
			if len(before) > 0 && !reflect.DeepEqual(all[:len(before)], before) {
				t.Fatalf("附加第 %d 筆之後，前面的紀錄變了", i+1)
			}
			before = all
		}
		if err := gm.VerifyChain(before); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("同一個指令編號最多一筆意圖、一筆結果", func(t *testing.T) {
		a := newAudit(t)
		intent := record("c1", "p")
		intent.Outcome = gm.OutcomeApplying
		if _, err := a.Append(t.Context(), intent); err != nil {
			t.Fatalf("附加意圖：%v", err)
		}
		if _, err := a.Append(t.Context(), record("c1", "p")); err != nil {
			t.Fatalf("意圖之後附加結果：%v", err)
		}
		for _, again := range []gm.Record{intent, record("c1", "q")} {
			if _, err := a.Append(t.Context(), again); !errors.Is(err, gm.ErrDuplicateCommand) {
				t.Fatalf("同一個編號再附加 %s：%v，要 ErrDuplicateCommand", again.Outcome, err)
			}
		}
		if _, err := a.Append(t.Context(), record("c2", "p")); err != nil {
			t.Fatalf("沒有意圖的指令直接附加結果：%v", err)
		}
		if _, err := a.Append(t.Context(), record("c2", "p")); !errors.Is(err, gm.ErrDuplicateCommand) {
			t.Fatalf("同一個編號附加第二筆結果：%v，要 ErrDuplicateCommand", err)
		}
		dangling := record("c3", "p")
		dangling.Outcome = gm.OutcomeApplying
		if _, err := a.Append(t.Context(), dangling); err != nil {
			t.Fatalf("附加意圖：%v", err)
		}
		if _, err := a.Append(t.Context(), dangling); !errors.Is(err, gm.ErrDuplicateCommand) {
			t.Fatalf("意圖還沒有結果時再附加第二筆意圖：%v，要 ErrDuplicateCommand", err)
		}
		got := list(t, a, gm.Filter{Command: "c1"})
		if len(got) != 2 || got[0].Outcome != gm.OutcomeApplying || got[1].Outcome != gm.OutcomeDone {
			t.Fatalf("依編號列出 %+v，要先意圖、後結果兩筆", got)
		}
		if n := len(list(t, a, gm.Filter{})); n != 4 {
			t.Fatalf("有 %d 筆，要 4 筆", n)
		}
	})
	t.Run("拿出來的是副本", func(t *testing.T) {
		a := newAudit(t)
		got, err := a.Append(t.Context(), record("c1", "p"))
		if err != nil {
			t.Fatal(err)
		}
		got.Roles[0] = gm.RoleApprover
		listed := list(t, a, gm.Filter{})
		listed[0].Roles[0], listed[0].Input.Reason = gm.RoleApprover, "改過"
		if err := gm.VerifyChain(list(t, a, gm.Filter{})); err != nil {
			t.Fatalf("改了拿出來的紀錄，存著的也變了：%v", err)
		}
	})
	t.Run("依條件列出", func(t *testing.T) {
		a := newAudit(t)
		for i, p := range []gm.PlayerID{"p", "q", "p"} {
			r := record(fmt.Sprintf("c%d", i), p)
			r.Request = gm.RequestID(fmt.Sprintf("c%d", i%2))
			if _, err := a.Append(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		cases := []struct {
			f    gm.Filter
			want []gm.CommandID
		}{
			{gm.Filter{Command: "c1"}, []gm.CommandID{"c1"}},
			{gm.Filter{Player: "p"}, []gm.CommandID{"c0", "c2"}},
			{gm.Filter{Request: "c0"}, []gm.CommandID{"c0", "c2"}},
			{gm.Filter{After: 1}, []gm.CommandID{"c1", "c2"}},
			{gm.Filter{Limit: 2}, []gm.CommandID{"c0", "c1"}},
			{gm.Filter{Command: "none"}, nil},
		}
		for _, c := range cases {
			var got []gm.CommandID
			for _, r := range list(t, a, c.f) {
				got = append(got, r.Command)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("List(%+v) = %v，要 %v", c.f, got, c.want)
			}
		}
	})
	t.Run("同時附加序號不重複且串得起來", func(t *testing.T) {
		a := newAudit(t)
		var wg sync.WaitGroup
		for i := range 32 {
			wg.Go(func() { _, _ = a.Append(t.Context(), record(fmt.Sprintf("c%d", i), "p")) })
		}
		wg.Wait()
		all := list(t, a, gm.Filter{})
		if len(all) != 32 {
			t.Fatalf("有 %d 筆，要 32 筆", len(all))
		}
		if err := gm.VerifyChain(all); err != nil {
			t.Fatal(err)
		}
	})
}

func list(t *testing.T, a gm.Audit, f gm.Filter) []gm.Record {
	t.Helper()
	rs, err := a.List(t.Context(), f)
	if err != nil {
		t.Fatalf("List(%+v)：%v", f, err)
	}
	return rs
}

// wallet 是測試用的玩家帳戶；測試裡的玩家識別碼都合格式。
func wallet(p gm.PlayerID) gm.Account {
	a, err := gm.PlayerAccount(p)
	if err != nil {
		panic(err)
	}
	return a
}
