package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger/ledgertest"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// 記憶體版帳本（正式的上界）跑整套契約：七項保證、守恆、餘額不為負，重複、亂序、重送、併發下每注只結算一次，GM 調整每個鍵只生效一次。
func TestLedgerContract(t *testing.T) {
	t.Parallel()
	ledgertest.Run(t, func(*testing.T) ledgertest.Target { return ledger.NewMemory() })
}

// book 包一本帳與測試，讓上界的測試讀起來像一連串交易。
type book struct {
	t *testing.T
	*ledger.Memory
}

func newBook(t *testing.T, l ledger.Limits) *book {
	t.Helper()
	return &book{t: t, Memory: ledger.NewMemoryWithLimits(l)}
}

func (b *book) ok(what string, err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatalf("%s：%v", what, err)
	}
}

func (b *book) want(what string, err, want error) {
	b.t.Helper()
	if !errors.Is(err, want) {
		b.t.Fatalf("%s：得到 %v，應為 %v", what, err, want)
	}
}

func (b *book) bet(p ledger.PlayerID, id string, r ledger.RoundID, stake int64) ledger.Bet {
	return ledger.Bet{Ref: ledger.Ref{Player: p, Bet: ledger.BetID(id)}, Round: r, Area: rules.AreaBanker, Stake: stake}
}

func (b *book) lose(x ledger.Bet) {
	b.t.Helper()
	s, err := sim.Settle(x.Area, x.Stake, rules.Outcome(rules.AreaPlayer))
	b.ok("結算函式", err)
	b.ok("了結", b.CloseBet(b.t.Context(), ledger.Close{Ref: x.Ref, Round: x.Round, Settlement: s}))
}

// playRound 讓 p 在 r 押一注、輸掉、關閉託管：一局完整走完。
func (b *book) playRound(p ledger.PlayerID, r ledger.RoundID) ledger.Bet {
	b.t.Helper()
	x := b.bet(p, "b-"+string(r), r, 100)
	b.ok("扣款", b.PlaceBet(b.t.Context(), x))
	b.ok("關閉託管", b.CloseEscrow(b.t.Context(), r))
	b.lose(x)
	return x
}

func (b *book) balance(p ledger.PlayerID) int64 {
	b.t.Helper()
	v, err := b.Balance(b.t.Context(), p)
	b.ok("餘額", err)
	return v
}

// gone 確認 p 已被移出帳本（餘額讀起來是 0），而且移出帳本的合計是 retired。
func (b *book) gone(p ledger.PlayerID, retired int64) {
	b.t.Helper()
	if got := b.balance(p); got != 0 {
		b.t.Fatalf("%s 應被移除（餘額 0），得到 %d", p, got)
	}
	if ret, err := b.Retired(b.t.Context()); err != nil || ret != retired {
		b.t.Fatalf("移出帳本應為 %d，得到 %d（%v）", retired, ret, err)
	}
}

func (b *book) size() (players, rounds, bets int) { return b.Size() }

// conserved 斷言積分守恆：列出的玩家（含已被移除的，餘額是 0）＋莊家＋這些局的託管＋移出帳本＝發出的積分＋GM 調整的淨額；
// 莊家損益照依種類的合計（保留的局加上忘掉的局）重算也對得上。
func (b *book) conserved(players []ledger.PlayerID, rounds []ledger.RoundID) {
	b.t.Helper()
	ctx := b.t.Context()
	var sum, escrow, wantHouse int64
	for _, p := range players {
		sum += b.balance(p)
	}
	add := func(k ledger.Totals) {
		wantHouse += k[sim.KindLose].Stake - k[sim.KindPayout].Win
	}
	for _, r := range rounds {
		e, err := b.Escrow(ctx, r)
		b.ok("託管", err)
		escrow += e
		k, err := b.RoundTotals(ctx, r)
		b.ok("合計", err)
		add(k)
	}
	gone, err := b.Forgotten(ctx)
	b.ok("忘掉的局", err)
	add(gone)
	h, err1 := b.House(ctx)
	g, err2 := b.Granted(ctx)
	ret, err3 := b.Retired(ctx)
	adj, err4 := b.Adjusted(ctx)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		b.t.Fatal(err1, err2, err3, err4)
	}
	if sum+escrow+h+ret != g+adj {
		b.t.Fatalf("不守恆：玩家 %d＋託管 %d＋莊家 %d＋移出帳本 %d ≠ 發出 %d＋GM 調整 %d", sum, escrow, h, ret, g, adj)
	}
	if h != wantHouse {
		b.t.Fatalf("莊家 %d，照依種類的合計應為 %d", h, wantHouse)
	}
}

