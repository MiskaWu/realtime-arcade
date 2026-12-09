package gameday

import (
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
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

func (tb *table) machine() *sim.Machine { return tb.cat.cat.Titles()[0].Versions[0].Machine }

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
	b.activated(&pb.ActiveSeed{Commit: tb.commit, ClientSeed: tb.client})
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
	b.history(entries(rs))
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
		"結算前餘額不是 bot 的帳": {func(r *pb.Round) { r.BalanceBefore += 7; r.BalanceAfter += 7 }, 7},
		"結算後餘額算錯":        {func(r *pb.Round) { r.BalanceAfter += 3 }, 3},
		"各線贏分加總和總贏分不同":   {func(r *pb.Round) { r.TotalWin += 5; r.BalanceAfter += 5 }, 5},
		"總押注不是線注 × 線數":   {func(r *pb.Round) { r.TotalBet = 1; r.BalanceAfter += 19 }, 19},
		"序號跳號":           {func(r *pb.Round) { r.Nonce = 3 }, 2},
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
	b.history(es)
	if b.t.missBot != 1 || b.t.missServer != 1 || b.t.dups != 1 {
		t.Fatalf("應各記一筆：bot 少記、伺服器少記、重複：%+v", b.t)
	}
}

// 局紀錄只對最近 historyLimit 局：更早的局伺服器已修剪，不算伺服器少記。
func TestBookHistoryOnlyRecent(t *testing.T) {
	tb := newTable(t)
	b := tb.open()
	rs := tb.play(b, historyLimit+5, 1)
	b.history(entries(rs[5:]))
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
