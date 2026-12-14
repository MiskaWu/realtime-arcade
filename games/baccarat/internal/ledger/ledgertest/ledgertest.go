// Package ledgertest 是帳本的契約測試（game-rules §6 的保證 (1)–(6) 與定理 A–C）：記憶體版與之後的真帳本跑同一套。
package ledgertest

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// Target 是受測的帳本。
type Target interface {
	ledger.Ledger
	ledger.Adjuster
	ledger.Auditor
}

// Run 對 open 開出來的帳本跑整套契約；每一項各開一本空的帳。
func Run(t *testing.T, open func(t *testing.T) Target) {
	t.Helper()
	for _, c := range []struct {
		name string
		run  func(e *env)
	}{
		{"發積分只發一次", grantOnce},
		{"入座發積分也只發一次，離座不動餘額", seatOnce},
		{"保證1 被拒的交易沒有任何效果", atomic},
		{"保證2 同一個鍵只生效一次", idempotent},
		{"保證3 餘額不足整筆拒絕", insufficient},
		{"保證4 關閉託管", escrowClosed},
		{"保證5 依局列出已生效的注", roundBets},
		{"保證6 依種類加總", kinds},
		{"每注只了結一次", closeOnce},
		{"不合規定的內容", invalid},
		{"任意順序、重複、亂序、重送", anyOrder},
		{"同時送：扣款不會超過餘額", concurrentBets},
		{"同時送：結算與退款只有一個生效", concurrentClose},
		{"同時送：關閉託管與在途的扣款互斥", concurrentEscrow},
		{"GM 調整：補發與扣回", adjustBasics},
		{"GM 調整：同一個鍵只生效一次", adjustIdempotent},
		{"GM 調整：餘額不足是確定結果", adjustInsufficient},
		{"GM 調整：上限", adjustLimit},
		{"GM 調整：沒有帳戶", adjustNoAccount},
		{"GM 調整：不合規定的內容不留紀錄", adjustInvalid},
		{"GM 調整：上限是確定結果，判斷在沒有帳戶之後、餘額不足之前", adjustCap},
		{"同時送：GM 調整同一個鍵只生效一次、扣回不會超過餘額", concurrentAdjust},
		{"GM 調整：新鍵數到了上限不留紀錄，被拒的鍵也算、重送不算", adjustKeys},
		{"同時送：GM 調整的上限與新鍵數上限不會被並行突破", concurrentCap},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(&env{T: t, Target: open(t)})
		})
	}
}

type env struct {
	*testing.T
	Target
}

func (e *env) want(what string, got, want error) {
	e.Helper()
	if !errors.Is(got, want) {
		e.Fatalf("%s：得到 %v，應為 %v", what, got, want)
	}
}

func (e *env) ok(what string, err error) {
	e.Helper()
	if err != nil {
		e.Fatalf("%s：%v", what, err)
	}
}

func must[V any](e *env) func(V, error) V {
	return func(v V, err error) V {
		e.Helper()
		e.ok("讀帳本", err)
		return v
	}
}

func (e *env) balance(p ledger.PlayerID) int64 {
	e.Helper()
	return must[int64](e)(e.Balance(e.Context(), p))
}

// state 是帳本對外看得到的全部狀態，用來斷言「沒有任何效果」。
func (e *env) state(players []ledger.PlayerID, rounds []ledger.RoundID) string {
	e.Helper()
	ctx := e.Context()
	var s strings.Builder
	fmt.Fprintf(&s, "H=%d G=%d R=%d A=%d 忘掉的局=%v", must[int64](e)(e.House(ctx)), must[int64](e)(e.Granted(ctx)), must[int64](e)(e.Retired(ctx)),
		must[int64](e)(e.Adjusted(ctx)), must[ledger.Totals](e)(e.Forgotten(ctx)))
	for _, p := range players {
		fmt.Fprintf(&s, " W[%s]=%d", p, e.balance(p))
	}
	for _, r := range rounds {
		fmt.Fprintf(&s, " E[%s]=%d 託管中=%v 已生效=%v 合計=%v", r, must[int64](e)(e.Escrow(ctx, r)),
			must[[]ledger.Bet](e)(e.OpenBets(ctx, r)), must[[]ledger.Bet](e)(e.RoundBets(ctx, r)), must[ledger.Totals](e)(e.RoundTotals(ctx, r)))
	}
	return s.String()
}

// invariants 斷言定理 A–C，以及帳戶、注的清單、依種類的合計三者互相對得上。
func (e *env) invariants(players []ledger.PlayerID, rounds []ledger.RoundID) {
	e.Helper()
	ctx := e.Context()
	granted := must[int64](e)(e.Granted(ctx)) + must[int64](e)(e.Adjusted(ctx)) // GM 調整的淨額和發放一樣是從外面進來的積分
	house := must[int64](e)(e.House(ctx))
	retired := must[int64](e)(e.Retired(ctx))
	var wallets, escrows, wantHouse, wantWallets int64
	for _, p := range players {
		w := e.balance(p)
		if w < 0 {
			e.Fatalf("玩家 %s 的餘額 %d 是負的", p, w)
		}
		wallets += w
	}
	for _, r := range rounds {
		escrow := must[int64](e)(e.Escrow(ctx, r))
		escrows += escrow
		all, open := must[[]ledger.Bet](e)(e.RoundBets(ctx, r)), must[[]ledger.Bet](e)(e.OpenBets(ctx, r))
		var staked, inEscrow int64
		for _, b := range all {
			staked += b.Stake
		}
		for _, b := range open {
			inEscrow += b.Stake
			if !slices.Contains(all, b) {
				e.Fatalf("局 %s 託管中的 %v 不在已生效的清單裡", r, b)
			}
		}
		k := must[ledger.Totals](e)(e.RoundTotals(ctx, r))
		if bet := k[sim.KindBet]; bet.Count != int64(len(all)) || bet.Stake != staked || closedCount(k) != int64(len(all)-len(open)) || escrow != inEscrow {
			e.Fatalf("局 %s 對不上：託管 %d、託管中的注合計 %d、已生效 %d 筆共 %d、依種類 %v", r, escrow, inEscrow, len(all), staked, k)
		}
		h, w := flows(k)
		wantHouse, wantWallets = wantHouse+h, wantWallets+w
	}
	// 忘掉的局（只留最近的帳時）每一注都了結了；它們的合計照樣要對得上莊家與玩家。
	gone := must[ledger.Totals](e)(e.Forgotten(ctx))
	if closedCount(gone) != gone[sim.KindBet].Count {
		e.Fatalf("忘掉的局還有沒了結的注：%v", gone)
	}
	h, w := flows(gone)
	wantHouse, wantWallets = wantHouse+h, wantWallets+w
	if wallets+escrows+house+retired != granted {
		e.Fatalf("不守恆：玩家 %d + 託管 %d + 莊家 %d + 移出帳本 %d ≠ 發過的加 GM 調整 %d", wallets, escrows, house, retired, granted)
	}
	if house != wantHouse || wallets+retired != granted+wantWallets {
		e.Fatalf("莊家 %d、玩家合計 %d，照依種類的合計應為 %d、%d", house, wallets, wantHouse, granted+wantWallets)
	}
}

