package gameday

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// table 是一個種子期：伺服器種子、內建款式的第一款第一版。每一局的期望值都從 fair.Play（規格的開獎函式）推，不從 book 推。
type table struct {
	t      *testing.T
	cat    *catalog
	seed   fair.Seed
	commit string
	client string
}

func newTable(t *testing.T) *table {
	t.Helper()
	cat, err := newCatalog(&Plan{Bots: []Bot{{Name: "b", Play: Play{LineBets: []int64{1}}}}})
	if err != nil {
		t.Fatal(err)
	}
	var s fair.Seed
	for i := range s {
		s[i] = byte(7 * i)
	}
	tb := &table{t: t, cat: cat, seed: s, client: "client-seed"}
	r, err := fair.Play(tb.machine(), s, fair.Input{ClientSeed: tb.client, LineBet: 1})
	if err != nil {
		t.Fatal(err)
	}
	tb.commit = hex.EncodeToString(r.Commit[:])
	return tb
}

func (tb *table) machine() *sim.Machine {
	t, _ := tb.cat.cat.Title(titles.Default)
	return t.Versions[0].Machine
}

// round 照規格開第 nonce 局，回傳伺服器應回的局紀錄（結算前餘額是 before）。
func (tb *table) round(id string, nonce uint64, lineBet, before int64) *pb.Round {
	tb.t.Helper()
	r, err := fair.Play(tb.machine(), tb.seed, fair.Input{ClientSeed: tb.client, Nonce: nonce, LineBet: lineBet})
	if err != nil {
		tb.t.Fatal(err)
	}
	out := &pb.Round{
		RoundId: id, TitleId: r.TitleID, LineBet: lineBet, TotalBet: r.TotalBet, Commit: tb.commit, ClientSeed: tb.client, Nonce: nonce,
		Version:  &pb.Version{Id: r.VersionID, Hash: hex.EncodeToString(r.VersionHash[:]), RulesVersion: r.RulesVersion},
		Window:   r.Window,
		TotalWin: r.TotalWin, BalanceBefore: before, BalanceAfter: before - r.TotalBet + r.TotalWin,
	}
	for _, s := range r.Stops {
		out.Stops = append(out.Stops, int32(s))
	}
	for _, w := range r.Wins {
		out.Wins = append(out.Wins, &pb.Win{Line: int32(w.Line), Symbol: w.Symbol, Count: int32(w.Count), Multiplier: w.Multiplier, Amount: w.Amount})
	}
	return out
}

// open 是開戶進場、啟用這個種子期之後的帳。
func (tb *table) open() *book {
	b := newBook("gd-test-1")
	b.welcome(&pb.Welcome{Balance: startBalance, BetUnits: 10})
	b.asked(tb.commit, tb.client)
	b.seedState("啟用", &pb.ActiveSeed{Commit: tb.commit, ClientSeed: tb.client})
	return b
}

// play 照規格連開 n 局（局號 r0、r1…），每局都照伺服器應回的樣子交給 book；回傳每一局。
func (tb *table) play(b *book, n int, lineBet int64) []*pb.Round {
	out := make([]*pb.Round, 0, n)
	bal := b.balance
	for i := range n {
		r := tb.round(id(i), uint64(i), lineBet, bal)
		bal = r.GetBalanceAfter()
		if !b.settle(r.GetRoundId(), lineBet, tb.commit, r) {
			tb.t.Fatalf("第 %d 局應是新的一局", i)
		}
		out = append(out, r)
	}
	return out
}

func id(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }

func entries(rs []*pb.Round) []*pb.HistoryEntry {
	out := make([]*pb.HistoryEntry, 0, len(rs))
	for i := len(rs) - 1; i >= 0; i-- { // 由新到舊
		out = append(out, &pb.HistoryEntry{Round: rs[i], Acked: true})
	}
	return out
}

func clean(t *testing.T, b *book) {
	t.Helper()
	if tl := b.t; tl.mismatched != 0 || tl.diff != 0 || tl.dups != 0 || tl.missServer != 0 || tl.missBot != 0 || tl.unverified != 0 {
		t.Fatalf("照規格的局應全部對得上：%+v", tl)
	}
}