func roundIDs(n int) []ledger.RoundID {
	out := make([]ledger.RoundID, n)
	for i := range out {
		out[i] = ledger.RoundID(fmt.Sprintf("r%02d", i))
	}
	return out
}

// 保留範圍以外、已經了結完的局，連同它的注一起忘掉；合計併入忘掉的局，守恆不變；忘掉的局不能再扣款。
func TestForgetsSettledOldRounds(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 2, MaxBets: 1000, MaxPlayers: 10, MaxForgotten: 100})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	rounds := roundIDs(6)
	var first ledger.Bet
	for i, r := range rounds {
		x := b.playRound("a", r)
		if i == 0 {
			first = x
		}
		// 每局多一筆被拒的注，確認被拒的紀錄也會一起忘掉
		b.want("託管關閉後扣款", b.PlaceBet(ctx, b.bet("a", "late-"+string(r), r, 100)), ledger.ErrEscrowClosed)
	}
	if _, nr, nb := b.size(); nr != 2 || nb != 4 {
		t.Fatalf("保留 2 局應剩 2 局、4 筆紀錄，得到 %d 局、%d 筆", nr, nb)
	}
	if bets, _ := b.RoundBets(ctx, rounds[0]); len(bets) != 0 {
		t.Fatalf("忘掉的局還列得出注：%v", bets)
	}
	gone, _ := b.Forgotten(ctx)
	if gone[sim.KindBet].Count != 4 || gone[sim.KindLose].Count != 4 || gone[sim.KindLose].Stake != 400 {
		t.Fatalf("忘掉的 4 局應各有一注押 100 輸掉，得到 %v", gone)
	}
	if s := b.Stats(); s != (ledger.Stats{}) {
		t.Fatalf("照保留局數忘局不算提早，也沒有滿：%+v", s)
	}
	b.want("忘掉的局再扣款", b.PlaceBet(ctx, b.bet("a", "new", rounds[0], 100)), ledger.ErrEscrowClosed)
	b.want("忘掉的局重送原本的注", b.PlaceBet(ctx, first), ledger.ErrEscrowClosed)
	b.ok("忘掉的局再關閉託管", b.CloseEscrow(ctx, rounds[0]))
	if _, nr, _ := b.size(); nr != 2 {
		t.Fatalf("對忘掉的局的呼叫又建了局：%d 局", nr)
	}
	if got := b.balance("a"); got != ledger.NewPlayerGrant-600 {
		t.Fatalf("餘額 %d，應為 %d", got, ledger.NewPlayerGrant-600)
	}
	b.conserved([]ledger.PlayerID{"a"}, rounds)
}

// 還有託管中的注、或託管還沒關閉的局，再舊也不忘；了結完之後才忘。
// 忘掉的局號只記最近 MaxForgotten 個：環狀紀錄繞過一圈之後，最近忘掉的局照樣拒絕扣款，
// 更早的局號不再認得，對它的扣款當成新的一局（規格寫明的限制），積分照樣守恆。
func TestForgottenRoundIDsWrapAround(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 1, MaxBets: 1000, MaxPlayers: 10, MaxForgotten: 2})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	rounds := roundIDs(5)
	for _, r := range rounds {
		b.playRound("a", r)
	}
	// 留 rounds[4]；忘掉 0～3，環狀紀錄只剩 2、3
	for _, r := range rounds[2:4] {
		b.want("最近忘掉的局再扣款", b.PlaceBet(ctx, b.bet("a", "again-"+string(r), r, 100)), ledger.ErrEscrowClosed)
	}
	if _, nr, _ := b.size(); nr != 1 {
		t.Fatalf("對最近忘掉的局扣款又建了局：%d 局", nr)
	}
	b.ok("繞過一圈的局號當成新的一局", b.PlaceBet(ctx, b.bet("a", "again-0", rounds[0], 100)))
	if _, nr, _ := b.size(); nr != 2 {
		t.Fatalf("應有 2 局（留下的一局與重新建的局），得到 %d 局", nr)
	}
	b.conserved([]ledger.PlayerID{"a"}, rounds)
}

