package ledger_test

import (
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// entries 是測試用的帳本分錄紀錄。
type entries []ledger.Entry

func (e *entries) Posted(x ledger.Entry) { *e = append(*e, x) }

// 帳本在每筆交易生效的同一個操作內記一筆分錄（營運統計的帳本那一側，SPEC §6.3 的分錄種類表）：
// 押注是本金；輸是 0（不進任何帳本值，但算結果類）；和局退注、派彩是入帳總額；純退款是本金。
// 被拒的扣款、重送同一個交易鍵都不多記；新玩家的起始積分是調整，不記。
func TestLedgerJournal(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m := ledger.NewMemory()
	var got entries
	m.SetJournal(&got)
	const p ledger.PlayerID = "p1"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(m.Grant(ctx, p))
	bet := func(id ledger.BetID, round ledger.RoundID, area rules.Area, stake int64) ledger.Bet {
		return ledger.Bet{Ref: ledger.Ref{Player: p, Bet: id}, Round: round, Area: area, Stake: stake}
	}
	settle := func(b ledger.Bet, o rules.Outcome) ledger.Close {
		s, err := sim.Settle(b.Area, b.Stake, o)
		must(err)
		return ledger.Close{Ref: b.Ref, Round: b.Round, Settlement: s}
	}
	lose := bet("a1", "r1", rules.AreaPlayer, 100)
	push := bet("a2", "r1", rules.AreaBanker, 200)
	win := bet("a3", "r1", rules.AreaTie, 20)
	void := bet("a4", "r2", rules.AreaPlayer, 300)
	for _, b := range []ledger.Bet{lose, push, win, void} {
		must(m.PlaceBet(ctx, b))
	}
	must(m.PlaceBet(ctx, lose))                                 // 重送：不多記
	_ = m.PlaceBet(ctx, bet("a5", "r1", rules.AreaPlayer, 1e9)) // 餘額不足：被拒，不記
	must(m.CloseBet(ctx, settle(lose, rules.BankerWins)))
	must(m.CloseBet(ctx, settle(push, rules.Tie)))
	must(m.CloseBet(ctx, settle(win, rules.Tie)))
	must(m.CloseBet(ctx, settle(win, rules.Tie))) // 重送：不多記
	refund, err := sim.Refund(void.Stake)
	must(err)
	must(m.CloseBet(ctx, ledger.Close{Ref: void.Ref, Round: void.Round, Settlement: refund}))

	want := entries{
		{Ref: lose.Ref, Round: "r1", Area: rules.AreaPlayer, Kind: sim.KindBet, Amount: 100},
		{Ref: push.Ref, Round: "r1", Area: rules.AreaBanker, Kind: sim.KindBet, Amount: 200},
		{Ref: win.Ref, Round: "r1", Area: rules.AreaTie, Kind: sim.KindBet, Amount: 20},
		{Ref: void.Ref, Round: "r2", Area: rules.AreaPlayer, Kind: sim.KindBet, Amount: 300},
		{Ref: lose.Ref, Round: "r1", Area: rules.AreaPlayer, Kind: sim.KindLose, Amount: 0},
		{Ref: push.Ref, Round: "r1", Area: rules.AreaBanker, Kind: sim.KindPush, Amount: 200},
		{Ref: win.Ref, Round: "r1", Area: rules.AreaTie, Kind: sim.KindPayout, Amount: 180},
		{Ref: void.Ref, Round: "r2", Area: rules.AreaPlayer, Kind: sim.KindRefund, Amount: 300},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("帳本分錄\n得到 %+v\n要   %+v", got, want)
	}
}
