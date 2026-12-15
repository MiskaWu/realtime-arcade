package table

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

const alice, bob ledger.PlayerID = "alice", "bob"

// rig 是一張不含 goroutine 與網路的牌桌：時間由測試推進，送出的訊息全部記下來。
type rig struct {
	t     *testing.T
	c     *core
	led   *ledger.Memory
	now   time.Time
	on    map[ledger.PlayerID]bool
	inbox map[ledger.PlayerID][]*pb.ServerMessage
	sent  []*pb.ServerMessage // 全部訊息，依送出順序
	seeds []fairness.Seed     // 依序發給每一局的種子
	nbet  int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{
		t: t, led: ledger.NewMemory(), now: time.Unix(1_800_000_000, 0),
		on: map[ledger.PlayerID]bool{}, inbox: map[ledger.PlayerID][]*pb.ServerMessage{},
	}
	r.c = newCore(coreConfig{
		TableID: "t1", Ledger: r.led, Out: r, Logger: slog.New(slog.DiscardHandler),
		NewSeed: func() fairness.Seed {
			s := fairness.Seed(sha256.Sum256(fmt.Appendf(nil, "%s-%d", t.Name(), len(r.seeds))))
			r.seeds = append(r.seeds, s)
			return s
		},
	})
	return r
}

func (r *rig) send(p ledger.PlayerID, m *pb.ServerMessage) {
	r.sent = append(r.sent, m)
	if r.on[p] {
		r.inbox[p] = append(r.inbox[p], m)
	}
}

func (r *rig) broadcast(m *pb.ServerMessage) {
	r.sent = append(r.sent, m)
	for p := range r.on {
		r.inbox[p] = append(r.inbox[p], m)
	}
}

func (r *rig) join(p ledger.PlayerID) *pb.TableSnapshot {
	r.t.Helper()
	r.c.advance(r.t.Context(), r.now) // 和 Table.Run 一樣：先推進到現在，再登記連線
	r.on[p] = true
	n := len(r.inbox[p])
	if err := r.c.join(r.t.Context(), r.now, p, string(p)); err != nil {
		r.t.Fatal(err)
	}
	if len(r.inbox[p]) == n || r.inbox[p][n].GetTableSnapshot() == nil {
		r.t.Fatalf("%s 連上後的第一則不是快照", p)
	}
	return r.inbox[p][n].GetTableSnapshot()
}

func (r *rig) leave(p ledger.PlayerID) {
	delete(r.on, p)
	r.c.leave(r.t.Context(), p)
}

func (r *rig) step(d time.Duration) {
	r.now = r.now.Add(d)
	r.c.advance(r.t.Context(), r.now)
}

func (r *rig) newID() []byte {
	r.nbet++
	id := sha256.Sum256(fmt.Appendf(nil, "bet-%d", r.nbet))
	return id[:16]
}

// bet 送一注，回傳伺服器給這位玩家的回覆。
func (r *rig) bet(p ledger.PlayerID, b *pb.PlaceBet) *pb.ServerMessage {
	r.t.Helper()
	n := len(r.inbox[p])
	r.c.bet(r.t.Context(), r.now, p, b)
	for _, m := range r.inbox[p][n:] {
		if m.GetBetAccepted() != nil || m.GetBetRejected() != nil || m.GetBetPending() != nil {
			return m
		}
	}
	r.t.Fatalf("%s 的注沒有回覆", p)
	return nil
}

func (r *rig) mustBet(p ledger.PlayerID, area pb.Area, amount uint32) *pb.PlaceBet {
	r.t.Helper()
	b := &pb.PlaceBet{RoundId: r.c.roundID, BetId: r.newID(), Area: area, Amount: amount}
	if m := r.bet(p, b); m.GetBetAccepted() == nil {
		r.t.Fatalf("這注應該被接受，得到 %v", m)
	}
	return b
}