func TestKeepsRoundsUntilSettledAndClosed(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 1, MaxBets: 1000, MaxPlayers: 10, MaxForgotten: 100})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	stuck := b.bet("a", "stuck", "old-open", 100)
	b.ok("扣款", b.PlaceBet(ctx, stuck))
	unclosed := b.bet("a", "u", "old-unclosed", 100)
	b.ok("扣款", b.PlaceBet(ctx, unclosed))
	b.lose(unclosed)
	rounds := roundIDs(4)
	for _, r := range rounds {
		b.playRound("a", r)
	}
	if open, _ := b.OpenBets(ctx, "old-open"); len(open) != 1 {
		t.Fatalf("託管中的注被忘掉了：%v", open)
	}
	if all, _ := b.RoundBets(ctx, "old-unclosed"); len(all) != 1 {
		t.Fatalf("託管還沒關閉的局被忘掉了：%v", all)
	}
	b.ok("關閉託管", b.CloseEscrow(ctx, "old-open"))
	b.ok("關閉託管", b.CloseEscrow(ctx, "old-unclosed"))
	if open, _ := b.OpenBets(ctx, "old-open"); len(open) != 1 {
		t.Fatalf("關閉託管後、了結之前就忘掉了：%v", open)
	}
	b.lose(stuck)
	if _, nr, nb := b.size(); nr != 1 || nb != 1 {
		t.Fatalf("全部了結後應只剩最新 1 局、1 筆，得到 %d 局、%d 筆", nr, nb)
	}
	b.conserved([]ledger.PlayerID{"a"}, append(rounds, "old-open", "old-unclosed"))
}

// 注的紀錄到了上限：先提早忘掉已了結完的局；忘不掉時新的扣款回 ErrFull，不留紀錄、不扣款，已有的鍵照樣回原本的結果。
func TestBetCap(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 3, MaxPlayers: 10, MaxForgotten: 100})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	x1, x2 := b.bet("a", "1", "r1", 100), b.bet("a", "2", "r1", 200)
	b.ok("扣款", b.PlaceBet(ctx, x1))
	b.ok("扣款", b.PlaceBet(ctx, x2))
	b.want("餘額不足", b.PlaceBet(ctx, b.bet("a", "3", "r1", ledger.NewPlayerGrant)), ledger.ErrInsufficient)
	before := b.balance("a")
	b.want("滿了", b.PlaceBet(ctx, b.bet("a", "4", "r1", 100)), ledger.ErrFull)
	if got := b.balance("a"); got != before {
		t.Fatalf("帳本滿了還扣款：%d → %d", before, got)
	}
	if _, _, nb := b.size(); nb != 3 {
		t.Fatalf("帳本滿了還留紀錄：%d 筆", nb)
	}
	b.ok("已有的鍵重送", b.PlaceBet(ctx, x1))
	b.want("已有的被拒的鍵重送", b.PlaceBet(ctx, b.bet("a", "3", "r1", ledger.NewPlayerGrant)), ledger.ErrInsufficient)
	// r1 還在保留範圍內，但了結完之後，為了下一局可以提早忘掉
	b.ok("關閉託管", b.CloseEscrow(ctx, "r1"))
	b.lose(x1)
	b.lose(x2)
	b.ok("下一局扣款", b.PlaceBet(ctx, b.bet("a", "5", "r2", 100)))
	if _, nr, nb := b.size(); nr != 1 || nb != 1 {
		t.Fatalf("提早忘掉 r1 之後應剩 1 局、1 筆，得到 %d 局、%d 筆", nr, nb)
	}
	if s := b.Stats(); s.FullBets != 1 || s.EarlyForgottenRounds != 1 {
		t.Fatalf("計數應為滿了拒絕 1 次、提早忘局 1 局，得到 %+v", s)
	}
	b.conserved([]ledger.PlayerID{"a"}, []ledger.RoundID{"r1", "r2"})
}

