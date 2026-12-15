//go:build integration

package app

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// 憲法第 1 條的 L3（惡意用戶端）：經過真的連線送偽造與過期的局號、截止後下注、不是押注單位的倍數、
// 一筆或累計超過每區上限、超過注單編號上限、同一個注單編號改內容重送，每一筆都被拒、原因與 bet_id 照回；
// 積分只照被收下的注變動（截止後那一筆由路人送，它的結算也只有截止前那一注），同桌另一位玩家的注與結算不受影響；
// 已收下的注在截止後重送，回「已接受」、不重複扣。
func TestMaliciousClientOverWire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		la, lb := r.login("惡意"), r.login("路人")
		a, b := r.dial(la), r.dial(lb)
		round := openingRound(t, a, wait(a, (*pb.ServerMessage).GetTableSnapshot), b, wait(b, (*pb.ServerMessage).GetTableSnapshot))
		start := int64(la.GetBalance())

		var staked []*pb.PlaceBet // 惡意玩家被收下的注
		accept := func(c *client, bet *pb.PlaceBet, wantBalance int64) {
			t.Helper()
			acc, rej := betReply(c, bet)
			if acc == nil || int64(acc.GetBalance()) != wantBalance {
				t.Fatalf("%v 應被收下、餘額 %d：接受 %v，拒絕 %v", bet, wantBalance, acc, rej)
			}
		}
		reject := func(c *client, name string, bet *pb.PlaceBet, want pb.BetRejectReason) {
			t.Helper()
			acc, rej := betReply(c, bet)
			if acc != nil || rej.GetReason() != want || !bytes.Equal(rej.GetBetId(), bet.GetBetId()) {
				t.Errorf("%s：接受 %v，拒絕 %v，應以 %v 拒絕", name, acc, rej, want)
			}
		}
		balance := func() int64 {
			sum := start
			for _, s := range staked {
				sum -= int64(s.GetAmount())
			}
			return sum
		}
		place := func(bet *pb.PlaceBet) {
			t.Helper()
			staked = append(staked, bet)
			accept(a, bet, balance())
		}

		other := newBet(round, pb.Area_AREA_BANKER, 100)
		accept(b, other, int64(lb.GetBalance())-100)
		first := newBet(round, pb.Area_AREA_PLAYER, 20)
		place(first)
		reject(a, "偽造的局號", newBet("t1-999999", pb.Area_AREA_PLAYER, 20), pb.BetRejectReason_BET_REJECT_REASON_ROUND_MISMATCH)
		reject(a, "不是 20 的倍數", newBet(round, pb.Area_AREA_PLAYER, 30), pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT)
		reject(a, "閒一筆超過 10,000", newBet(round, pb.Area_AREA_PLAYER, 10_020), pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT)
		reject(a, "莊一筆超過 10,000", newBet(round, pb.Area_AREA_BANKER, 10_020), pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT)
		place(newBet(round, pb.Area_AREA_TIE, 1_980))
		reject(a, "和累計超過 2,000", newBet(round, pb.Area_AREA_TIE, 40), pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT)
		reject(a, "同一個編號改內容重送", &pb.PlaceBet{RoundId: round, BetId: first.GetBetId(), Area: pb.Area_AREA_PLAYER, Amount: 40},
			pb.BetRejectReason_BET_REJECT_REASON_BET_ID_CONFLICT)
		// 注單編號上限：一直押到被拒，被拒的那一筆一定是 TOO_MANY_BETS，而且收下的不超過上限。
		for {
			bet := newBet(round, pb.Area_AREA_PLAYER, 20)
			acc, rej := betReply(a, bet)
			if acc != nil {
				staked = append(staked, bet)
				if int64(acc.GetBalance()) != balance() || len(staked) > table.BetIDsPerRound {
					t.Fatalf("第 %d 筆被收下，餘額 %d，應為 %d", len(staked), acc.GetBalance(), balance())
				}
				continue
			}
			if rej.GetReason() != pb.BetRejectReason_BET_REJECT_REASON_TOO_MANY_BETS {
				t.Fatalf("收下 %d 筆後被拒的原因 %v，應為 TOO_MANY_BETS", len(staked), rej.GetReason())
			}
			break
		}

		// 截止後下注由路人送：惡意玩家的編號已經用完，注單編號上限的檢查在截止之前（table §5 檢查 3），會先回 TOO_MANY_BETS。
		wait(b, (*pb.ServerMessage).GetBettingClosed)
		reject(b, "截止後下注", newBet(round, pb.Area_AREA_PLAYER, 20), pb.BetRejectReason_BET_REJECT_REASON_LATE)
		// 已收下的注在截止後重送：去重排在狀態檢查之前，回「已接受」而不是晚到，也不再扣一次（table §5 檢查 1）。
		if acc, rej := betReply(b, other); acc == nil || !acc.GetResent() || int64(acc.GetBalance()) != int64(lb.GetBalance())-100 {
			t.Errorf("截止後重送已收下的注：接受 %v，拒絕 %v", acc, rej)
		}

		// 結算：惡意玩家只照被收下的注結算；路人照自己那一注結算。
		mine, theirs := wait(a, (*pb.ServerMessage).GetMyResult), wait(b, (*pb.ServerMessage).GetMyResult)
		seed := fairness.Seed(mine.GetSeed())
		outcome := sim.Resolve(sim.Deal(&seed)).Outcome
		ret := func(area pb.Area, amount uint32) int64 {
			s, err := sim.Settle(rules.Area(area), int64(amount), outcome)
			if err != nil {
				t.Fatal(err)
			}
			return s.Return()
		}
		want := balance()
		for _, s := range staked {
			want += ret(s.GetArea(), s.GetAmount())
		}
		if mine.GetRoundId() != round || len(mine.GetReturns()) != len(staked) || int64(mine.GetBalance()) != want {
			t.Errorf("惡意玩家的結算：%d 筆、餘額 %d，應為 %d 筆、餘額 %d", len(mine.GetReturns()), mine.GetBalance(), len(staked), want)
		}
		if bw := int64(lb.GetBalance()) - 100 + ret(pb.Area_AREA_BANKER, 100); len(theirs.GetReturns()) != 1 || int64(theirs.GetBalance()) != bw {
			t.Errorf("路人的結算：%v，餘額應為 %d", theirs, bw)
		}

		// 下一局用上一局的局號下注（過期的局號）被拒；之後正常的注照常收下，餘額接著結算後的值。
		next := wait(a, (*pb.ServerMessage).GetRoundOpened).GetRoundId()
		reject(a, "過期的局號", newBet(round, pb.Area_AREA_PLAYER, 20), pb.BetRejectReason_BET_REJECT_REASON_ROUND_MISMATCH)
		accept(a, newBet(next, pb.Area_AREA_PLAYER, 20), int64(mine.GetBalance())-20)
	})
}