func (r *rig) balance(p ledger.PlayerID) int64 {
	r.t.Helper()
	b, err := r.led.Balance(r.t.Context(), p)
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

// last 找某位玩家最後一則符合的訊息。
func last[T any](msgs []*pb.ServerMessage, pick func(*pb.ServerMessage) *T) *T {
	for i := len(msgs) - 1; i >= 0; i-- {
		if v := pick(msgs[i]); v != nil {
			return v
		}
	}
	return nil
}

// toResult 從收注推進到結果。
func (r *rig) toResult() {
	r.t.Helper()
	for range 10 {
		if r.c.phase == pb.TablePhase_TABLE_PHASE_RESULT {
			return
		}
		at, ok := r.c.nextWake()
		if !ok {
			break
		}
		r.step(max(at.Sub(r.now), 0))
	}
	r.t.Fatalf("推進不到結果，停在 %v", r.c.phase)
}

func TestRoundPlaysThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if s := r.join(alice); s.GetBalance() != ledger.NewPlayerGrant || s.GetPhase() != pb.TablePhase_TABLE_PHASE_PAUSED {
		t.Fatalf("第一位玩家的快照不對：%v", s)
	}
	opened := last(r.inbox[alice], (*pb.ServerMessage).GetRoundOpened)
	if opened == nil || len(opened.GetSeedCommit()) != 32 || opened.GetClosesAtMs() != r.now.Add(BetWindow).UnixMilli() {
		t.Fatalf("開局訊息不對：%v", opened)
	}
	b := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	if acc := last(r.inbox[alice], (*pb.ServerMessage).GetBetAccepted); acc.GetBalance() != 9900 || acc.GetResent() {
		t.Fatalf("接受的回覆不對：%v", acc)
	}
	r.step(BetWindow)
	dealt := last(r.inbox[alice], (*pb.ServerMessage).GetDealt)
	if dealt == nil || r.c.phase != pb.TablePhase_TABLE_PHASE_DEALING {
		t.Fatalf("截止後沒有發牌，停在 %v", r.c.phase)
	}
	want := sim.Resolve(sim.Deal(&r.seeds[0]))
	if len(dealt.GetCards()) != int(want.Used) || dealt.GetWinner() != pb.Area(want.Outcome) ||
		dealt.GetPlayerPoints() != uint32(want.PlayerPoint) || dealt.GetBankerPoints() != uint32(want.BankerPoint) {
		t.Fatalf("發的牌 %v 和種子算出來的 %+v 不同", dealt, want)
	}
	wantUntil := r.now.Add(4*DealFirstFour + time.Duration(want.Used-4)*DealThirdCard + DealPause)
	if dealt.GetDealUntilMs() != wantUntil.UnixMilli() {
		t.Fatalf("翻牌結束時刻 %d，應為 %d", dealt.GetDealUntilMs(), wantUntil.UnixMilli())
	}
	r.step(wantUntil.Sub(r.now))
	res, mine := last(r.inbox[alice], (*pb.ServerMessage).GetRoundResult), last(r.inbox[alice], (*pb.ServerMessage).GetMyResult)
	if res == nil || mine == nil {
		t.Fatal("翻完牌沒有結果")
	}
	if sum := sha256.Sum256(res.GetSeed()); !bytes.Equal(sum[:], opened.GetSeedCommit()) {
		t.Fatal("公開的種子和承諾對不上")
	}
	st, err := sim.Settle(rules.AreaPlayer, 100, want.Outcome)
	if err != nil {
		t.Fatal(err)
	}
	if got := mine.GetReturns(); len(got) != 1 || !bytes.Equal(got[0].GetBetId(), b.GetBetId()) || int64(got[0].GetReturned()) != st.Return() {
		t.Fatalf("回報 %v，應拿回 %d", got, st.Return())
	}
	if int64(mine.GetBalance()) != 9900+st.Return() || r.balance(alice) != 9900+st.Return() {
		t.Fatalf("結算後餘額 %d，應為 %d", mine.GetBalance(), 9900+st.Return())
	}
	r.step(ResultHold)
	next := last(r.inbox[alice], (*pb.ServerMessage).GetRoundOpened)
	if next.GetRoundId() == opened.GetRoundId() || bytes.Equal(next.GetSeedCommit(), opened.GetSeedCommit()) {
		t.Fatal("展示結束後沒有開新局")
	}
}