// closedCount 是了結的筆數：輸、和局退本金、派彩、作廢退款。
func closedCount(k ledger.Totals) int64 {
	return k[sim.KindLose].Count + k[sim.KindPush].Count + k[sim.KindPayout].Count + k[sim.KindRefund].Count
}

// flows 是這些合計讓莊家與玩家各淨增多少（§6 的分錄表）。
func flows(k ledger.Totals) (house, wallets int64) {
	bet, lose, push, pay, refund := k[sim.KindBet], k[sim.KindLose], k[sim.KindPush], k[sim.KindPayout], k[sim.KindRefund]
	return lose.Stake - pay.Win, push.Stake + pay.Stake + pay.Win + refund.Stake - bet.Stake
}

func bet(p ledger.PlayerID, id ledger.BetID, r ledger.RoundID, a rules.Area, stake int64) ledger.Bet {
	return ledger.Bet{Ref: ledger.Ref{Player: p, Bet: id}, Round: r, Area: a, Stake: stake}
}

func closing(b ledger.Bet, s sim.Settlement) ledger.Close {
	return ledger.Close{Ref: b.Ref, Round: b.Round, Settlement: s}
}

func (e *env) settle(b ledger.Bet, o rules.Outcome) ledger.Close {
	e.Helper()
	s, err := sim.Settle(b.Area, b.Stake, o)
	e.ok("結算函式", err)
	return closing(b, s)
}

func (e *env) refund(b ledger.Bet) ledger.Close {
	e.Helper()
	s, err := sim.Refund(b.Stake)
	e.ok("退款函式", err)
	return closing(b, s)
}

func (e *env) grant(players ...ledger.PlayerID) {
	e.Helper()
	for _, p := range players {
		e.ok("發積分", e.Grant(e.Context(), p))
	}
}