// 照規格開的局：逐局對、局紀錄逐筆對、揭露種子後重算，全部對得上，總押注與贏分也加對。
func TestBookMatchesSpecRounds(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 30, 2)
	b.history(entries(rs), nil)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	b.unverified()
	clean(t, b)
	var bet, won int64
	for _, r := range rs {
		bet += r.GetTotalBet()
		won += r.GetTotalWin()
	}
	if b.t.rows != 30 || b.t.wagered != uint64(bet) || b.t.returned != uint64(won) || b.balance != startBalance-bet+won {
		t.Fatalf("列數、押注、贏分、餘額：%+v，餘額 %d，應押 %d 贏 %d", b.t, b.balance, bet, won)
	}
	if bet != 30*2*10 {
		t.Fatalf("總押注應是線注 × 10 線：%d", bet)
	}
}

// 伺服器回的局每一種不對，都要記成差異，而且差額是兩邊數字的差。
func TestBookCatchesServerErrors(t *testing.T) {
	cases := map[string]struct {
		tamper func(r *pb.Round)
		diff   uint64
	}{
		"結算前餘額不是 bot 的帳":              {func(r *pb.Round) { r.BalanceBefore += 7; r.BalanceAfter += 7 }, 7},
		"結算後餘額算錯":                     {func(r *pb.Round) { r.BalanceAfter += 3 }, 3},
		"贏分明細加總和總贏分不同":                {func(r *pb.Round) { r.TotalWin += 5; r.BalanceAfter += 5 }, 5},
		"總押注不是線注 × 線數":                {func(r *pb.Round) { r.TotalBet = 1; r.BalanceAfter += 19 }, 19},
		"序號跳號（不是積分，不算差額）":             {func(r *pb.Round) { r.Nonce = 3 }, 0},
		"局號不是送出的（不算差額）":               {func(r *pb.Round) { r.RoundId = id(7) }, 0},
		"線注不是送出的（總押注照 bot 的線注算，不算差額）": {func(r *pb.Round) { r.LineBet = 1 }, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tb := newTable(t)
			b := tb.open()
			tb.play(b, 1, 2)
			r := tb.round(id(1), 1, 2, b.balance)
			c.tamper(r)
			b.settle(id(1), 2, tb.commit, r)
			if b.t.mismatched != 1 || b.t.diff != c.diff {
				t.Fatalf("應記一列差異、差額 %d：%+v", c.diff, b.t)
			}
		})
	}
}

// 總贏分是基本局加追加流程的每一轉，再加收集條滿格的付出（game-rules §9.1、§9.3、§9.4）：
// 有子局或滿格的局，贏分明細加起來照這個算才等於總贏分，不能記成差異（L-1608）。漏了任何一項照樣要記。
func TestBookWinIncludesSubsAndMeterPaid(t *testing.T) {
	cases := map[string]struct {
		edit func(r *pb.Round)
		diff uint64
	}{
		"只有收集條的付出": {func(r *pb.Round) { r.Wins, r.MeterPaid, r.TotalWin = nil, 152, 152 }, 0},
		"追加流程的每一轉": {func(r *pb.Round) {
			r.Wins = []*pb.Win{{Amount: 4}}
			r.FreeSpins = []*pb.FreeSpin{{Index: 1}, {Index: 2, Wins: []*pb.Win{{Amount: 30}, {Amount: 6}}}}
			r.TotalWin = 40
		}, 0},
		"三項都有": {func(r *pb.Round) {
			r.Wins = []*pb.Win{{Amount: 4}}
			r.FreeSpins = []*pb.FreeSpin{{Index: 1, Wins: []*pb.Win{{Amount: 30}}}}
			r.MeterPaid, r.TotalWin = 152, 186
		}, 0},
		"總贏分漏了付出": {func(r *pb.Round) { r.Wins, r.MeterPaid, r.TotalWin = []*pb.Win{{Amount: 4}}, 152, 4 }, 152},
		"總贏分漏了子局": {func(r *pb.Round) {
			r.Wins = []*pb.Win{{Amount: 4}}
			r.FreeSpins = []*pb.FreeSpin{{Index: 1, Wins: []*pb.Win{{Amount: 30}}}}
			r.TotalWin = 4
		}, 30},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tb := newTable(t)
			b := tb.open()
			r := tb.round(id(0), 0, 2, b.balance)
			c.edit(r)
			r.BalanceAfter = r.GetBalanceBefore() - r.GetTotalBet() + r.GetTotalWin()
			b.settle(id(0), 2, tb.commit, r)
			want := 0
			if c.diff > 0 {
				want = 1
			}
			if b.t.mismatched != want || b.t.diff != c.diff {
				t.Fatalf("應記 %d 列差異、差額 %d：%+v", want, c.diff, b.t)
			}
		})
	}
}