func TestCardsGoToTheRightSide(t *testing.T) {
	t.Parallel()
	seen := map[int]bool{}
	for i := range 200 {
		seed := fairness.Seed(sha256.Sum256(fmt.Appendf(nil, "side-%d", i)))
		cards := sim.Deal(&seed)
		res := sim.Resolve(cards)
		seen[int(res.Used)] = true
		var pt, bt uint8
		for _, c := range dealtCards(cards, res, time.Unix(0, 0)) {
			switch c.GetSide() {
			case pb.Area_AREA_PLAYER:
				pt = (pt + sim.Card(c.GetCard()).Point()) % rules.PointModulo
			case pb.Area_AREA_BANKER:
				bt = (bt + sim.Card(c.GetCard()).Point()) % rules.PointModulo
			case pb.Area_AREA_UNSPECIFIED, pb.Area_AREA_TIE:
				t.Fatalf("牌發給了 %v", c.GetSide())
			}
		}
		if pt != res.PlayerPoint || bt != res.BankerPoint {
			t.Fatalf("種子 %d：照發給兩邊的牌加起來是 %d 對 %d，應為 %d 對 %d", i, pt, bt, res.PlayerPoint, res.BankerPoint)
		}
	}
	if !seen[4] || !seen[5] || !seen[6] {
		t.Fatalf("種子沒涵蓋 4、5、6 張：%v", seen)
	}
}

func TestBetChecks(t *testing.T) {
	t.Parallel()
	const (
		player = pb.Area_AREA_PLAYER
		banker = pb.Area_AREA_BANKER
		tie    = pb.Area_AREA_TIE
	)
	cases := []struct {
		name string
		do   func(r *rig) *pb.PlaceBet
		want pb.BetRejectReason
	}{
		{"局號不符", func(*rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: "x", Area: player, Amount: 20} }, pb.BetRejectReason_BET_REJECT_REASON_ROUND_MISMATCH},
		{"沒有這一區", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: 9, Amount: 20} }, pb.BetRejectReason_BET_REJECT_REASON_BAD_AREA},
		{"零", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: player} }, pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT},
		{"不是 20 的倍數", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 30} }, pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT},
		{"一筆就超過上限", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: tie, Amount: 2020} }, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"閒一筆就超過 10,000", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 10_020} }, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"莊一筆就超過 10,000", func(r *rig) *pb.PlaceBet { return &pb.PlaceBet{RoundId: r.c.roundID, Area: banker, Amount: 10_020} }, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"莊累計超過 10,000", func(r *rig) *pb.PlaceBet { // 上限先於餘額檢查：餘額已用完，仍回超過上限
			r.mustBet(alice, banker, 10_000)
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: banker, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"最大的數字", func(r *rig) *pb.PlaceBet {
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: tie, Amount: 4294967280}
		}, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"累計超過上限", func(r *rig) *pb.PlaceBet {
			r.mustBet(alice, tie, 1980)
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: tie, Amount: 40}
		}, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT},
		{"積分不足", func(r *rig) *pb.PlaceBet {
			r.mustBet(alice, player, 10_000)
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: tie, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_INSUFFICIENT_BALANCE},
		{"晚到", func(r *rig) *pb.PlaceBet {
			r.step(BetWindow)
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_LATE},
		{"結果展示中", func(r *rig) *pb.PlaceBet {
			r.toResult()
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_LATE},
		{"停桌", func(r *rig) *pb.PlaceBet {
			r.c.drain(r.t.Context(), r.now)
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_TABLE_PAUSED},
		{"同一個編號、內容不同", func(r *rig) *pb.PlaceBet {
			b := r.mustBet(alice, player, 20)
			return &pb.PlaceBet{RoundId: r.c.roundID, BetId: b.GetBetId(), Area: player, Amount: 40}
		}, pb.BetRejectReason_BET_REJECT_REASON_BET_ID_CONFLICT},
		{"這一局的編號太多", func(r *rig) *pb.PlaceBet {
			for range BetIDsPerRound {
				r.mustBet(alice, player, 20)
			}
			return &pb.PlaceBet{RoundId: r.c.roundID, Area: player, Amount: 20}
		}, pb.BetRejectReason_BET_REJECT_REASON_TOO_MANY_BETS},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.join(alice)
			b := tc.do(r)
			if b.GetBetId() == nil {
				b.BetId = r.newID()
			}
			before := r.balance(alice)
			m := r.bet(alice, b).GetBetRejected()
			if m.GetReason() != tc.want || !bytes.Equal(m.GetBetId(), b.GetBetId()) {
				t.Fatalf("得到 %v，應為 %v", m, tc.want)
			}
			if r.balance(alice) != before {
				t.Fatal("被拒的注動到了積分")
			}
		})
	}
}