// 玩家數到了上界：新玩家進來時移除一位可以移除的玩家，餘額記入移出帳本，加總守恆；他再進來視同新玩家，重新發積分。
// 順序：先挑餘額仍是初始值的（回來再發一份，和沒被移除一樣），同一類裡挑最久沒動的；都變過了才挑餘額變過、最久沒動的。
func TestEvictionOrder(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 1000, MaxPlayers: 3, MaxForgotten: 100})
	ctx := t.Context()
	for _, p := range []ledger.PlayerID{"a", "b", "c"} {
		b.ok("發積分", b.Grant(ctx, p))
	}
	b.playRound("a", "r1") // a 的餘額變了；a 也是三位裡最久沒動的
	b.balance("b")         // 讀餘額也算動過：餘額沒變的裡面最久沒動的是 c
	b.ok("發積分給 d", b.Grant(ctx, "d"))
	b.gone("c", ledger.NewPlayerGrant)
	b.ok("發積分給 e", b.Grant(ctx, "e"))
	b.gone("b", 2*ledger.NewPlayerGrant)
	if got := b.balance("a"); got != ledger.NewPlayerGrant-100 {
		t.Fatalf("餘額變過的 a 比餘額沒變的先被移除：餘額 %d", got)
	}
	b.playRound("d", "r2")
	b.ok("發積分給 f", b.Grant(ctx, "f")) // 餘額沒變的只剩 e
	b.gone("e", 3*ledger.NewPlayerGrant)
	b.playRound("f", "r3")
	b.ok("發積分給 g", b.Grant(ctx, "g")) // 全都變過：最久沒動的 a
	b.gone("a", 4*ledger.NewPlayerGrant-100)
	if np, _, _ := b.size(); np != 3 {
		t.Fatalf("應剩 3 位玩家，得到 %d", np)
	}
	b.ok("c 再進來", b.Grant(ctx, "c"))
	if got := b.balance("c"); got != ledger.NewPlayerGrant {
		t.Fatalf("c 再進來應重新拿到 %d，得到 %d", ledger.NewPlayerGrant, got)
	}
	if g, _ := b.Granted(ctx); g != 8*ledger.NewPlayerGrant {
		t.Fatalf("發出的積分應為 8 份，得到 %d", g)
	}
	if s := b.Stats(); s.EvictedPlayers != 5 || s.FullPlayers != 0 {
		t.Fatalf("計數應為移除 5 位、沒有拒絕，得到 %+v", s)
	}
	b.conserved([]ledger.PlayerID{"a", "b", "c", "d", "e", "f", "g"}, []ledger.RoundID{"r1", "r2", "r3"})
}

// 在座的玩家不會被移除，不論多久沒動、餘額變沒變；離座之後才可以。全都在座時新玩家拿不到帳戶（ErrFull），沒有任何效果。
func TestNeverEvictsSeatedPlayer(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 1000, MaxPlayers: 2, MaxForgotten: 100})
	ctx := t.Context()
	b.ok("a 入座", b.Seat(ctx, "a"))
	b.ok("b 入座", b.Seat(ctx, "b"))
	b.want("全都在座", b.Grant(ctx, "c"), ledger.ErrFull)
	if g, _ := b.Granted(ctx); g != 2*ledger.NewPlayerGrant {
		t.Fatalf("被拒的發積分有效果：發出 %d", g)
	}
	b.ok("b 離座", b.Unseat(ctx, "b"))
	b.ok("發積分給 c", b.Grant(ctx, "c")) // a 最久沒動、餘額也沒變，但在座
	if got := b.balance("b"); got != 0 {
		t.Fatalf("離座的 b 應被移除，得到 %d", got)
	}
	b.ok("c 入座", b.Seat(ctx, "c"))
	b.want("又全都在座", b.Grant(ctx, "d"), ledger.ErrFull)
	if got := b.balance("a"); got != ledger.NewPlayerGrant {
		t.Fatalf("在座的 a 被移除了：餘額 %d", got)
	}
	if s := b.Stats(); s.EvictedPlayers != 1 || s.FullPlayers != 2 {
		t.Fatalf("計數應為移除 1 位、拒絕 2 次，得到 %+v", s)
	}
	b.conserved([]ledger.PlayerID{"a", "b", "c"}, nil)
}