func grantOnce(e *env) {
	ctx := e.Context()
	for range 3 {
		e.grant("a")
		if got := e.balance("a"); got != ledger.NewPlayerGrant {
			e.Fatalf("餘額 %d，應為 %d", got, ledger.NewPlayerGrant)
		}
	}
	// 輸光之後也不再發。
	b := bet("a", "1", "r", rules.AreaPlayer, ledger.NewPlayerGrant)
	e.ok("扣款", e.PlaceBet(ctx, b))
	e.ok("結算", e.CloseBet(ctx, e.settle(b, rules.BankerWins)))
	e.grant("a")
	if got := e.balance("a"); got != 0 {
		e.Fatalf("輸光之後又拿到 %d", got)
	}
	if got := e.balance("沒見過"); got != 0 {
		e.Fatalf("沒見過的玩家餘額 %d", got)
	}
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

func seatOnce(e *env) {
	ctx := e.Context()
	for range 3 {
		e.ok("入座", e.Seat(ctx, "a"))
		e.grant("a")
		if got := e.balance("a"); got != ledger.NewPlayerGrant {
			e.Fatalf("餘額 %d，應為 %d", got, ledger.NewPlayerGrant)
		}
	}
	b := bet("a", "1", "r", rules.AreaPlayer, 100)
	e.ok("扣款", e.PlaceBet(ctx, b))
	e.ok("離座", e.Unseat(ctx, "a"))
	e.ok("結算", e.CloseBet(ctx, e.settle(b, rules.BankerWins)))
	e.ok("再入座", e.Seat(ctx, "a"))
	if got := e.balance("a"); got != ledger.NewPlayerGrant-100 {
		e.Fatalf("離座再入座後餘額 %d，應為 %d", got, ledger.NewPlayerGrant-100)
	}
	e.ok("沒見過的玩家離座", e.Unseat(ctx, "沒見過"))
	e.want("空的玩家入座", e.Seat(ctx, ""), ledger.ErrInvalid)
	e.want("空的玩家離座", e.Unseat(ctx, ""), ledger.ErrInvalid)
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

func atomic(e *env) {
	ctx := e.Context()
	players, rounds := []ledger.PlayerID{"a", "b"}, []ledger.RoundID{"r", "s"}
	e.grant("a")
	b := bet("a", "1", "r", rules.AreaBanker, 100)
	e.ok("扣款", e.PlaceBet(ctx, b))
	e.ok("關閉託管", e.CloseEscrow(ctx, "s"))
	before := e.state(players, rounds)
	wrong := e.settle(b, rules.BankerWins)
	wrong.Settlement.Stake = 80
	for _, err := range []error{
		e.PlaceBet(ctx, bet("a", "2", "r", rules.AreaPlayer, 20_000)), // 餘額不足
		e.PlaceBet(ctx, bet("b", "1", "r", rules.AreaPlayer, 20)),     // 沒發過積分
		e.PlaceBet(ctx, bet("a", "3", "s", rules.AreaPlayer, 20)),     // 託管已關
		e.PlaceBet(ctx, bet("a", "1", "r", rules.AreaPlayer, 100)),    // 同鍵不同區
		e.CloseBet(ctx, wrong), // 本金不符
		e.CloseBet(ctx, e.refund(bet("a", "9", "r", rules.AreaPlayer, 20))),        // 沒有這一注
		e.CloseBet(ctx, e.refund(bet("a", "1", "s", rules.AreaBanker, 100))),       // 局號不符
		e.CloseBet(ctx, e.refund(bet("a", "2", "r", rules.AreaPlayer, 20_000))),    // 注被拒過
		e.CloseBet(ctx, closing(b, sim.Settlement{Kind: sim.KindBet, Stake: 100})), // 種類不對
	} {
		if err == nil {
			e.Fatal("應該被拒的交易成功了")
		}
	}
	if after := e.state(players, rounds); after != before {
		e.Fatalf("被拒的交易改了帳：\n前 %s\n後 %s", before, after)
	}
}

func idempotent(e *env) {
	ctx := e.Context()
	players, rounds := []ledger.PlayerID{"a"}, []ledger.RoundID{"r"}
	e.grant("a")
	b := bet("a", "1", "r", rules.AreaTie, 100)
	e.ok("扣款", e.PlaceBet(ctx, b))
	once := e.state(players, rounds)
	e.ok("重送扣款", e.PlaceBet(ctx, b))
	// 同一個鍵、不同的內容：拒絕，第一筆不變。
	for _, other := range []ledger.Bet{
		bet("a", "1", "r", rules.AreaTie, 120), bet("a", "1", "r", rules.AreaPlayer, 100), bet("a", "1", "q", rules.AreaTie, 100),
	} {
		e.want("同鍵不同內容的扣款", e.PlaceBet(ctx, other), ledger.ErrKeyConflict)
	}
	if got := e.state(players, rounds); got != once {
		e.Fatalf("重送改了帳：\n前 %s\n後 %s", once, got)
	}
	c := e.settle(b, rules.Tie)
	e.ok("派彩", e.CloseBet(ctx, c))
	once = e.state(players, rounds)
	e.ok("重送派彩", e.CloseBet(ctx, c))
	e.ok("了結之後重送扣款", e.PlaceBet(ctx, b))
	if got := e.state(players, rounds); got != once {
		e.Fatalf("重送改了帳：\n前 %s\n後 %s", once, got)
	}
	if got := e.balance("a"); got != ledger.NewPlayerGrant-100+900 {
		e.Fatalf("餘額 %d，應為 %d", got, ledger.NewPlayerGrant+800)
	}
}

func insufficient(e *env) {
	ctx := e.Context()
	e.grant("a")
	all := bet("a", "1", "r", rules.AreaPlayer, ledger.NewPlayerGrant)
	e.ok("押全部", e.PlaceBet(ctx, all))
	more := bet("a", "2", "r", rules.AreaPlayer, 20)
	e.want("餘額 0 再押", e.PlaceBet(ctx, more), ledger.ErrInsufficient)
	// 拒絕是這個鍵的確定結果：之後餘額夠了，重送仍是拒絕；新的鍵才會成功。
	e.ok("派彩", e.CloseBet(ctx, e.settle(all, rules.PlayerWins)))
	e.want("餘額夠了重送", e.PlaceBet(ctx, more), ledger.ErrInsufficient)
	e.want("被拒的鍵換內容", e.PlaceBet(ctx, bet("a", "2", "r", rules.AreaPlayer, 40)), ledger.ErrKeyConflict)
	e.ok("換新的鍵", e.PlaceBet(ctx, bet("a", "3", "r", rules.AreaPlayer, 20)))
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

func escrowClosed(e *env) {
	ctx := e.Context()
	e.grant("a")
	b1, b2 := bet("a", "1", "r", rules.AreaPlayer, 100), bet("a", "2", "r", rules.AreaBanker, 200)
	e.ok("扣款 1", e.PlaceBet(ctx, b1))
	e.ok("扣款 2", e.PlaceBet(ctx, b2))
	e.ok("關閉託管", e.CloseEscrow(ctx, "r"))
	e.ok("再關一次", e.CloseEscrow(ctx, "r"))
	late := bet("a", "3", "r", rules.AreaTie, 20)
	e.want("晚到的扣款", e.PlaceBet(ctx, late), ledger.ErrEscrowClosed)
	e.want("晚到的扣款重送", e.PlaceBet(ctx, late), ledger.ErrEscrowClosed)
	e.ok("已生效的扣款重送", e.PlaceBet(ctx, b1))
	e.ok("別的局不受影響", e.PlaceBet(ctx, bet("a", "4", "s", rules.AreaTie, 20)))
	if got := must[[]ledger.Bet](e)(e.OpenBets(ctx, "r")); !slices.Equal(got, []ledger.Bet{b1, b2}) {
		e.Fatalf("託管中的注 %v", got)
	}
	e.ok("退 1", e.CloseBet(ctx, e.refund(b1)))
	if got := must[[]ledger.Bet](e)(e.OpenBets(ctx, "r")); !slices.Equal(got, []ledger.Bet{b2}) {
		e.Fatalf("退一注之後，託管中的注 %v", got)
	}
	e.ok("退 2", e.CloseBet(ctx, e.refund(b2)))
	if got := must[int64](e)(e.Escrow(ctx, "r")); got != 0 {
		e.Fatalf("全部退完，託管 %d", got)
	}
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r", "s"})
}

func roundBets(e *env) {
	ctx := e.Context()
	e.grant("a", "b")
	settled, refunded, open := bet("a", "1", "r", rules.AreaPlayer, 100), bet("b", "1", "r", rules.AreaBanker, 60), bet("b", "2", "r", rules.AreaTie, 20)
	for _, b := range []ledger.Bet{settled, refunded, open, bet("a", "2", "s", rules.AreaTie, 20)} {
		e.ok("扣款", e.PlaceBet(ctx, b))
	}
	e.want("被拒的扣款", e.PlaceBet(ctx, bet("a", "3", "r", rules.AreaTie, 20_000)), ledger.ErrInsufficient)
	e.ok("結算", e.CloseBet(ctx, e.settle(settled, rules.PlayerWins)))
	e.ok("退款", e.CloseBet(ctx, e.refund(refunded)))
	got := must[[]ledger.Bet](e)(e.RoundBets(ctx, "r"))
	if !slices.Equal(got, []ledger.Bet{settled, refunded, open}) { // 含區
		e.Fatalf("這局已生效的注 %v", got)
	}
	if got := must[[]ledger.Bet](e)(e.RoundBets(ctx, "沒有這局")); len(got) != 0 {
		e.Fatalf("沒有的局列出 %v", got)
	}
}

func kinds(e *env) {
	ctx := e.Context()
	e.grant("a")
	win, lose, push, refund := bet("a", "1", "r", rules.AreaTie, 20), bet("a", "2", "r", rules.AreaPlayer, 40),
		bet("a", "3", "r", rules.AreaPlayer, 80), bet("a", "4", "r", rules.AreaPlayer, 160)
	for _, b := range []ledger.Bet{win, lose, push, refund} {
		e.ok("扣款", e.PlaceBet(ctx, b))
	}
	for _, c := range []ledger.Close{e.settle(win, rules.Tie), e.settle(lose, rules.BankerWins), e.settle(push, rules.Tie), e.refund(refund)} {
		e.ok("了結", e.CloseBet(ctx, c))
		e.ok("重送", e.CloseBet(ctx, c))
	}
	want := ledger.Totals{
		sim.KindBet: {Count: 4, Stake: 300}, sim.KindPayout: {Count: 1, Stake: 20, Win: 160}, sim.KindLose: {Count: 1, Stake: 40},
		sim.KindPush: {Count: 1, Stake: 80}, sim.KindRefund: {Count: 1, Stake: 160}, // 和局退注與純退款分得出來
	}
	if got := must[ledger.Totals](e)(e.RoundTotals(ctx, "r")); got != want {
		e.Fatalf("依種類 %v，應為 %v", got, want)
	}
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

func closeOnce(e *env) {
	ctx := e.Context()
	players, rounds := []ledger.PlayerID{"a"}, []ledger.RoundID{"r"}
	e.grant("a")
	// 和局退注與純退款的分錄完全相同，只差種類：先到的那一個生效，另一個拒絕。
	for i, order := range [][2]int{{0, 1}, {1, 0}, {0, 2}, {2, 0}, {1, 2}, {2, 1}} {
		b := bet("a", ledger.BetID(strconv.Itoa(i)), "r", rules.AreaPlayer, 100)
		choices := [3]ledger.Close{e.settle(b, rules.Tie), e.refund(b), e.settle(b, rules.PlayerWins)}
		first, second := choices[order[0]], choices[order[1]]
		e.want("先於扣款到的了結", e.CloseBet(ctx, first), ledger.ErrUnknownBet)
		e.ok("扣款", e.PlaceBet(ctx, b))
		e.ok("第一次了結", e.CloseBet(ctx, first))
		before := e.state(players, rounds)
		e.want("第二次了結", e.CloseBet(ctx, second), ledger.ErrKeyConflict)
		e.ok("重送第一次", e.CloseBet(ctx, first))
		if after := e.state(players, rounds); after != before {
			e.Fatalf("第二次了結改了帳：\n前 %s\n後 %s", before, after)
		}
	}
	e.invariants(players, rounds)
}

func invalid(e *env) {
	ctx := e.Context()
	e.grant("a")
	for _, b := range []ledger.Bet{
		bet("", "1", "r", rules.AreaPlayer, 20), bet("a", "", "r", rules.AreaPlayer, 20), bet("a", "1", "", rules.AreaPlayer, 20),
		bet("a/b", "1", "r", rules.AreaPlayer, 20), bet("a", "1/2", "r", rules.AreaPlayer, 20),
		bet("a", "1", "r", 0, 20), bet("a", "1", "r", 4, 20),
		bet("a", "1", "r", rules.AreaPlayer, 0), bet("a", "1", "r", rules.AreaPlayer, -20),
	} {
		e.want(fmt.Sprintf("扣款 %+v", b), e.PlaceBet(ctx, b), ledger.ErrInvalid)
	}
	b := bet("a", "1", "r", rules.AreaPlayer, 100) // 不合規定的沒有記錄，同一個鍵還能用
	e.ok("扣款", e.PlaceBet(ctx, b))
	for _, s := range []sim.Settlement{
		{},
		{Kind: sim.KindBet, Stake: 100},
		{Kind: 99, Stake: 100},
		{Kind: sim.KindLose, Stake: 80},
		{Kind: sim.KindLose, Stake: 100, Win: 1},
		{Kind: sim.KindRefund, Stake: 100, Win: 1},
		{Kind: sim.KindPayout, Stake: 100},
		{Kind: sim.KindPayout, Stake: 100, Win: -100},
	} {
		e.want(fmt.Sprintf("了結 %+v", s), e.CloseBet(ctx, closing(b, s)), ledger.ErrInvalid)
	}
	e.ok("了結", e.CloseBet(ctx, e.refund(b)))
	e.want("空的玩家", e.Grant(ctx, ""), ledger.ErrInvalid)
	e.want("空的局", e.CloseEscrow(ctx, ""), ledger.ErrInvalid)
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

// rng 是 splitmix64（全 repo 不用 math/rand）。
type rng uint64

func (r *rng) n(k int) int {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return int((z ^ (z >> 31)) % uint64(k))
}

// anyOrder 是性質測試：從很小的一池鍵裡隨機送扣款、結算、退款、關閉託管與 GM 調整，鍵會一再重複、內容有時不同、了結可能先到。
// 每一步都斷言不變量（含 GM 調整的守恆式），並斷言同一筆交易的確定結果之後不會變。固定種子 20 個加一個隨機種子，失敗時印出種子。
func anyOrder(e *env) {
	ctx := e.Context()
	var random [8]byte
	_, _ = rand.Read(random[:]) // Go 1.24 起不會回錯誤
	const fixed = 20
	seeds := make([]uint64, 1, 1+fixed)
	seeds[0] = binary.BigEndian.Uint64(random[:])
	for i := range uint64(fixed) {
		seeds = append(seeds, i+1)
	}
	var players []ledger.PlayerID
	var rounds []ledger.RoundID
	for n, seed := range seeds {
		r := rng(seed)
		mine := []ledger.PlayerID{ledger.PlayerID(fmt.Sprintf("p%d", n)), ledger.PlayerID(fmt.Sprintf("q%d", n))}
		myRounds := []ledger.RoundID{ledger.RoundID(fmt.Sprintf("r%d", n)), ledger.RoundID(fmt.Sprintf("s%d", n))}
		players, rounds = append(players, mine...), append(rounds, myRounds...)
		e.grant(mine...)
		bets, closes := map[ledger.Bet]error{}, map[ledger.Close]error{}
		closedBy := map[ledger.Ref]ledger.Close{}
		type outcome struct {
			balance int64
			err     error
		}
		adjusts := map[ledger.Adjustment]outcome{}
		adjustedBy := map[string]ledger.Adjustment{}
		for step := range 200 {
			b := bet(mine[r.n(2)], ledger.BetID(strconv.Itoa(r.n(12))), myRounds[r.n(2)], rules.Area(1+r.n(3)), int64(1000*(1+r.n(3))))
			what := fmt.Sprintf("種子 %#x 第 %d 步", seed, step)
			switch op := r.n(24); {
			case op >= 20:
				a := adjust(fmt.Sprintf("g%d-%d", n, r.n(6)), mine[r.n(2)], []int64{500, -500, 3_000, -8_000}[r.n(4)])
				got, err := e.Adjust(ctx, a, nil)
				if !oneOf(err, nil, ledger.ErrInsufficient, ledger.ErrKeyConflict) {
					e.Fatalf("%s：GM 調整 %+v 得到 %v", what, a, err)
				}
				if first, seen := adjusts[a]; seen && (reason(err) != reason(first.err) || got != first.balance) {
					e.Fatalf("%s：重送 GM 調整 %+v 得到 %d %v，第一次是 %d %v", what, a, got, err, first.balance, first.err)
				}
				adjusts[a] = outcome{got, err}
				if prev, done := adjustedBy[a.Key]; done && !errors.Is(err, ledger.ErrKeyConflict) && prev != a {
					e.Fatalf("%s：同一個 GM 鍵接受了兩種內容：%+v、%+v", what, prev, a)
				}
				if !errors.Is(err, ledger.ErrKeyConflict) {
					adjustedBy[a.Key] = a
				}
			case op < 9:
				err := e.PlaceBet(ctx, b)
				if !oneOf(err, nil, ledger.ErrInsufficient, ledger.ErrEscrowClosed, ledger.ErrKeyConflict) {
					e.Fatalf("%s：扣款 %v 得到 %v", what, b, err)
				}
				if first, seen := bets[b]; seen && reason(err) != reason(first) {
					e.Fatalf("%s：重送扣款 %v 得到 %v，第一次是 %v", what, b, err, first)
				}
				bets[b] = err
			case op < 19:
				c := e.refund(b)
				if r.n(3) > 0 {
					c = e.settle(b, rules.Outcome(1+r.n(3)))
				}
				err := e.CloseBet(ctx, c)
				if !oneOf(err, nil, ledger.ErrUnknownBet, ledger.ErrKeyConflict, ledger.ErrInvalid) {
					e.Fatalf("%s：了結 %v 得到 %v", what, c, err)
				}
				if first, seen := closes[c]; seen && first == nil && err != nil {
					e.Fatalf("%s：重送了結 %v 得到 %v，第一次成功", what, c, err)
				}
				closes[c] = err
				if prev, done := closedBy[c.Ref]; err == nil && done && prev != c {
					e.Fatalf("%s：同一注了結了兩次：%v、%v", what, prev, c)
				}
				if err == nil {
					closedBy[c.Ref] = c
				}
			case step > 120:
				e.ok("關閉託管", e.CloseEscrow(ctx, b.Round))
			}
			e.invariants(players, rounds)
		}
	}
}

// reason 取出拒絕的原因，去掉包在外面的說明，才能互相比較。
func reason(err error) string {
	for _, r := range []error{
		ledger.ErrInsufficient, ledger.ErrEscrowClosed, ledger.ErrKeyConflict, ledger.ErrUnknownBet, ledger.ErrInvalid, ledger.ErrNoAccount, ledger.ErrLimit,
	} {
		if errors.Is(err, r) {
			return r.Error()
		}
	}
	return fmt.Sprint(err)
}

func oneOf(err error, want ...error) bool {
	return slices.ContainsFunc(want, func(w error) bool { return errors.Is(err, w) })
}

// together 讓 n 個 goroutine 同時開始跑 f，等全部跑完。
func together(n int, f func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			f(i)
		})
	}
	close(start)
	wg.Wait()
}

func concurrentBets(e *env) {
	ctx := e.Context()
	e.grant("a")
	errs := make([]error, 40)
	together(len(errs), func(i int) { // 20 個鍵各送兩次，餘額只夠 5 筆
		errs[i] = e.PlaceBet(ctx, bet("a", ledger.BetID(strconv.Itoa(i/2)), "r", rules.AreaPlayer, 2_000))
	})
	for i := 0; i < len(errs); i += 2 {
		if reason(errs[i]) != reason(errs[i+1]) || !oneOf(errs[i], nil, ledger.ErrInsufficient) {
			e.Fatalf("鍵 %d 兩次的結果：%v、%v", i/2, errs[i], errs[i+1])
		}
	}
	if got := must[[]ledger.Bet](e)(e.RoundBets(ctx, "r")); len(got) != 5 || e.balance("a") != 0 {
		e.Fatalf("生效 %d 筆、餘額 %d，應為 5 筆、0", len(got), e.balance("a"))
	}
	e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
}

func concurrentClose(e *env) {
	ctx := e.Context()
	e.grant("a")
	for i := range 50 {
		b := bet("a", ledger.BetID(strconv.Itoa(i)), "r", rules.AreaPlayer, 100)
		e.ok("扣款", e.PlaceBet(ctx, b))
		choices := [3]ledger.Close{e.settle(b, rules.PlayerWins), e.settle(b, rules.Tie), e.refund(b)}
		var errs [12]error
		together(len(errs), func(k int) { errs[k] = e.CloseBet(ctx, choices[k%3]) })
		var won [3]bool
		for k, err := range errs {
			if !oneOf(err, nil, ledger.ErrKeyConflict) {
				e.Fatalf("第 %d 注：%v", i, err)
			}
			won[k%3] = won[k%3] || err == nil
		}
		for k, err := range errs { // 生效的那一種每次都回成功，另外兩種每次都被拒
			if (err == nil) != won[k%3] {
				e.Fatalf("第 %d 注：同樣的內容有時成功有時被拒：%v", i, errs)
			}
		}
		if n := count(won[:]); n != 1 {
			e.Fatalf("第 %d 注有 %d 種了結生效，應為 1", i, n)
		}
		e.invariants([]ledger.PlayerID{"a"}, []ledger.RoundID{"r"})
	}
}

func count(bs []bool) (n int) {
	for _, b := range bs {
		if b {
			n++
		}
	}
	return n
}

func concurrentEscrow(e *env) {
	ctx := e.Context()
	for i := range 100 {
		p, r := ledger.PlayerID(fmt.Sprint("p", i)), ledger.RoundID(fmt.Sprint("r", i))
		e.grant(p)
		var listed []ledger.Bet
		var listErr error
		errs := make([]error, 16)
		together(len(errs)+1, func(k int) {
			if k < len(errs) {
				errs[k] = e.PlaceBet(ctx, bet(p, ledger.BetID(strconv.Itoa(k)), r, rules.AreaPlayer, 20))
				return
			}
			if listErr = e.CloseEscrow(ctx, r); listErr == nil {
				listed, listErr = e.RoundBets(ctx, r)
			}
		})
		e.ok("關閉託管並列出", listErr)
		accepted := 0
		for _, err := range errs {
			if !oneOf(err, nil, ledger.ErrEscrowClosed) {
				e.Fatalf("局 %s：%v", r, err)
			}
			if err == nil {
				accepted++
			}
		}
		// 關閉之後列出的就是最後的名單：沒有任何扣款在那之後才生效。
		final := must[[]ledger.Bet](e)(e.RoundBets(ctx, r))
		if !slices.Equal(listed, final) || len(final) != accepted {
			e.Fatalf("局 %s：關閉當下 %d 筆、最後 %d 筆、回覆成功 %d 筆", r, len(listed), len(final), accepted)
		}
		for _, b := range final {
			e.ok("退款", e.CloseBet(context.WithoutCancel(ctx), e.refund(b)))
		}
		if got := e.balance(p); got != ledger.NewPlayerGrant {
			e.Fatalf("局 %s 全退之後餘額 %d", r, got)
		}
	}
}

// adjust 是一筆 GM 調整。
func adjust(key string, p ledger.PlayerID, amount int64) ledger.Adjustment {
	return ledger.Adjustment{Key: key, Player: p, Amount: amount, Note: "原因 " + key}
}

// adjusted 斷言 GM 調整生效、回傳的調整後餘額是 want。
func (e *env) adjusted(what string, a ledger.Adjustment, want int64) {
	e.Helper()
	got, err := e.Adjust(e.Context(), a, nil)
	e.ok(what, err)
	if got != want {
		e.Fatalf("%s：回傳的餘額 %d，應為 %d", what, got, want)
	}
}

// refused 斷言 GM 調整被拒、原因是 want。
func (e *env) refused(what string, a ledger.Adjustment, want error) {
	e.Helper()
	_, err := e.Adjust(e.Context(), a, nil)
	e.want(what, err, want)
}

func adjustBasics(e *env) {
	ctx := e.Context()
	players, rounds := []ledger.PlayerID{"a", "b"}, []ledger.RoundID{"r"}
	e.grant(players...)
	e.adjusted("補發", adjust("k1", "a", 500), ledger.NewPlayerGrant+500)
	e.adjusted("扣回", adjust("k2", "a", -300), ledger.NewPlayerGrant+200)
	if got := e.balance("a"); got != ledger.NewPlayerGrant+200 {
		e.Fatalf("餘額 %d，應為 %d", got, ledger.NewPlayerGrant+200)
	}
	if got := must[int64](e)(e.Adjusted(ctx)); got != 200 {
		e.Fatalf("GM 調整的淨額 %d，應為 200", got)
	}
	// 託管中的注不算：押了 10,000 之後只剩 200 可以扣。
	b := bet("a", "1", "r", rules.AreaPlayer, ledger.NewPlayerGrant)
	e.ok("扣款", e.PlaceBet(ctx, b))
	e.refused("扣回超過錢包（不算託管）", adjust("k3", "a", -201), ledger.ErrInsufficient)
	e.adjusted("扣到 0", adjust("k4", "a", -200), 0)
	// GM 的鍵和注的鍵是不同的命名空間：同樣叫 1 也互不影響。
	e.adjusted("和注同名的 GM 鍵", adjust("1", "a", 50), 50)
	e.ok("結算", e.CloseBet(ctx, e.settle(b, rules.PlayerWins)))
	e.adjusted("另一位玩家", adjust("k5", "b", -ledger.NewPlayerGrant), 0)
	if got := must[int64](e)(e.Adjusted(ctx)); got != 50-ledger.NewPlayerGrant { // +500 −300 −200 +50 −10,000
		e.Fatalf("GM 調整的淨額 %d", got)
	}
	e.invariants(players, rounds)
}

func adjustIdempotent(e *env) {
	ctx := e.Context()
	players, rounds := []ledger.PlayerID{"a", "b"}, []ledger.RoundID{"r"}
	e.grant(players...)
	a := adjust("k", "a", 500)
	e.adjusted("補發", a, ledger.NewPlayerGrant+500)
	e.ok("扣款", e.PlaceBet(ctx, bet("a", "1", "r", rules.AreaPlayer, 100)))
	once := e.state(players, rounds)
	// 重送回同一個結果，連當時的調整後餘額也一樣；帳不動。
	e.adjusted("重送", a, ledger.NewPlayerGrant+500)
	other := a
	other.Note = "另一個原因"
	for _, x := range []ledger.Adjustment{adjust("k", "a", 400), adjust("k", "a", -500), adjust("k", "b", 500), other} {
		e.refused(fmt.Sprintf("同鍵不同內容 %+v", x), x, ledger.ErrKeyConflict)
	}
	if got := e.state(players, rounds); got != once {
		e.Fatalf("重送改了帳：\n前 %s\n後 %s", once, got)
	}
	e.invariants(players, rounds)
}

func adjustInsufficient(e *env) {
	ctx := e.Context()
	players := []ledger.PlayerID{"a"}
	e.grant(players...)
	over := adjust("k", "a", -ledger.NewPlayerGrant-1)
	before := e.state(players, nil)
	e.refused("扣回超過餘額", over, ledger.ErrInsufficient)
	if got := e.state(players, nil); got != before {
		e.Fatalf("被拒的扣回改了帳：\n前 %s\n後 %s", before, got)
	}
	// 拒絕是這個鍵的確定結果：之後餘額夠了，重送仍是拒絕；新的鍵才會成功。
	e.adjusted("補發", adjust("k2", "a", 5), ledger.NewPlayerGrant+5)
	e.refused("餘額夠了重送", over, ledger.ErrInsufficient)
	e.refused("被拒的鍵換內容", adjust("k", "a", -1), ledger.ErrKeyConflict)
	e.adjusted("扣到剛好 0", adjust("k3", "a", -ledger.NewPlayerGrant-5), 0)
	if got := must[int64](e)(e.Adjusted(ctx)); got != -ledger.NewPlayerGrant {
		e.Fatalf("GM 調整的淨額 %d，應為 %d", got, -ledger.NewPlayerGrant)
	}
	e.invariants(players, nil)
}

func adjustLimit(e *env) {
	players := []ledger.PlayerID{"a"}
	e.grant(players...)
	room := int64(ledger.MaxAdjustedBalance - ledger.NewPlayerGrant)
	over := adjust("k", "a", room+1)
	before := e.state(players, nil)
	e.refused("補發後超過上限", over, ledger.ErrLimit)
	if got := e.state(players, nil); got != before {
		e.Fatalf("被拒的補發改了帳：\n前 %s\n後 %s", before, got)
	}
	e.adjusted("補到剛好上限", adjust("k2", "a", room), ledger.MaxAdjustedBalance)
	e.refused("在上限再補 1", adjust("k3", "a", 1), ledger.ErrLimit)
	e.adjusted("在上限扣回", adjust("k4", "a", -1_000), ledger.MaxAdjustedBalance-1_000)
	// 確定結果：餘額降下來之後重送仍是超過上限。
	e.refused("餘額降了重送", over, ledger.ErrLimit)
	e.refused("在上限時被拒的鍵重送", adjust("k3", "a", 1), ledger.ErrLimit)
	e.invariants(players, nil)
}

func adjustNoAccount(e *env) {
	ctx := e.Context()
	a := adjust("k", "unseen", 500)
	e.refused("沒有帳戶", a, ledger.ErrNoAccount)
	if got := e.balance("unseen"); got != 0 {
		e.Fatalf("沒有帳戶的玩家餘額 %d", got)
	}
	if g := must[int64](e)(e.Granted(ctx)); g != 0 {
		e.Fatalf("GM 調整替沒來過的玩家開了戶：發出 %d", g)
	}
	// 確定結果：玩家之後進來了，重送仍是沒有帳戶；新的鍵才會生效。
	e.grant("unseen")
	e.refused("開戶之後重送", a, ledger.ErrNoAccount)
	e.adjusted("新的鍵", adjust("k2", "unseen", 500), ledger.NewPlayerGrant+500)
	e.invariants([]ledger.PlayerID{"unseen"}, nil)
}

func adjustInvalid(e *env) {
	players := []ledger.PlayerID{"a"}
	e.grant(players...)
	before := e.state(players, nil)
	long := strings.Repeat("k", ledger.MaxAdjustKeyBytes+1)
	for _, a := range []ledger.Adjustment{
		adjust("k", "a", 0),
		adjust("k", "a", ledger.MaxAdjustAmount+1),
		adjust("k", "a", -ledger.MaxAdjustAmount-1),
		adjust("k", "a", -1<<63),
		{Key: "k", Player: "a", Amount: 1, Note: ""},
		{Key: "k", Player: "a", Amount: 1, Note: " \t\n　"},                 // 只有空白（含全形空白）等於沒寫原因
		{Key: "k", Player: "a", Amount: 1, Note: strings.Repeat("字", 167)}, // 501 位元組
		{Key: "k", Player: "a", Amount: 1, Note: "\xff"},
		adjust("", "a", 1), adjust("gm/k", "a", 1), adjust("k k", "a", 1), adjust(long, "a", 1),
		adjust("k", "", 1), adjust("k", "a/b", 1), adjust("k", "玩家", 1), adjust("k", ledger.PlayerID(long), 1),
	} {
		e.refused(fmt.Sprintf("不合規定 %+v", a), a, ledger.ErrInvalid)
	}
	if got := e.state(players, nil); got != before {
		e.Fatalf("不合規定的調整改了帳：\n前 %s\n後 %s", before, got)
	}
	// 沒有留紀錄：同一個鍵送合法的內容會生效；邊界上的值都合法（附註剛好 500 位元組）。
	e.adjusted("同一個鍵送合法內容", ledger.Adjustment{Key: "k", Player: "a", Amount: 1, Note: strings.Repeat("字", 166) + "xx"}, ledger.NewPlayerGrant+1)
	e.adjusted("最長的鍵", adjust(strings.Repeat("k", ledger.MaxAdjustKeyBytes), "a", -1), ledger.NewPlayerGrant)
	e.adjusted("鍵的每一種字元", adjust("AZaz09._:-", "a", 1), ledger.NewPlayerGrant+1)
	e.invariants(players, nil)
}

func concurrentAdjust(e *env) {
	e.grant("a")
	type result struct {
		balance int64
		err     error
	}
	res := make([]result, 40)
	together(len(res), func(i int) { // 20 個鍵各送兩次，每筆扣 2,000，餘額只夠 5 筆
		b, err := e.Adjust(e.Context(), adjust(fmt.Sprint("k", i/2), "a", -2_000), nil)
		res[i] = result{b, err}
	})
	applied := 0
	for i := 0; i < len(res); i += 2 {
		x, y := res[i], res[i+1]
		if reason(x.err) != reason(y.err) || x.balance != y.balance || !oneOf(x.err, nil, ledger.ErrInsufficient) {
			e.Fatalf("鍵 %d 兩次的結果：%v、%v", i/2, x, y)
		}
		if x.err == nil {
			applied++
		}
	}
	if applied != 5 || e.balance("a") != 0 {
		e.Fatalf("生效 %d 筆、餘額 %d，應為 5 筆、0", applied, e.balance("a"))
	}
	e.invariants([]ledger.PlayerID{"a"}, nil)
}

// budget 是測試用的 GM 調整上限：單筆 perAdjust、生效的絕對值合計 total、新鍵數 maxKeys（0 表示不限）；
// 不看時間（時段由呼叫端的實作管）。刻意沒有鎖：帳本要在同一筆交易裡呼叫它，並行時在交易外呼叫會被 -race 抓到。
type budget struct {
	perAdjust, total, spent int64
	maxKeys, keys           int
}

func (b *budget) Allow(abs int64) bool { return abs <= b.perAdjust && b.spent+abs <= b.total }
func (b *budget) Spend(abs int64)      { b.spent += abs }

func (b *budget) TakeKey() bool {
	if b.maxKeys > 0 && b.keys >= b.maxKeys {
		return false
	}
	b.keys++
	return true
}

// GM 調整的新鍵數上限：時段內記下的新鍵到了上限，再來的新鍵回 ErrBusy、不留紀錄（同一個鍵稍後再送照常判斷）。
// 被拒的鍵（沒有帳戶、超過上限…）也算，因為它們留紀錄；重送已有的鍵回原結果、不算。
func adjustKeys(e *env) {
	ctx := e.Context()
	players := []ledger.PlayerID{"a"}
	e.grant(players...)
	caps := &budget{perAdjust: 1_000, total: 1_000, maxKeys: 2}
	if b, err := e.Adjust(ctx, adjust("k1", "a", 500), caps); err != nil || b != ledger.NewPlayerGrant+500 {
		e.Fatalf("第一把鍵：%d %v", b, err)
	}
	if _, err := e.Adjust(ctx, adjust("k2", "unseen", 5), caps); !errors.Is(err, ledger.ErrNoAccount) {
		e.Fatalf("沒有帳戶：%v", err)
	}
	before := e.state(players, nil)
	late := adjust("k3", "a", 100)
	if _, err := e.Adjust(ctx, late, caps); !errors.Is(err, ledger.ErrBusy) {
		e.Fatalf("時段內第三把新鍵：%v，應為 %v", err, ledger.ErrBusy)
	}
	if got := e.state(players, nil); got != before || caps.spent != 500 || caps.keys != 2 {
		e.Fatalf("新鍵數到了上限還動了帳或上限（合計 %d、鍵 %d）：\n前 %s\n後 %s", caps.spent, caps.keys, before, got)
	}
	if _, err := e.Adjust(ctx, adjust("k2", "unseen", 5), caps); !errors.Is(err, ledger.ErrNoAccount) || caps.keys != 2 {
		e.Fatalf("重送被拒過的鍵：%v，鍵 %d", err, caps.keys)
	}
	caps.keys = 0 // 時段過了
	if b, err := e.Adjust(ctx, late, caps); err != nil || b != ledger.NewPlayerGrant+600 || caps.spent != 600 || caps.keys != 1 {
		e.Fatalf("先前沒留紀錄的鍵再送：%d %v，合計 %d、鍵 %d", b, err, caps.spent, caps.keys)
	}
	e.invariants(players, nil)
}

// 同時送：GM 調整的上限在並行下照樣成立。50 把鍵同時送、每筆都在單筆上限內：生效的合計剛好到上限、不超過，
// 記下的新鍵剛好到新鍵數上限，其餘不留紀錄。budget 沒有鎖，帳本在交易外呼叫它時 -race 會紅。
func concurrentCap(e *env) {
	e.grant("a")
	caps := &budget{perAdjust: 100, total: 1_000, maxKeys: 20}
	errs := make([]error, 50)
	together(len(errs), func(i int) {
		_, errs[i] = e.Adjust(e.Context(), adjust(fmt.Sprint("k", i), "a", 100), caps)
	})
	var applied, capped, busy int
	for i, err := range errs {
		switch {
		case err == nil:
			applied++
		case errors.Is(err, ledger.ErrCap):
			capped++
		case errors.Is(err, ledger.ErrBusy):
			busy++
		default:
			e.Fatalf("鍵 %d：%v", i, err)
		}
	}
	if applied != 10 || capped != 10 || busy != 30 || caps.spent != 1_000 || caps.keys != 20 || e.balance("a") != ledger.NewPlayerGrant+1_000 {
		e.Fatalf("生效 %d、超過上限 %d、新鍵數到上限 %d，合計 %d、鍵 %d、餘額 %d；應為 10、10、30，1,000、20、%d",
			applied, capped, busy, caps.spent, caps.keys, e.balance("a"), ledger.NewPlayerGrant+1_000)
	}
	e.invariants([]ledger.PlayerID{"a"}, nil)
}

// GM 調整的上限（ADR-0006 決策 6）：判斷順序是不合規定、同鍵重送或衝突、沒有帳戶、上限、餘額不足、餘額上限；
// 超過上限是這個鍵的確定結果（之後上限放寬了重送也不會生效），被拒的不算進合計；沒給上限就不看。
func adjustCap(e *env) {
	ctx := e.Context()
	players := []ledger.PlayerID{"a"}
	e.grant(players...)
	caps := &budget{perAdjust: 1_000, total: 1_500}
	if _, err := e.Adjust(ctx, adjust("k0", "unseen", 5_000), caps); !errors.Is(err, ledger.ErrNoAccount) {
		e.Fatalf("沒有帳戶要先於上限：%v", err)
	}
	before := e.state(players, nil)
	over := adjust("k1", "a", 1_001)
	if _, err := e.Adjust(ctx, over, caps); !errors.Is(err, ledger.ErrCap) {
		e.Fatalf("單筆超過上限：%v，應為 %v", err, ledger.ErrCap)
	}
	if _, err := e.Adjust(ctx, adjust("k2", "a", -ledger.NewPlayerGrant-1), caps); !errors.Is(err, ledger.ErrCap) {
		e.Fatalf("超過上限要先於餘額不足：%v", err)
	}
	if got := e.state(players, nil); got != before || caps.spent != 0 {
		e.Fatalf("被拒的調整改了帳或算進合計（%d）：\n前 %s\n後 %s", caps.spent, before, got)
	}
	if b, err := e.Adjust(ctx, adjust("k3", "a", -800), caps); err != nil || b != ledger.NewPlayerGrant-800 || caps.spent != 800 {
		e.Fatalf("上限內的扣回：%d %v，合計 %d", b, err, caps.spent)
	}
	if _, err := e.Adjust(ctx, adjust("k4", "a", 800), caps); !errors.Is(err, ledger.ErrCap) {
		e.Fatalf("合計超過上限（800＋800）：%v", err)
	}
	// 重送生效過的鍵回原結果，不再算一次合計。
	if b, err := e.Adjust(ctx, adjust("k3", "a", -800), caps); err != nil || b != ledger.NewPlayerGrant-800 || caps.spent != 800 {
		e.Fatalf("重送生效過的鍵：%d %v，合計 %d", b, err, caps.spent)
	}
	// 上限內才看餘額：餘額不足不算進合計。
	wide := &budget{perAdjust: 1 << 40, total: 1 << 40}
	if _, err := e.Adjust(ctx, adjust("k5", "a", -ledger.NewPlayerGrant), wide); !errors.Is(err, ledger.ErrInsufficient) || wide.spent != 0 {
		e.Fatalf("上限內的扣回超過餘額：%v，合計 %d", err, wide.spent)
	}
	// 確定結果：上限放寬了重送仍是超過上限；內容不同是衝突。
	if _, err := e.Adjust(ctx, over, wide); !errors.Is(err, ledger.ErrCap) {
		e.Fatalf("上限放寬後重送：%v，應為 %v", err, ledger.ErrCap)
	}
	if _, err := e.Adjust(ctx, adjust("k1", "a", 1), wide); !errors.Is(err, ledger.ErrKeyConflict) {
		e.Fatalf("超過上限的鍵換內容：%v", err)
	}
	e.adjusted("沒給上限", adjust("k6", "a", 5_000), ledger.NewPlayerGrant-800+5_000)
	e.invariants(players, nil)
}