func TestLateBoundary(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	round := r.c.roundID
	r.now = r.now.Add(BetWindow - time.Millisecond)
	if m := r.bet(alice, &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_TIE, Amount: 20}); m.GetBetAccepted() == nil {
		t.Fatalf("截止前一刻應接受，得到 %v", m)
	}
	// 不先推進時間軸就直接送：actor 處理指令前要先把到期的截止推進完（table.md §1）。
	r.now = r.now.Add(time.Millisecond)
	if m := r.bet(alice, &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_TIE, Amount: 20}); m.GetBetRejected().GetReason() != pb.BetRejectReason_BET_REJECT_REASON_LATE {
		t.Fatalf("截止當刻應是晚到，得到 %v", m)
	}
	if got := r.balance(alice); got != 9980 {
		t.Fatalf("餘額 %d，應只扣一注", got)
	}
}

// 重複、亂序、重送都只扣一次、只結算一次（憲法第 1 條）。
func TestResendSettlesOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	b1, b2 := r.mustBet(alice, pb.Area_AREA_PLAYER, 100), r.mustBet(alice, pb.Area_AREA_BANKER, 200)
	resend := func(when string) {
		for _, b := range []*pb.PlaceBet{b2, b1, b1, b2} {
			before := r.balance(alice)
			acc := r.bet(alice, b).GetBetAccepted()
			if acc == nil || !acc.GetResent() || acc.GetBet().GetAmount() != b.GetAmount() {
				t.Fatalf("%s重送得到 %v", when, acc)
			}
			if r.balance(alice) != before {
				t.Fatalf("%s重送動到了積分", when)
			}
		}
	}
	resend("下注中")
	r.step(BetWindow)
	resend("發牌中")
	round := r.c.roundID
	r.toResult()
	resend("結果展示中")
	after := r.balance(alice)
	r.step(ResultHold)
	resend("下一局")
	if r.balance(alice) != after {
		t.Fatal("重送讓結算發生了兩次")
	}
	tot, err := r.led.RoundTotals(t.Context(), ledger.RoundID(round))
	if err != nil {
		t.Fatal(err)
	}
	if n := tot[sim.KindLose].Count + tot[sim.KindPush].Count + tot[sim.KindPayout].Count; tot[sim.KindBet].Count != 2 || n != 2 || tot[sim.KindRefund].Count != 0 {
		t.Fatalf("帳本上這局的交易不對：%+v", tot)
	}
	// 被拒的注重送也回同一個結果。
	late := &pb.PlaceBet{RoundId: r.c.roundID, BetId: r.newID(), Area: pb.Area_AREA_TIE, Amount: 30}
	r.bet(alice, late)
	if m := r.bet(alice, late).GetBetRejected(); !m.GetResent() || m.GetReason() != pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT {
		t.Fatalf("被拒的注重送得到 %v", m)
	}
}