// 同一局號拿回不同的紀錄算重複結算；拿回相同的紀錄不動帳。
func TestBookSameRoundID(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 2, 1)
	bal := b.balance
	if b.settle(rs[1].GetRoundId(), 1, tb.commit, rs[1]) {
		t.Fatal("同一局號的重送結果不應當成新的一局")
	}
	clean(t, b)
	other := tb.round(rs[1].GetRoundId(), 2, 1, bal) // 再結算一次：序號與餘額都往前走
	b.settle(rs[1].GetRoundId(), 1, tb.commit, other)
	if b.t.dups != 1 || b.balance != bal {
		t.Fatalf("同一局號拿回不同的紀錄應記一筆重複結算、帳不動：%+v，餘額 %d → %d", b.t, bal, b.balance)
	}
}

// 局紀錄：伺服器多一局、少一局、同一局號兩次，各記一筆。
func TestBookHistory(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 3, 1)
	extra := tb.round(id(9), 9, 1, 0)
	es := entries(append([]*pb.Round{rs[0], rs[1]}, extra))
	es = append(es, es[len(es)-1]) // rs[0] 出現兩次
	b.history(es, nil)
	if b.t.missBot != 1 || b.t.missServer != 1 || b.t.dups != 1 {
		t.Fatalf("應各記一筆：bot 少記、伺服器少記、重複：%+v", b.t)
	}
}

// 局紀錄只對最近 historyLimit 局：更早的局伺服器已修剪，不算伺服器少記。
func TestBookHistoryOnlyRecent(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, historyLimit+5, 1)
	b.history(entries(rs[5:]), nil)
	clean(t, b)
}

// 依揭露的種子重算：停點被改過要記一列差異；種子不對整期都重算不過；沒有揭露的局算沒驗到。
func TestBookVerify(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 4, 1)
	rs[2].Stops[0] = (rs[2].Stops[0] + 1) % 5
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	if b.t.mismatched != 1 {
		t.Fatalf("改過停點的那一局應重算不過：%+v", b.t)
	}

	b = tb.open()
	tb.play(b, 3, 1)
	var wrong fair.Seed
	b.verify(tb.commit, hex.EncodeToString(wrong[:]), tb.cat)
	if b.t.mismatched != 3 {
		t.Fatalf("種子不對時每一局都重算不過：%+v", b.t)
	}

	b = tb.open()
	tb.play(b, 3, 1)
	b.unverified()
	if b.t.unverified != 3 {
		t.Fatalf("種子沒揭露的局要算沒驗到：%+v", b.t)
	}
}

// 開戶不是 5,000、重連時餘額和帳不同，都記差異。
func TestBookBalanceChecks(t *testing.T) {
	b := newBook("gd-test-1")
	b.welcome(&pb.Welcome{Balance: 4000, BetUnits: 10})
	if b.t.mismatched != 1 || b.t.diff != 1000 || b.balance != 4000 {
		t.Fatalf("開戶不是 5,000 應記差額 1000 並改用伺服器的數字：%+v，餘額 %d", b.t, b.balance)
	}
	b.balanceCheck("重連", 4010)
	if b.t.mismatched != 2 || b.t.diff != 1010 {
		t.Fatalf("重連時的餘額不同應再記一筆：%+v", b.t)
	}
}