// 兩位玩家入座的先後兩種都量：先入座的看到停桌的快照、接著收到開局；後入座的快照裡已經有局號。
// 兩種都要拿到同一局，而且是第一局（沒有跳過一局去等下一局）。用先等完一位的快照再連另一位，把入座順序固定下來。
func TestOpeningRoundEitherSeatOrder(t *testing.T) {
	for _, tc := range []struct {
		name        string
		bSeatsFirst bool
	}{{"先連的先入座", false}, {"後連的先入座", true}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				la, lb := r.login("甲"), r.login("乙")
				var a, b *client
				var sa, sb *pb.TableSnapshot
				if tc.bSeatsFirst {
					b = r.dial(lb)
					sb = wait(b, (*pb.ServerMessage).GetTableSnapshot)
					a = r.dial(la)
					sa = wait(a, (*pb.ServerMessage).GetTableSnapshot)
				} else {
					a = r.dial(la)
					sa = wait(a, (*pb.ServerMessage).GetTableSnapshot)
					b = r.dial(lb)
					sb = wait(b, (*pb.ServerMessage).GetTableSnapshot)
				}
				if round := openingRound(t, a, sa, b, sb); !strings.HasSuffix(round, "-1") {
					t.Errorf("兩人拿到的是 %s，應為第一局", round)
				}
			})
		})
	}
}

// openingRound 回兩位玩家一起押的那一局。誰先入座不一定：兩條連線的進桌請求由伺服器各自的連線 goroutine 送進牌桌，
// 先連上的不一定先到（synctest 固定的是虛擬時間，不是 goroutine 的先後；L-822）。所以兩人對稱處理，各看自己的快照。
func openingRound(t *testing.T, a *client, sa *pb.TableSnapshot, b *client, sb *pb.TableSnapshot) string {
	t.Helper()
	ra, rb := roundOf(a, sa), roundOf(b, sb)
	if ra != rb {
		t.Fatalf("兩人看到的局號不同：%s、%s", ra, rb)
	}
	return ra
}

// roundOf 是這位玩家入座後所在的局：進桌時牌桌正在收注，快照就帶局號，這一局的開局不會再送給他；
// 先入座的人看到停桌的快照，牌桌接著開局，等那則開局。
func roundOf(c *client, s *pb.TableSnapshot) string {
	c.t.Helper()
	if s.GetPhase() == pb.TablePhase_TABLE_PHASE_OPEN {
		return s.GetRoundId()
	}
	return wait(c, (*pb.ServerMessage).GetRoundOpened).GetRoundId()
}

func newBet(round string, area pb.Area, amount uint32) *pb.PlaceBet {
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &pb.PlaceBet{RoundId: round, BetId: id, Area: area, Amount: amount}
}

// betReply 送出一注，等到同一個 bet_id 的接受或拒絕。每次送之前等 110 ms（synctest 的虛擬時間），
// 不超過每秒 10 則的上行速率（table §8），連續送很多筆也不會被以 4006 關線。
func betReply(c *client, bet *pb.PlaceBet) (*pb.BetAccepted, *pb.BetRejected) {
	c.t.Helper()
	time.Sleep(110 * time.Millisecond)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{PlaceBet: bet}})
	for {
		m := wait(c, func(m *pb.ServerMessage) *pb.ServerMessage {
			if m.GetBetAccepted() != nil || m.GetBetRejected() != nil {
				return m
			}
			return nil
		})
		if acc := m.GetBetAccepted(); acc != nil && bytes.Equal(acc.GetBet().GetBetId(), bet.GetBetId()) {
			return acc, nil
		}
		if rej := m.GetBetRejected(); rej != nil && bytes.Equal(rej.GetBetId(), bet.GetBetId()) {
			return nil, rej
		}
	}
}