// 同一位玩家開兩個分頁、斷線重連、跨階段重送：每注只扣一次、只結算一次，個人結果只送一次，帳本上這局恰好兩筆押注、
// 兩筆了結（憲法第 3 條）。第二個分頁連上時 Table.join 換掉舊連線，對 core 是同一位玩家再 join 一次、不先 leave；
// 舊分頁還在路上的注照樣以同一位玩家送到 core，所以「兩個分頁都送」就是同一則注送兩次。
func TestSettleOnceAcrossTabsAndReconnects(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice) // 第一個分頁
	start := r.balance(alice)
	b1 := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	if s := r.join(alice); len(s.GetMyBets()) != 1 { // 第二個分頁取代第一個
		t.Fatalf("第二個分頁的快照應帶第一個分頁押的注：%v", s.GetMyBets())
	}
	resent := func(when string, bets ...*pb.PlaceBet) {
		t.Helper()
		for _, b := range bets {
			before := r.balance(alice)
			if acc := r.bet(alice, b).GetBetAccepted(); acc == nil || !acc.GetResent() {
				t.Fatalf("%s：同一注再送一次應回「重送」的接受，得到 %v", when, acc)
			}
			if r.balance(alice) != before {
				t.Fatalf("%s：同一注再送一次動到了積分", when)
			}
		}
	}
	resent("兩個分頁都送第一注", b1, b1)
	b2 := r.mustBet(alice, pb.Area_AREA_BANKER, 200) // 第二個分頁押新的一注
	resent("舊分頁晚到的同一則", b2)
	charged := r.balance(alice)
	if start-charged != 300 {
		t.Fatalf("兩注合計 300，實際扣了 %d", start-charged)
	}
	r.leave(alice) // 下注中斷線重連
	r.join(alice)
	resent("重連後重送", b2, b1)
	r.step(BetWindow)
	r.leave(alice) // 發牌中斷線重連
	r.join(alice)
	resent("發牌中重送", b1, b2)
	round, n := r.c.roundID, len(r.inbox[alice])
	r.toResult()
	var results []*pb.MyResult
	for _, m := range r.inbox[alice][n:] {
		if m.GetMyResult().GetRoundId() == round {
			results = append(results, m.GetMyResult())
		}
	}
	if len(results) != 1 {
		t.Fatalf("個人結果應只送一次，送了 %d 次", len(results))
	}
	if ret := results[0].GetReturns(); len(ret) != 2 || !bytes.Equal(ret[0].GetBetId(), b1.GetBetId()) || !bytes.Equal(ret[1].GetBetId(), b2.GetBetId()) {
		t.Fatalf("個人結果應恰好列出這兩注各一次：%v", ret)
	}
	want := charged
	for _, b := range []struct {
		area  rules.Area
		stake int64
	}{{rules.AreaPlayer, 100}, {rules.AreaBanker, 200}} {
		st, err := sim.Settle(b.area, b.stake, r.c.result.Outcome)
		if err != nil {
			t.Fatal(err)
		}
		want += st.Return()
	}
	if got := r.balance(alice); got != want {
		t.Fatalf("結算後積分 %d，照結算函式應為 %d", got, want)
	}
	r.join(alice) // 結果展示中再開第三個分頁：快照附本局結果（只是顯示），不再結算
	resent("結果展示中重送", b1, b2)
	r.step(ResultHold)
	resent("下一局重送上一局的注", b2, b1)
	if got := r.balance(alice); got != want {
		t.Fatalf("結算之後再連線、再重送，積分從 %d 變成 %d", want, got)
	}
	tot, err := r.led.RoundTotals(t.Context(), ledger.RoundID(round))
	if err != nil {
		t.Fatal(err)
	}
	closed := tot[sim.KindLose].Count + tot[sim.KindPush].Count + tot[sim.KindPayout].Count
	if tot[sim.KindBet].Count != 2 || closed != 2 || tot[sim.KindRefund].Count != 0 {
		t.Fatalf("帳本上這局應恰好兩筆押注、兩筆了結：%+v", tot)
	}
	r.checkRoundClosed(round)
}