// overpay 是伺服器一致多付 1 分：多一條贏 1 分的線，總贏分與結算後餘額跟著加，局內每個加總都還對得上。
func overpay(r *pb.Round) {
	r.Wins = append(r.Wins, &pb.Win{Line: 1, Symbol: "x", Count: 3, Multiplier: 1, Amount: 1})
	r.TotalWin++
	r.BalanceAfter++
}

// 伺服器一致多付 1 分：逐局的加總都對，只有依揭露的種子重算抓得到；差額是重算與紀錄的差 1，例子填重算值與紀錄值。
func TestBookVerifyOverpay(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	tb.play(b, 2, 1)
	r := tb.round(id(2), 2, 1, b.balance)
	overpay(r)
	b.settle(id(2), 1, tb.commit, r)
	clean(t, b)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	if b.t.mismatched != 1 || b.t.diff != 1 {
		t.Fatalf("多付 1 分：要記一列、差額 1：%+v", b.t)
	}
	if e := b.t.examples[0]; e.BotV != r.GetTotalWin()-1 || e.Server != r.GetTotalWin() {
		t.Fatalf("例子要填重算值 %d 與紀錄值 %d：%+v", r.GetTotalWin()-1, r.GetTotalWin(), e)
	}
}

// 逐局已經記過對不上的列，重算又不符：列只算一次，同一筆錯（總贏分）的差額也只算一次。
func TestBookVerifyCountsRowOnce(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	r := tb.round(id(0), 0, 1, b.balance)
	r.TotalWin += 4 // 各線加總對不上：逐局記 4；重算也差 4
	r.BalanceAfter += 4
	b.settle(id(0), 1, tb.commit, r)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	if b.t.mismatched != 1 || b.t.diff != 4 {
		t.Fatalf("同一列同一筆錯只算一次：%+v", b.t)
	}
}

// 每一局的玩家種子都要是 bot 啟用這一期時送的那一個（game-rules §2.3 第 3 點、定理 4 前提 (d)）。
// 伺服器自己挑玩家種子開的局，局內完全自洽、揭露種子後也重算得過，只有這一條抓得到。
func TestBookClientSeed(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	other := *tb
	other.client = "server-picked"
	r := other.round(id(0), 0, 1, b.balance)
	b.settle(id(0), 1, tb.commit, r)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	if b.t.mismatched != 1 || b.t.diff != 0 || len(b.t.examples) != 1 || !strings.Contains(b.t.examples[0].What, "玩家種子") {
		t.Fatalf("伺服器自選的玩家種子要記一列對不上（不是積分，不算差額）：%+v", b.t)
	}
}

// 伺服器說的已啟用種子期（Welcome、SeedActivated）也要核對：玩家種子要等於 bot 送的；bot 沒要求過的種子期不能變成已啟用。
func TestBookSeedState(t *testing.T) {
	tb := newTable(t)
	cases := map[string]struct {
		run        func(b *book)
		mismatched int
	}{
		"啟用的就是 bot 要求的": {func(b *book) {
			b.asked("c1", "s1")
			b.seedState("重連", &pb.ActiveSeed{Commit: "c1", ClientSeed: "s1"})
		}, 0},
		"啟用了 bot 要求的種子期，玩家種子卻不同": {func(b *book) {
			b.asked("c1", "s1")
			b.seedState("重連", &pb.ActiveSeed{Commit: "c1", ClientSeed: "s2"})
		}, 1},
		"已啟用的種子期，重連時玩家種子變了": {func(b *book) {
			b.seedState("重連", &pb.ActiveSeed{Commit: tb.commit, ClientSeed: "s2"})
		}, 1},
		"bot 沒要求過的種子期": {func(b *book) {
			b.seedState("重連", &pb.ActiveSeed{Commit: "c9", ClientSeed: "s9"})
		}, 1},
		"bot 啟用過，伺服器卻說沒有已啟用的種子期": {func(b *book) { b.seedState("重連", nil) }, 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			b := tb.open()
			c.run(b)
			if b.t.mismatched != c.mismatched || b.t.diff != 0 {
				t.Fatalf("應記 %d 列對不上、不算差額：%+v", c.mismatched, b.t)
			}
		})
	}
	// bot 沒要求過的種子期開的局：每一局都記對不上
	b := tb.open()
	b.seedState("重連", &pb.ActiveSeed{Commit: "c9", ClientSeed: "s9"})
	r := tb.round(id(0), 0, 1, b.balance)
	r.Commit = "c9"
	b.settle(id(0), 1, "c9", r)
	if b.t.mismatched != 2 {
		t.Fatalf("bot 沒啟用過的種子期開的局也要記：%+v", b.t)
	}
}

