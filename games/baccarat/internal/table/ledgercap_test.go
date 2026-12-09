package table

import (
	"bytes"
	"fmt"
	"log/slog"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// smallLedger 把 rig 的帳本換成上界很小的記憶體帳本；要在任何玩家進來之前呼叫。
func (r *rig) smallLedger(l ledger.Limits) {
	r.led = ledger.NewMemoryWithLimits(l)
	r.c.cfg.Ledger = r.led
}

// 只看不押、一直在座的玩家，帳本到了玩家數上界時也不會被移除：新玩家一個個進來押一注又離開，他的積分照樣在，也押得了注。
func TestSeatedWatcherKeepsAccount(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.smallLedger(ledger.Limits{KeepRounds: 12, MaxBets: 1000, MaxPlayers: 3, MaxForgotten: 10})
	r.join(alice)
	for i := range 6 {
		p := ledger.PlayerID(fmt.Sprintf("guest-%d", i))
		r.join(p)
		r.mustBet(p, pb.Area_AREA_BANKER, 100)
		r.leave(p)
		r.toResult()
		r.step(ResultHold)
	}
	if ret, err := r.led.Retired(t.Context()); err != nil || ret == 0 {
		t.Fatalf("應該有玩家被移出帳本，測試才有意義：%d、%v", ret, err)
	}
	if got := r.balance(alice); got != ledger.NewPlayerGrant {
		t.Fatalf("在座的 alice 被移出帳本了：餘額 %d", got)
	}
	// 被移出後再發一次積分，餘額也會是初始值；只發過 7 份（alice 與 6 位訪客）才代表她一直留在帳本裡
	if g, err := r.led.Granted(t.Context()); err != nil || g != 7*ledger.NewPlayerGrant {
		t.Fatalf("發出的積分 %d（%v），應為 7 份 %d：alice 被移出後又重新發了一次", g, err, 7*ledger.NewPlayerGrant)
	}
	r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
}

// 全桌每局記下的注單編號有上限：玩家離開就空出座位，同一局可以一直換人，
// 所以光靠「每人每局 64 個」擋不住；到了座位數 × 64 之後回 BUSY、不扣款、不記入，下一局照常。
func TestTableWideBetIDCap(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	round := r.c.roundID
	everyone := make([]ledger.PlayerID, 0, Seats+1)
	everyone = append(everyone, alice)
	for i := range Seats {
		p := ledger.PlayerID(fmt.Sprintf("guest-%d", i))
		everyone = append(everyone, p)
		r.join(p)
		for range BetIDsPerRound { // 積分 0 在檢查 6 被拒、記入去重紀錄，不經過帳本
			b := &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 0}
			if m := r.bet(p, b); m.GetBetRejected().GetReason() != pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT {
				t.Fatalf("%s 的注應回 BAD_AMOUNT，得到 %v", p, m)
			}
		}
		r.leave(p)
	}
	b := &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 100}
	if m := r.bet(alice, b); m.GetBetRejected().GetReason() != pb.BetRejectReason_BET_REJECT_REASON_BUSY {
		t.Fatalf("本局已記下 %d 個注單編號，應回 BUSY，得到 %v", Seats*BetIDsPerRound, m)
	}
	if _, ok := r.c.seen[alice][string(b.GetBetId())]; ok {
		t.Fatal("BUSY 的注不該記入去重紀錄")
	}
	if got := r.balance(alice); got != ledger.NewPlayerGrant {
		t.Fatalf("BUSY 還扣款：餘額 %d", got)
	}
	r.toResult()
	r.step(ResultHold)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN {
		t.Fatalf("下一局沒有開：%v", r.c.phase)
	}
	r.mustBet(alice, pb.Area_AREA_BANKER, 100)
	r.checkConservation(everyone)
}

// 帳本到了注的紀錄上限：牌桌回 BUSY、不扣款、不記入去重紀錄；這局了結之後，下一局的注照常生效。
func TestFullLedgerRepliesBusy(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.smallLedger(ledger.Limits{KeepRounds: 12, MaxBets: 1, MaxPlayers: 10, MaxForgotten: 10})
	var errs bytes.Buffer // 帳本滿了是預期中的狀況，不該寫成錯誤日誌
	r.c.cfg.Logger = slog.New(slog.NewTextHandler(&errs, &slog.HandlerOptions{Level: slog.LevelError}))
	r.join(alice)
	r.mustBet(alice, pb.Area_AREA_BANKER, 100)
	b := &pb.PlaceBet{RoundId: r.c.roundID, BetId: r.newID(), Area: pb.Area_AREA_PLAYER, Amount: 100}
	if m := r.bet(alice, b); m.GetBetRejected().GetReason() != pb.BetRejectReason_BET_REJECT_REASON_BUSY {
		t.Fatalf("帳本滿了應回 BUSY，得到 %v", m)
	}
	if got := r.balance(alice); got != ledger.NewPlayerGrant-100 {
		t.Fatalf("帳本滿了還扣款：餘額 %d", got)
	}
	if _, ok := r.c.seen[alice][string(b.GetBetId())]; ok {
		t.Fatal("BUSY 的注不該記入去重紀錄")
	}
	r.toResult()
	r.step(ResultHold)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN {
		t.Fatalf("下一局沒有開：%v", r.c.phase)
	}
	r.mustBet(alice, pb.Area_AREA_BANKER, 100)
	r.checkConservation([]ledger.PlayerID{alice})
	if errs.Len() > 0 {
		t.Fatalf("帳本滿了不該寫錯誤日誌：%s", errs.String())
	}
}