// 種子在結果之前不外流，牌在截止之前不外流。
func TestNothingLeaksEarly(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	r.step(BetWindow - time.Millisecond)
	r.leave(alice)
	r.join(alice)
	for _, m := range r.sent {
		if m.GetDealt() != nil || m.GetTableSnapshot().GetDealt() != nil {
			t.Fatal("截止前送出了牌")
		}
	}
	r.step(time.Millisecond)
	for r.c.phase == pb.TablePhase_TABLE_PHASE_DEALING {
		for _, m := range r.sent {
			if b, err := proto.Marshal(m); err != nil || bytes.Contains(b, r.seeds[0][:]) {
				t.Fatalf("結果之前送出了種子：%v %v", m, err)
			}
		}
		r.step(100 * time.Millisecond)
	}
}

func TestReconnectShowsTheRound(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	r.join(bob)
	b := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	r.mustBet(bob, pb.Area_AREA_PLAYER, 60)
	r.leave(alice)
	s := r.join(alice)
	if s.GetPhase() != pb.TablePhase_TABLE_PHASE_OPEN || s.GetRoundId() != r.c.roundID || s.GetClosesAtMs() == 0 || len(s.GetSeedCommit()) != 32 {
		t.Fatalf("下注中的快照不對：%v", s)
	}
	if got := s.GetMyBets(); len(got) != 1 || !bytes.Equal(got[0].GetBetId(), b.GetBetId()) || got[0].GetState() != pb.BetState_BET_STATE_ACCEPTED {
		t.Fatalf("快照裡自己的注不對：%v", got)
	}
	if tot := s.GetTotals(); len(tot) != 1 || tot[0].GetAmount() != 160 || tot[0].GetPlayers() != 2 || s.GetBalance() != 9900 {
		t.Fatalf("快照的合計或餘額不對：%v", s)
	}
	r.step(BetWindow)
	r.leave(alice)
	if s = r.join(alice); s.GetDealt() == nil || len(s.GetMyBets()) != 1 {
		t.Fatalf("發牌中的快照沒有牌或注：%v", s)
	}
	r.toResult()
	r.leave(alice)
	if s = r.join(alice); s.GetLastResult().GetRoundId() != r.c.roundID || s.GetResultUntilMs() == 0 || len(s.GetHistory()) != 1 {
		t.Fatalf("結果展示中的快照不對：%v", s)
	}
}

func TestResultWhileOffline(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	r.join(bob)
	r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	round := r.c.roundID
	r.leave(alice)
	r.toResult()
	r.step(ResultHold)
	s := r.join(alice)
	if !bytes.Equal(s.GetLastResult().GetSeed(), r.seeds[0][:]) {
		t.Fatal("離線期間的結果附的不是那一局的種子（可能洩漏下一局）")
	}
	if s.GetLastResult().GetRoundId() != round || s.GetBalance() != s.GetLastResult().GetBalance() || len(s.GetMyBets()) != 0 {
		t.Fatalf("離線期間結算的局，回來看不到：%v", s)
	}
	r.leave(alice)
	if s = r.join(alice); s.GetLastResult() != nil {
		t.Fatal("看過的結果又送了一次")
	}
}