// 紀錄頁或未確認的局和當初回的結果不同：是紀錄對不上（算列與差額），不是重複結算；重送同一局號拿回不同結果才是重複結算。
func TestBookRecordDiffers(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 3, 1)
	changed := proto.Clone(rs[1]).(*pb.Round)
	changed.BalanceAfter += 6
	changed.TotalWin += 6
	b.history(entries([]*pb.Round{rs[0], changed, rs[2]}), nil)
	if b.t.mismatched != 1 || b.t.dups != 0 || b.t.diff != 6 {
		t.Fatalf("紀錄頁的局和當初不同要記一列、差額 6，不算重複結算：%+v", b.t)
	}
	b = tb.open()
	rs = tb.play(b, 1, 1)
	changed = proto.Clone(rs[0]).(*pb.Round)
	changed.BalanceBefore -= 2
	changed.BalanceAfter -= 2
	b.unacked(changed, nil)
	if b.t.mismatched != 1 || b.t.dups != 0 || b.t.diff != 2 || b.t.missBot != 0 {
		t.Fatalf("未確認的局和當初不同要記一列、差額 2：%+v", b.t)
	}
}

// 未確認的局：是手上待決的那一局就當成它的結果；記過的逐欄比；都不是就是 bot 少記。
func TestBookUnacked(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	r := tb.round(id(0), 0, 2, b.balance)
	if !b.unacked(r, &pendingSpin{id: id(0), lineBet: 2, commit: tb.commit}) || b.t.rows != 1 {
		t.Fatalf("待決的那一局要當成它的結果：%+v", b.t)
	}
	if b.unacked(r, nil) {
		t.Fatal("記過的局不是待決的")
	}
	clean(t, b)
	if b.unacked(tb.round(id(5), 5, 1, 0), nil) || b.t.missBot != 1 {
		t.Fatalf("bot 沒送過的局要記 bot 少記：%+v", b.t)
	}
}

// 惡意輸入：重送上一局拿回不同的結果（只有結算後餘額不同也算）是被接受、重複結算；拿回原結果是被拒。
// 其他不合法輸入拿到結果就是被接受。
func TestBookAttackOutcomes(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 1, 1)
	orig := b.rounds[id(0)]
	b.replayed(orig, rs[0])
	if b.t.mal.Rejected != 1 || b.t.mal.Accepted != 0 {
		t.Fatalf("拿回原結果是被拒：%+v", b.t.mal)
	}
	again := proto.Clone(rs[0]).(*pb.Round)
	again.BalanceAfter++
	b.replayed(orig, again)
	if b.t.mal.Accepted != 1 || b.t.dups != 1 {
		t.Fatalf("結算後餘額不同就是再結算了一次：%+v", b.t)
	}
	b.attackAccepted(AttackBadLineBet, tb.round(id(1), 1, 3, b.balance))
	if b.t.mal.Accepted != 2 || b.t.rows != 2 {
		t.Fatalf("不合法的線注拿到結果是被接受，照伺服器做的事記帳：%+v", b.t)
	}
}

// 逐欄比對：結算前後餘額只要有一個不同就算不同。
func TestDiffRoundBalances(t *testing.T) {
	tb := newTable(t)
	r := tb.round(id(0), 0, 1, startBalance)
	for name, mod := range map[string]func(x *pb.Round){
		"結算前餘額": func(x *pb.Round) { x.BalanceBefore++ },
		"結算後餘額": func(x *pb.Round) { x.BalanceAfter++ },
	} {
		x := proto.Clone(r).(*pb.Round)
		mod(x)
		if diffRound(r, x) == "" {
			t.Errorf("%s不同要算不同", name)
		}
	}
}