// 餘額比初始積分多的玩家（贏來的或 GM 補發的）不會被移出帳本（#114 的 P-11、game-rules §6）：移出之後他回來只拿到一份初始積分，
// 等於把多的那些拿走。一位贏過、離開了的玩家，就算是最久沒動的，新玩家一位位進來各輸一注也擠不掉他；只剩這種玩家時，
// 新玩家拿不到帳戶（ErrFull），沒有任何效果。
func TestNeverEvictsPlayerAheadOfGrant(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 20, MaxBets: 1000, MaxPlayers: 2, MaxForgotten: 100, MaxAdjustKeys: 10})
	ctx := t.Context()
	b.ok("發積分給 a", b.Grant(ctx, "a"))
	won := ledger.Bet{Ref: ledger.Ref{Player: "a", Bet: "w"}, Round: "w", Area: rules.AreaPlayer, Stake: 100}
	b.ok("a 押閒", b.PlaceBet(ctx, won))
	b.ok("關閉託管", b.CloseEscrow(ctx, "w"))
	s, err := sim.Settle(won.Area, won.Stake, rules.Outcome(rules.AreaPlayer))
	b.ok("結算函式", err)
	b.ok("a 贏了", b.CloseBet(ctx, ledger.Close{Ref: won.Ref, Round: won.Round, Settlement: s}))
	ahead := int64(ledger.NewPlayerGrant) + 100 // 不讀餘額：讀了就算動過，a 就不是最久沒動的
	const others = 4
	players := make([]ledger.PlayerID, 0, 1+others+2)
	players = append(players, "a")
	for i := range others {
		p := ledger.PlayerID(fmt.Sprintf("x%d", i))
		players = append(players, p)
		b.ok("發積分給 "+string(p), b.Grant(ctx, p)) // 從第二位起要移除一位：上一位輸過一注、比 a 晚動
		b.playRound(p, ledger.RoundID(p))
	}
	if got := b.balance("a"); got != ahead {
		t.Fatalf("贏過的 a 被擠出帳本：餘額 %d，應為 %d", got, ahead)
	}
	if s := b.Stats(); s.EvictedPlayers != others-1 {
		t.Fatalf("應移除 %d 位（每位新玩家擠掉上一位），得到 %+v", others-1, s)
	}
	// GM 補發也算多出來的積分：y 被補發之後，帳本只剩比初始多的玩家，新玩家拿不到帳戶。
	b.ok("發積分給 y", b.Grant(ctx, "y"))
	b.adjust("補發給 y", gm("k1", "y", 1), ledger.NewPlayerGrant+1)
	b.want("只剩比初始多的玩家", b.Grant(ctx, "z"), ledger.ErrFull)
	if g, _ := b.Granted(ctx); g != (2+others)*ledger.NewPlayerGrant {
		t.Fatalf("被拒的發積分有效果：發出 %d", g)
	}
	if got := b.balance("a"); got != ahead {
		t.Fatalf("a 的餘額 %d，應為 %d", got, ahead)
	}
	if s := b.Stats(); s.EvictedPlayers != others || s.FullPlayers != 1 {
		t.Fatalf("計數應為移除 %d 位、拒絕 1 次，得到 %+v", others, s)
	}
	b.conserved(append(players, "y", "z"), roundIDsOf(players[1:], "w"))
}

// roundIDsOf 是 playRound 用玩家編號當局號的那些局，加上 extra。
func roundIDsOf(players []ledger.PlayerID, extra ...ledger.RoundID) []ledger.RoundID {
	out := append([]ledger.RoundID(nil), extra...)
	for _, p := range players {
		out = append(out, ledger.RoundID(p))
	}
	return out
}