// 離線時結算的那局，回來的第一份快照一定附上，不論牌桌當下在哪個階段（protocol.md §5.2、table §9）；附過一次就不再附。
// 下一局的結果展示中重連時，原本被「本局自己的結果」（他本局沒注，是空的）蓋掉，那局的結果就永遠看不到（#79，lessons L-803）。
// 同一局的結果展示中回來時，附的本局結果就是離線那局：附過了，之後再重連不能再附（#95 快審，lessons L-803）。
// again 在第二次重連前推進牌桌：同一局的結果展示期間每次重連都附本局結果是規格，所以要等到下一局才看得出有沒有再附。
func TestMissedResultInEveryPhase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		phase pb.TablePhase
		to    func(r *rig)
		again func(r *rig)
	}{
		{"同一局結果展示中", pb.TablePhase_TABLE_PHASE_RESULT, func(*rig) {}, func(r *rig) { r.step(ResultHold) }},
		{"下一局收注中", pb.TablePhase_TABLE_PHASE_OPEN, func(r *rig) { r.step(ResultHold) }, nil},
		{"下一局發牌中", pb.TablePhase_TABLE_PHASE_DEALING, func(r *rig) {
			r.step(ResultHold)
			r.mustBet(bob, pb.Area_AREA_BANKER, 60)
			r.step(BetWindow)
		}, nil},
		{"下一局結果展示中", pb.TablePhase_TABLE_PHASE_RESULT, func(r *rig) {
			r.step(ResultHold)
			r.mustBet(bob, pb.Area_AREA_BANKER, 60)
			r.toResult()
		}, nil},
		{"停桌中", pb.TablePhase_TABLE_PHASE_PAUSED, func(r *rig) {
			r.leave(bob)
			r.step(ResultHold)
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			r.join(alice)
			r.join(bob)
			r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
			missed := r.c.roundID
			r.leave(alice)
			r.toResult()
			tc.to(r)
			if r.c.phase != tc.phase {
				t.Fatalf("測試的前提沒成立：牌桌在 %v，應在 %v", r.c.phase, tc.phase)
			}
			s := r.join(alice)
			if got := s.GetLastResult(); got.GetRoundId() != missed || len(got.GetReturns()) != 1 || got.GetBalance() != s.GetBalance() {
				t.Fatalf("離線時結算的那局（%s），回來的快照沒有附上：%v", missed, got)
			}
			r.leave(alice)
			if tc.again != nil {
				tc.again(r)
			}
			if s = r.join(alice); s.GetLastResult() != nil {
				t.Fatalf("看過的結果又附了一次（牌桌在 %v）：%v", r.c.phase, s.GetLastResult())
			}
		})
	}
}

func TestTablePausesWithoutPlayers(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if _, ok := r.c.nextWake(); ok {
		t.Fatal("沒有玩家的牌桌不該排計時")
	}
	r.join(alice)
	r.leave(alice)
	r.toResult()
	r.step(ResultHold)
	if _, ok := r.c.nextWake(); ok || r.c.phase != pb.TablePhase_TABLE_PHASE_PAUSED {
		t.Fatalf("玩家走光後應停桌，停在 %v", r.c.phase)
	}
	n := r.c.roundID
	r.join(bob)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN || r.c.roundID == n {
		t.Fatal("有人進來應立刻開新局")
	}
}

func TestDrain(t *testing.T) {
	t.Parallel()
	t.Run("沒有注就作廢並公開種子", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		r.join(alice)
		r.c.drain(t.Context(), r.now)
		v := last(r.inbox[alice], (*pb.ServerMessage).GetRoundVoided)
		if v.GetReason() != pb.VoidReason_VOID_REASON_DRAINING || !bytes.Equal(v.GetSeed(), r.seeds[0][:]) || !r.c.drained() {
			t.Fatalf("排空時的作廢不對：%v", v)
		}
		if p := last(r.inbox[alice], (*pb.ServerMessage).GetTablePaused); p.GetReason() != pb.PauseReason_PAUSE_REASON_DRAINING {
			t.Fatalf("停桌原因不對：%v", p)
		}
	})
	t.Run("有注就打完這一局", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		r.join(alice)
		r.mustBet(alice, pb.Area_AREA_TIE, 20)
		r.c.drain(t.Context(), r.now)
		if r.c.drained() {
			t.Fatal("還有注就停桌了")
		}
		for !r.c.drained() {
			at, ok := r.c.nextWake()
			if !ok {
				t.Fatal("排空卡住了")
			}
			r.step(max(at.Sub(r.now), 0))
		}
		if last(r.inbox[alice], (*pb.ServerMessage).GetMyResult) == nil {
			t.Fatal("排空前的注沒有結算")
		}
	})
	t.Run("展示中立刻停桌", func(t *testing.T) {
		t.Parallel()
		r := newRig(t)
		r.join(alice)
		r.toResult()
		r.c.drain(t.Context(), r.now)
		if !r.c.drained() {
			t.Fatalf("停在 %v", r.c.phase)
		}
		r.join(bob)
		if !r.c.drained() {
			t.Fatal("排空後又開了新局")
		}
	})
}