// 紀錄頁帶著已結束種子期的伺服器種子：收尾換種子的回覆遺失時，靠它驗算那一期，不會整期算成沒驗到。
// 種子期結束（bot 啟用了下一期；收尾換種子的回覆遺失、重連時伺服器已換成下一期也一樣）之後，紀錄頁帶的伺服器種子拿來驗算。
func TestBookHistoryRevealsEndedEpochs(t *testing.T) {
	tb := newTable(t)
	for name, c := range map[string]struct {
		seed       fair.Seed
		mismatched int
	}{
		"種子對": {tb.seed, 0},
		"種子錯": {fair.Seed{}, 3},
	} {
		t.Run(name, func(t *testing.T) {
			b := tb.open()
			es := entries(tb.play(b, 3, 1))
			for _, e := range es {
				e.ServerSeed = hex.EncodeToString(c.seed[:])
			}
			tb.end(b)
			b.history(es, tb.cat)
			b.unverified()
			if b.t.unverified != 0 || b.t.mismatched != c.mismatched {
				t.Fatalf("紀錄頁揭露的種子要拿來驗算：%+v", b.t)
			}
		})
	}
}

// end 是 bot 啟用了下一個種子期之後：這一期結束，伺服器種子可以揭露。
func (tb *table) end(b *book) {
	next := strings.Repeat("ab", 32)
	b.asked(next, "client-seed-2")
	b.seedState("進場時的種子期", &pb.ActiveSeed{Commit: next, ClientSeed: "client-seed-2"})
}

func withSeed(es []*pb.HistoryEntry, s fair.Seed) []*pb.HistoryEntry {
	for _, e := range es {
		e.ServerSeed = hex.EncodeToString(s[:])
	}
	return es
}

// 還在用的種子期，紀錄頁的伺服器種子是空字串（game.proto HistoryEntry）。帶了就是揭露前外洩：拿到的人算得出這一期之後的每一局。
// 記一列外洩，而且這個種子不拿來驗算，驗算以換種子時揭露的為準：揭露錯的照樣每一局重算不符。
func TestBookHistoryActiveSeedLeak(t *testing.T) {
	tb := newTable(t)
	var wrong fair.Seed
	for i := range wrong {
		wrong[i] = 1
	}
	for name, c := range map[string]struct {
		reveal     fair.Seed
		mismatched int
	}{
		"換種子時揭露對的種子": {tb.seed, 1},
		"換種子時揭露錯的種子": {wrong, 4},
	} {
		t.Run(name, func(t *testing.T) {
			b := tb.open()
			es := withSeed(entries(tb.play(b, 3, 1)), tb.seed)
			b.history(es, tb.cat)
			b.history(es, tb.cat) // 收尾重試會再讀一次紀錄頁：同一期的外洩只算一列
			if b.t.mismatched != 1 || len(b.t.examples) != 1 || !strings.Contains(b.t.examples[0].What, "揭露前外洩") {
				t.Fatalf("紀錄頁帶了還在用的種子期的伺服器種子，要記一列外洩：%+v", b.t)
			}
			for _, rec := range b.rounds {
				if rec.checked {
					t.Fatalf("外洩的種子不能把局標成已驗算：%s", rec.id)
				}
			}
			tb.end(b)
			b.verify(tb.commit, hex.EncodeToString(c.reveal[:]), tb.cat)
			b.unverified()
			if b.t.unverified != 0 || b.t.mismatched != c.mismatched {
				t.Fatalf("外洩的種子不拿來驗算：%+v", b.t)
			}
		})
	}
}

