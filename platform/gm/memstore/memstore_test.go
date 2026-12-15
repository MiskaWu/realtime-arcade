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
	gmtest.RunAudit(t, func(*testing.T) gm.Audit { return memstore.NewAudit() })
}

// 稽核紀錄到上限（審查：正式站人人可寫，沒有上限會撐爆記憶體）：新的指令一律回 ErrStoreFull、不寫；
// 已經寫了意圖的指令照收結果，意圖才不會卡在半路。查詢照常。
func TestAuditFull(t *testing.T) {
	ctx := t.Context()
	a := memstore.NewAudit()
	rec := func(i int, o gm.Outcome) gm.Record {
		return gm.Record{Actor: "demo-operator", Roles: []gm.Role{gm.RoleOperator}, Command: gm.CommandID(fmt.Sprintf("c-%d", i)), Action: gm.ActionAdjust, Outcome: o}
	}
	for i := range memstore.MaxRecords - 1 {
		if _, err := a.Append(ctx, rec(i, gm.OutcomePending)); err != nil {
			t.Fatalf("第 %d 筆：%v", i+1, err)
		}
	}
	last := memstore.MaxRecords - 1
	if _, err := a.Append(ctx, rec(last, gm.OutcomeApplying)); err != nil {
		t.Fatalf("到上限的那一筆（意圖）：%v", err)
	}
	for name, r := range map[string]gm.Record{"新的申請": rec(last+1, gm.OutcomePending), "新的意圖": rec(last+2, gm.OutcomeApplying)} {
		if _, err := a.Append(ctx, r); !errors.Is(err, gm.ErrStoreFull) {
			t.Errorf("滿了之後%s：要 ErrStoreFull，得到 %v", name, err)
		}
	}
	got, err := a.Append(ctx, rec(last, gm.OutcomeDone))
	if err != nil || got.Seq != memstore.MaxRecords+1 {
		t.Fatalf("滿了之後，已寫意圖的指令寫結果：要第 %d 筆，得到 %d、%v", memstore.MaxRecords+1, got.Seq, err)
	}
	all, err := a.List(ctx, gm.Filter{})
	if err != nil || len(all) != memstore.MaxRecords+1 {
		t.Fatalf("滿了之後查詢：要 %d 筆，得到 %d、%v", memstore.MaxRecords+1, len(all), err)
	}
}

// 帳本到上限：新的交易鍵回 ErrStoreFull、不動餘額；用過的鍵照舊回第一次的結果。
// 經服務寫不到這裡：每一筆帳之前都有一筆意圖，稽核紀錄先滿（TestAuditFull）。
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

// 審查 (3)：查局紀錄的紀錄另算上限（MaxLookups），不吃指令的 MaxRecords：查詢灌不滿指令的額度、擋不住百家樂的調整；
// 指令滿了照樣能查（反過來也一樣）。查詢到了自己的上限回 ErrStoreFull、不寫。
func TestLookupsHaveTheirOwnCap(t *testing.T) {
	ctx := t.Context()
	a := memstore.NewAudit()
	lookup := func(i int) gm.Record {
		return gm.Record{Actor: "support-1", Roles: []gm.Role{gm.RoleSupport}, Command: gm.CommandID(fmt.Sprintf("q-%d", i)), Action: gm.ActionViewMatches, Outcome: gm.OutcomeDone}
	}
	cmd := func(i int) gm.Record {
		return gm.Record{Actor: "operator-1", Roles: []gm.Role{gm.RoleOperator}, Command: gm.CommandID(fmt.Sprintf("c-%d", i)), Action: gm.ActionAdjust, Outcome: gm.OutcomeRefused}
	}
	for i := range memstore.MaxLookups {
		if _, err := a.Append(ctx, lookup(i)); err != nil {
			t.Fatalf("第 %d 筆查詢：%v", i+1, err)
		}
	}
	if _, err := a.Append(ctx, lookup(memstore.MaxLookups)); !errors.Is(err, gm.ErrStoreFull) {
		t.Fatalf("查詢滿了：要 ErrStoreFull，得到 %v", err)
	}
	for i := range memstore.MaxRecords {
		if _, err := a.Append(ctx, cmd(i)); err != nil {
			t.Fatalf("查詢滿了之後第 %d 筆指令：%v（查詢吃掉了指令的額度）", i+1, err)
		}
	}
	if _, err := a.Append(ctx, cmd(memstore.MaxRecords)); !errors.Is(err, gm.ErrStoreFull) {
		t.Fatalf("指令滿了：要 ErrStoreFull，得到 %v", err)
	}
	all, err := a.List(ctx, gm.Filter{})
	if err != nil || len(all) != memstore.MaxLookups+memstore.MaxRecords {
		t.Fatalf("要 %d 筆，得到 %d、%v", memstore.MaxLookups+memstore.MaxRecords, len(all), err)
	}
	if err := gm.VerifyChain(all); err != nil {
		t.Fatalf("查詢與指令在同一條鏈上：%v", err)
	}
	b := memstore.NewAudit()
	for i := range memstore.MaxRecords {
		if _, err := b.Append(ctx, cmd(i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Append(ctx, lookup(0)); err != nil {
		t.Fatalf("指令滿了之後查詢：%v（指令吃掉了查詢的額度）", err)
	}
}
