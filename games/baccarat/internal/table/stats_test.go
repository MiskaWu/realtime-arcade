package table

import (
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

type acceptedRec struct {
	round string
	p     ledger.PlayerID
	bet   ledger.BetID
	at    time.Time
}

type settledRec struct {
	round string
	at    time.Time
	bets  []SettledBet
}

type voidedRec struct {
	round string
	at    time.Time
}

// statsRec 記下牌桌寫的結算紀錄。
type statsRec struct {
	accepted []acceptedRec
	settled  []settledRec
	voided   []voidedRec
}

func (s *statsRec) Accepted(round string, p ledger.PlayerID, bet ledger.BetID, at time.Time) {
	s.accepted = append(s.accepted, acceptedRec{round, p, bet, at})
}

func (s *statsRec) Settled(round string, at time.Time, bets []SettledBet) {
	s.settled = append(s.settled, settledRec{round, at, slices.Clone(bets)})
}

func (s *statsRec) Voided(round string, at time.Time) {
	s.voided = append(s.voided, voidedRec{round, at})
}

// 牌桌寫營運統計的遊戲那一側（platform/opsmetrics/SPEC.md §6.3；RULES.md「營運統計」）：
// 扣款成功的注記一筆收下（被拒的不記）；一手全部了結後記一筆結算，時刻是發完牌、進結算的那一刻，
// 每一注帶區、本金、種類與拿回的積分；排空時作廢的局記一筆作廢，時刻是作廢的那一刻。重送同一注不多記。
func TestTableWritesStats(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var s statsRec
	r.c.cfg.Stats = &s
	r.join(alice)
	r.join(bob)
	round := r.c.roundID
	opened := r.now
	a1 := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	r.step(time.Second)
	a2 := r.mustBet(alice, pb.Area_AREA_TIE, 20)
	b1 := r.mustBet(bob, pb.Area_AREA_BANKER, 200)
	r.bet(alice, a1) // 重送：不多記
	if m := r.bet(bob, &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_PLAYER, Amount: 2_000_000}); m.GetBetRejected() == nil {
		t.Fatalf("超過上限的注應被拒：%v", m)
	}
	wantAccepted := []acceptedRec{
		{round, alice, betKey(string(a1.GetBetId())), opened},
		{round, alice, betKey(string(a2.GetBetId())), opened.Add(time.Second)},
		{round, bob, betKey(string(b1.GetBetId())), opened.Add(time.Second)},
	}
	if !slices.Equal(s.accepted, wantAccepted) {
		t.Fatalf("收下的紀錄\n得到 %+v\n要   %+v", s.accepted, wantAccepted)
	}
	if len(s.settled) != 0 {
		t.Fatalf("還沒發牌就寫了結算：%+v", s.settled)
	}
	for r.c.phase != pb.TablePhase_TABLE_PHASE_DEALING {
		at, ok := r.c.nextWake()
		if !ok {
			t.Fatalf("推進不到發牌，停在 %v", r.c.phase)
		}
		r.step(max(at.Sub(r.now), 0))
	}
	dealUntil := time.UnixMilli(r.c.dealt.GetDealUntilMs())
	r.step(dealUntil.Sub(r.now) + 1500*time.Millisecond) // 晚一點才處理：結算紀錄的時刻仍是發完牌，不是處理的當下
	if r.c.phase != pb.TablePhase_TABLE_PHASE_RESULT {
		t.Fatalf("發完牌後應進結果，停在 %v", r.c.phase)
	}
	if len(s.settled) != 1 || s.settled[0].round != round || !s.settled[0].at.Equal(dealUntil) {
		t.Fatalf("結算紀錄要一筆、時刻是發完牌 %v，得到 %+v", dealUntil, s.settled)
	}
	want := map[ledger.BetID]SettledBet{}
	for _, b := range []struct {
		p    ledger.PlayerID
		cmd  *pb.PlaceBet
		area rules.Area
	}{{alice, a1, rules.AreaPlayer}, {alice, a2, rules.AreaTie}, {bob, b1, rules.AreaBanker}} {
		st, err := sim.Settle(b.area, int64(b.cmd.GetAmount()), r.c.result.Outcome)
		if err != nil {
			t.Fatal(err)
		}
		id := betKey(string(b.cmd.GetBetId()))
		want[id] = SettledBet{Player: b.p, Bet: id, Area: b.area, Stake: st.Stake, Kind: st.Kind, Return: st.Return()}
	}
	got := s.settled[0].bets
	if len(got) != len(want) {
		t.Fatalf("結算紀錄的注 %+v，要 %d 筆", got, len(want))
	}
	for _, b := range got {
		if want[b.Bet] != b {
			t.Errorf("結算紀錄 %+v，要 %+v", b, want[b.Bet])
		}
	}

	// 沒有注的局：不記結算；排空時作廢，記一筆作廢。
	r.step(ResultHold)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN {
		t.Fatalf("結果展示後應開新局，停在 %v", r.c.phase)
	}
	next := r.c.roundID
	r.step(time.Second)
	r.c.drain(t.Context(), r.now)
	if !slices.Equal(s.voided, []voidedRec{{next, r.now}}) || len(s.settled) != 1 {
		t.Fatalf("作廢紀錄 %+v、結算紀錄 %d 筆，要作廢 %s 於 %v、結算仍 1 筆", s.voided, len(s.settled), next, r.now)
	}
}