// 同一個種子期前後揭露了兩個不同的伺服器種子，至少一個是錯的：記一列，不因為局已經驗過就跳過。揭露同一個種子不算；
// 比對的基準是第一次拿來驗算的種子，之後再揭露回那一個也不算。
func TestBookRevealConflict(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, 3, 1)
	tb.end(b)
	b.history(withSeed(entries(rs), tb.seed), tb.cat)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	clean(t, b)
	var wrong fair.Seed
	b.verify(tb.commit, hex.EncodeToString(wrong[:]), tb.cat)
	b.verify(tb.commit, hex.EncodeToString(tb.seed[:]), tb.cat)
	if b.t.mismatched != 1 || len(b.t.examples) != 1 || !strings.Contains(b.t.examples[0].What, "前後揭露了不同的伺服器種子") {
		t.Fatalf("同一個種子期揭露了不同的種子要記一列：%+v", b.t)
	}
}

// game-rules §9.1、§9.2：協定的局紀錄轉成驗算輸入時，面額與每一轉（免費遊戲的停點、盤面、贏分，鎖定重轉的面額）都要帶上；
// 少帶的話，有追加流程的局重算出來有子局、紀錄這邊沒有，會被判成驗算不符。
func TestFairRoundCarriesValuesAndSubs(t *testing.T) {
	t.Parallel()
	h := strings.Repeat("ab", 32)
	in := &pb.Round{
		Version: &pb.Version{Id: "v", Hash: h}, Commit: h, ClientSeed: "c", Nonce: 7, LineBet: 2,
		Stops: []int32{1, 2}, Window: []string{"A", "C"}, TotalBet: 50, TotalWin: 80,
		Wins:   []*pb.Win{{Line: 0, Symbol: "C", Count: 2, Multiplier: 40, Amount: 80}},
		Values: []int64{0, 20},
		FreeSpins: []*pb.FreeSpin{
			{Index: 1, Values: []int64{10, 20}},
			{Index: 2, Stops: []int32{3, 4}, Window: []string{"C", "A"}, Wins: []*pb.Win{{Line: 1, Symbol: "A", Count: 3, Multiplier: 2, Amount: 4}}},
		},
	}
	got, err := fairRound(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []fair.Sub{
		{Index: 1, Values: []int64{10, 20}},
		{Index: 2, Stops: []int{3, 4}, Window: []string{"C", "A"}, Wins: []fair.Win{{Line: 1, Symbol: "A", Count: 3, Multiplier: 2, Amount: 4}}},
	}
	if fmt.Sprint(got.Values) != "[0 20]" || fmt.Sprintf("%+v", got.Subs) != fmt.Sprintf("%+v", want) {
		t.Errorf("面額 %v、子局 %+v；應為 [0 20]、%+v", got.Values, got.Subs, want)
	}
	if fmt.Sprint(got.Stops) != "[1 2]" || len(got.Wins) != 1 || got.Wins[0].Amount != 80 {
		t.Errorf("基本局 %+v", got)
	}
}

// 結果檔的 RTP 照回報算（SPEC §6.1、engine.md §5.8）：判獎贏分加這一局存入的值，和數學報告的理論 RTP 同一個口徑。
// 總贏分含滿格的付出，付出是之前存入的值延後入帳，不能再算一次。
func TestRoundReturn(t *testing.T) {
	meter := func(banked int64) *pb.Meter { return &pb.Meter{Banked: banked} }
	for _, c := range []struct {
		name string
		r    *pb.Round
		want int64
	}{
		{"沒有收集條的款式：等於總贏分", &pb.Round{TotalWin: 40}, 40},
		{"存入 16、沒中", &pb.Round{MeterBefore: meter(0), MeterAfter: meter(16)}, 16},
		{"局前 136、存入 16 滿格付出 152、判獎 40", &pb.Round{TotalWin: 192, MeterBefore: meter(136), MeterAfter: meter(0), MeterPaid: 152}, 56},
		{"沒有花蜜、中 30", &pb.Round{TotalWin: 30, MeterBefore: meter(8), MeterAfter: meter(8)}, 30},
	} {
		if got := roundReturn(c.r); got != c.want {
			t.Errorf("%s：回報 %d，應是 %d", c.name, got, c.want)
		}
	}
}