// 有託管中注的玩家不移除；全部都有託管中的注時，新玩家回 ErrFull、沒有任何效果。
func TestNeverEvictsPlayerWithOpenBets(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 1000, MaxPlayers: 2, MaxForgotten: 100})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	b.ok("發積分", b.Grant(ctx, "b"))
	xa, xb := b.bet("a", "1", "r1", 100), b.bet("b", "1", "r1", 100)
	b.ok("扣款", b.PlaceBet(ctx, xa))
	b.ok("扣款", b.PlaceBet(ctx, xb))
	b.want("沒有可以移除的玩家", b.Grant(ctx, "c"), ledger.ErrFull)
	if g, _ := b.Granted(ctx); g != 2*ledger.NewPlayerGrant {
		t.Fatalf("被拒的發積分有效果：發出 %d", g)
	}
	b.ok("關閉託管", b.CloseEscrow(ctx, "r1"))
	b.lose(xa) // a 了結了；b 還有託管中的注
	b.ok("發積分給 c", b.Grant(ctx, "c"))
	if got := b.balance("b"); got != ledger.NewPlayerGrant-100 {
		t.Fatalf("有託管中注的 b 被移除了：餘額 %d", got)
	}
	if got := b.balance("a"); got != 0 {
		t.Fatalf("應移除 a，得到餘額 %d", got)
	}
	b.lose(xb)
	b.conserved([]ledger.PlayerID{"a", "b", "c"}, []ledger.RoundID{"r1"})
}

// 帳本填到每一個上界（正式的值）時，留在堆積裡的量。牌桌的灌量測試（table.TestFloodStaysBounded）量的是牌桌加帳本。
func TestFullLedgerHeap(t *testing.T) {
	if testing.Short() {
		t.Skip("要填十萬筆")
	}
	ctx := context.Background()
	before := heapAlloc()
	m := ledger.NewMemory()
	for i := range ledger.MaxPlayers {
		if err := m.Grant(ctx, ledger.PlayerID(fmt.Sprintf("guest-%026d", i))); err != nil {
			t.Fatal(err)
		}
	}
	// 託管不關閉的局不會被忘，所以紀錄會一路填到上限；注單編號 16 位元組、局號照牌桌的格式
	for i := range ledger.MaxBets {
		p := ledger.PlayerID(fmt.Sprintf("guest-%026d", i%ledger.MaxPlayers))
		x := ledger.Bet{
			Ref: ledger.Ref{Player: p, Bet: ledger.BetID(fmt.Sprintf("%016x", i))}, Round: ledger.RoundID(fmt.Sprintf("t-0123456789abcdef-%d", i/6400)),
			Area: rules.AreaBanker, Stake: 20,
		}
		if err := m.PlaceBet(ctx, x); err != nil && !errors.Is(err, ledger.ErrInsufficient) {
			t.Fatal(err)
		}
	}
	err := m.PlaceBet(ctx, ledger.Bet{Ref: ledger.Ref{Player: "guest-x", Bet: "x"}, Round: "t-x", Area: rules.AreaBanker, Stake: 20})
	if !errors.Is(err, ledger.ErrFull) {
		t.Fatalf("填滿之後應回 ErrFull，得到 %v", err)
	}
	// GM 鍵也填滿：每個都用最長的鍵與附註。
	note := strings.Repeat("字", ledger.MaxNoteBytes/3)
	for i := range ledger.MaxAdjustKeys {
		a := ledger.Adjustment{
			Key: fmt.Sprintf("%0*d", ledger.MaxAdjustKeyBytes, i), Player: ledger.PlayerID(fmt.Sprintf("guest-%026d", i%ledger.MaxPlayers)), Amount: 1, Note: note,
		}
		if _, err := m.Adjust(ctx, a, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Adjust(ctx, ledger.Adjustment{Key: "x", Player: "guest-x", Amount: 1, Note: note}, nil); !errors.Is(err, ledger.ErrFull) {
		t.Fatalf("GM 鍵填滿之後應回 ErrFull，得到 %v", err)
	}
	grown := heapAlloc() - before
	np, nr, nb := m.Size()
	t.Logf("填滿：%d 位玩家、%d 局、%d 筆紀錄，堆積增加 %.1f MiB", np, nr, nb, float64(grown)/(1<<20))
	if np != ledger.MaxPlayers || nb != ledger.MaxBets {
		t.Fatalf("沒有填到上界：%d 位玩家、%d 筆", np, nb)
	}
	const budget = 40 << 20
	if grown > budget {
		t.Fatalf("帳本填滿後堆積增加 %.1f MiB，超過 %d MiB", float64(grown)/(1<<20), budget>>20)
	}
	runtime.KeepAlive(m)
}

func heapAlloc() int64 {
	runtime.GC()
	runtime.GC()
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	return int64(s.HeapAlloc)
}