// 亂下注、重送、進出：任何時候積分守恆、餘額不為負；每局結束託管歸零、每注恰好了結一次。
func TestLedgerInvariants(t *testing.T) {
	t.Parallel()
	seeds := []fairness.Seed{{1}, {2}, {3}, {}}
	if _, err := rand.Read(seeds[3][:]); err != nil {
		t.Fatal(err)
	}
	for _, seed := range seeds {
		t.Run(hex.EncodeToString(seed[:4]), func(t *testing.T) {
			t.Parallel()
			t.Logf("種子 %x", seed)
			r := newRig(t)
			var n uint64
			pick := func(k uint64) uint64 { n++; return fairness.Uniform(fairness.PRF(&seed, 9, n), k) }
			players := []ledger.PlayerID{"a", "b", "c", "d"}
			for _, p := range players {
				r.join(p)
			}
			var old []*pb.PlaceBet
			owner := map[string]ledger.PlayerID{}
			done, round := 0, r.c.roundID
			for range 4000 {
				p := players[pick(4)]
				switch pick(6) {
				case 0, 1, 2:
					b := &pb.PlaceBet{RoundId: r.c.roundID, BetId: r.newID(), Area: pb.Area(pick(5)), Amount: uint32(pick(130)) * 10}
					owner[string(b.GetBetId())] = p
					old = append(old, b)
					if r.on[p] {
						r.bet(p, b)
					}
				case 3:
					if len(old) > 0 {
						b := old[pick(uint64(len(old)))]
						if q := owner[string(b.GetBetId())]; r.on[q] {
							r.bet(q, b)
						}
					}
				case 4:
					if r.on[p] {
						r.leave(p)
					} else {
						r.join(p)
					}
				case 5:
					r.step(time.Duration(pick(3000)) * time.Millisecond)
				}
				if r.c.roundID != round {
					r.checkRoundClosed(round)
					round, done = r.c.roundID, done+1
				}
				r.checkConservation(players)
			}
			if done < 20 {
				t.Fatalf("只打完 %d 局", done)
			}
		})
	}
}

func (r *rig) checkConservation(players []ledger.PlayerID) {
	r.t.Helper()
	ctx := r.t.Context()
	var sum int64
	for _, p := range players {
		b := r.balance(p)
		if b < 0 {
			r.t.Fatalf("%s 的餘額是 %d", p, b)
		}
		sum += b
	}
	h, err1 := r.led.House(ctx)
	e, err2 := r.led.Escrow(ctx, ledger.RoundID(r.c.roundID))
	g, err3 := r.led.Granted(ctx)
	gone, err4 := r.led.Retired(ctx)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		r.t.Fatal(err1, err2, err3, err4)
	}
	if sum+h+e+gone != g {
		r.t.Fatalf("積分不守恆：玩家 %d＋莊家 %d＋託管 %d＋移出帳本 %d ≠ 發出 %d", sum, h, e, gone, g)
	}
}

func (r *rig) checkRoundClosed(round string) {
	r.t.Helper()
	ctx := r.t.Context()
	e, err1 := r.led.Escrow(ctx, ledger.RoundID(round))
	tot, err2 := r.led.RoundTotals(ctx, ledger.RoundID(round))
	if err1 != nil || err2 != nil {
		r.t.Fatal(err1, err2)
	}
	closed := tot[sim.KindLose].Count + tot[sim.KindPush].Count + tot[sim.KindPayout].Count + tot[sim.KindRefund].Count
	if e != 0 || closed != tot[sim.KindBet].Count {
		r.t.Fatalf("%s 結束後託管 %d、押了 %d 注卻了結 %d 次", round, e, tot[sim.KindBet].Count, closed)
	}
}
