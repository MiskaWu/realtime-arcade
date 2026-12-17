package memstore_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gmtest"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

func TestLedgerContract(t *testing.T) {
	gmtest.RunLedger(t, func(*testing.T) gm.Ledger { return memstore.NewLedger() })
}

func TestAuditContract(t *testing.T) {
	gmtest.RunAudit(t, func(t *testing.T, seed ...gm.Record) gm.Audit {
		t.Helper()
		a := memstore.NewAudit()
		for _, r := range seed {
			if _, err := a.Append(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		return a
	})
}

// 帳本到上限：新的交易鍵回 ErrStoreFull、不動餘額；用過的鍵照舊回第一次的結果。
// 經服務寫不到這裡：每一筆帳之前都有一筆意圖，稽核紀錄先滿（gmtest.RunAudit「到了筆數上限」）。
func TestLedgerFull(t *testing.T) {
	ctx := t.Context()
	l := memstore.NewLedger()
	wallet, err := gm.PlayerAccount("p1")
	if err != nil {
		t.Fatal(err)
	}
	tx := func(i int) gm.Tx {
		return gm.Tx{Key: fmt.Sprintf("gm/c-%d", i), Entries: []gm.Entry{{Account: wallet, Amount: 1}, {Account: memstore.GrantAccount, Amount: -1}}}
	}
	for i := range memstore.MaxTx {
		if err := l.Post(ctx, tx(i)); err != nil {
			t.Fatalf("第 %d 筆：%v", i+1, err)
		}
	}
	if err := l.Post(ctx, tx(memstore.MaxTx)); !errors.Is(err, gm.ErrStoreFull) {
		t.Fatalf("滿了之後新的交易鍵：要 ErrStoreFull，得到 %v", err)
	}
	if err := l.Post(ctx, tx(0)); err != nil {
		t.Fatalf("滿了之後重送用過的鍵：要第一次的結果（成功），得到 %v", err)
	}
	if b, err := l.Balance(ctx, wallet); err != nil || b != memstore.MaxTx {
		t.Fatalf("餘額：要 %d，得到 %d、%v", memstore.MaxTx, b, err)
	}
}
