package table

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// 牌桌只記得本局與前 DEDUPE_ROUNDS 局的注單編號；更早的編號帶目前的局號重用，要靠帳本的交易鍵擋下。
// 帳本保留的局數要比牌桌多兩局（隔 11、12 局重用都要回 BET_ID_CONFLICT、不扣款），改小了這裡會紅。
func TestLedgerCatchesReuseBeyondTableDedupe(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	r.join(bob)
	first := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	for dist := 1; dist <= dedupeRounds+2; dist++ {
		r.toResult()
		r.step(ResultHold)
		r.mustBet(bob, pb.Area_AREA_BANKER, 20) // 每局都有帳，帳本的局才會往前滾
		before := r.balance(alice)
		again := &pb.PlaceBet{RoundId: r.c.roundID, BetId: first.GetBetId(), Area: first.GetArea(), Amount: first.GetAmount()}
		if got := r.bet(alice, again).GetBetRejected().GetReason(); got != pb.BetRejectReason_BET_REJECT_REASON_BET_ID_CONFLICT {
			t.Fatalf("隔 %d 局用同一個注單編號帶目前局號再押，應回 BET_ID_CONFLICT，得到 %v", dist, got)
		}
		if got := r.balance(alice); got != before {
			t.Fatalf("隔 %d 局重用注單編號扣了款：%d → %d", dist, before, got)
		}
	}
	r.checkConservation([]ledger.PlayerID{alice, bob})
}

// currentRoundLedger 包住帳本，確認每次扣款的局號都是牌桌正在收注的那一局。記憶體帳本只認得最近 MaxForgotten 個
// 已忘的局號，更舊的局號送進來會被當成新的一局，所以「牌桌只送目前的局」是帳本正確的前提（ledger.go 開頭的註解）。
type currentRoundLedger struct {
	ledger.Ledger
	t    *testing.T
	open func() (string, bool)
}

func (l currentRoundLedger) PlaceBet(ctx context.Context, b ledger.Bet) error {
	if r, ok := l.open(); !ok || string(b.Round) != r {
		l.t.Errorf("扣款的局號 %s 不是正在收注的局（%s，收注中 %v）", b.Round, r, ok)
	}
	return l.Ledger.PlaceBet(ctx, b)
}

// 帶舊局號重送已結算的注（原樣、換金額、換區）、新的注單編號帶舊局號、截止之後才送的注：帳本收到的扣款都屬於正在收注的那一局，
// 積分只因為正常的注而變。
func TestLedgerOnlySeesOpenRound(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.c.cfg.Ledger = currentRoundLedger{Ledger: r.led, t: t, open: func() (string, bool) {
		return r.c.roundID, r.c.phase == pb.TablePhase_TABLE_PHASE_OPEN
	}}
	r.join(alice)
	r.join(bob)
	first := r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	oldRound := r.c.roundID
	for range 16 {
		r.step(BetWindow) // 截止之後才送
		r.bet(alice, &pb.PlaceBet{RoundId: r.c.roundID, BetId: r.newID(), Area: pb.Area_AREA_TIE, Amount: 20})
		r.toResult()
		r.step(ResultHold)
		r.mustBet(bob, pb.Area_AREA_BANKER, 20)
		before := r.balance(alice)
		for _, b := range []*pb.PlaceBet{
			first,
			{RoundId: oldRound, BetId: first.GetBetId(), Area: first.GetArea(), Amount: 200},
			{RoundId: oldRound, BetId: first.GetBetId(), Area: pb.Area_AREA_BANKER, Amount: 100},
			{RoundId: oldRound, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 100},
		} {
			r.bet(alice, b)
		}
		if got := r.balance(alice); got != before {
			t.Fatalf("帶舊局號的注動到了積分：%d → %d", before, got)
		}
	}
	r.checkConservation([]ledger.PlayerID{alice, bob})
}

// smallLedger 把 rig 的帳本換成上界很小的記憶體帳本；要在任何玩家進來之前呼叫。
func (r *rig) smallLedger(l ledger.Limits) {
	r.led = ledger.NewMemoryWithLimits(l)
	r.c.cfg.Ledger = r.led
}

// 只看不押、一直在座的玩家，帳本到了玩家數上界時也不會被移除：新玩家一個個進來押注又離開，他的積分照樣在，也押得了注。
func TestSeatedWatcherKeepsAccount(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.smallLedger(ledger.Limits{KeepRounds: 12, MaxBets: 1000, MaxPlayers: 3, MaxForgotten: 10})
	r.join(alice)
	for i := range 6 {
		p := ledger.PlayerID(fmt.Sprintf("guest-%d", i))
		r.join(p)
		// 閒、莊各押一注，餘額不會比初始多：比初始多的玩家不移除（#114 的 P-11），帳本就會滿、後面的人進不來
		r.mustBet(p, pb.Area_AREA_PLAYER, 100)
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

// 在座、這局還沒押的玩家，不會在同一局中途被移出帳本：開局之後一批新身分進進出出、把帳本的玩家數灌滿，
// 他上一局贏來或輸掉之後的餘額照樣在、沒有被重新發一次，押得了注。
func TestSeatedPlayerKeepsAccountMidRound(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.smallLedger(ledger.Limits{KeepRounds: 12, MaxBets: 1000, MaxPlayers: 5, MaxForgotten: 10})
	r.join(alice)
	r.mustBet(alice, pb.Area_AREA_TIE, 20) // 押和不會退注：不是贏就是輸，餘額一定和初始值不同
	r.toResult()
	r.step(ResultHold)
	before := r.balance(alice)
	if before == ledger.NewPlayerGrant {
		t.Fatalf("押和之後餘額應該變了：%d", before)
	}
	const sybils = 10
	for i := range sybils {
		p := ledger.PlayerID(fmt.Sprintf("sybil-%d", i))
		r.join(p)
		r.leave(p)
	}
	if ret, err := r.led.Retired(t.Context()); err != nil || ret == 0 {
		t.Fatalf("應該有玩家被移出帳本，測試才有意義：%d、%v", ret, err)
	}
	if got := r.balance(alice); got != before {
		t.Fatalf("在座的 alice 在局中被移出帳本：餘額 %d → %d", before, got)
	}
	if g, err := r.led.Granted(t.Context()); err != nil || g != (1+sybils)*ledger.NewPlayerGrant {
		t.Fatalf("發出的積分 %d（%v），應為 %d 份：alice 被移出後又重新發了一次", g, err, 1+sybils)
	}
	r.mustBet(alice, pb.Area_AREA_BANKER, 100)
}

// 贏過、離開了牌桌的玩家，不會被一批新身分擠出帳本（#114 的 P-11）：新身分一位位進桌、各押一注真的扣了款、離開，
// 把帳本的玩家數一直頂在上界；她回來時餘額還是離開時的那些，沒有被換成一份新的初始積分。
func TestWinnerKeepsAccountAfterLeaving(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.smallLedger(ledger.Limits{KeepRounds: 12, MaxBets: 1000, MaxPlayers: 3, MaxForgotten: 10})
	r.join(bob) // 一直在座、不押，讓牌桌一局局開下去；在座的不會被移除
	r.join(alice)
	for i := 0; r.balance(alice) <= ledger.NewPlayerGrant; i++ {
		if i == 20 {
			t.Fatal("alice 押了 20 局閒都沒有贏過初始積分，測試沒有意義")
		}
		r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
		r.toResult()
		r.step(ResultHold)
	}
	won := r.balance(alice)
	r.leave(alice)
	const sybils = 12
	behind := 0
	for i := range sybils {
		p := ledger.PlayerID(fmt.Sprintf("sybil-%d", i))
		r.join(p)
		// 閒、莊各押一注：開閒或和局回到初始積分，開莊少 5，不會比初始多
		r.mustBet(p, pb.Area_AREA_PLAYER, 100)
		r.mustBet(p, pb.Area_AREA_BANKER, 100)
		r.leave(p)
		r.toResult()
		r.step(ResultHold)
		if r.balance(p) < ledger.NewPlayerGrant {
			behind++
		}
	}
	if behind == 0 {
		t.Fatal("沒有一位新身分的餘額比初始少，帳本一直有餘額沒變的可以先移除，測試沒有意義")
	}
	r.join(alice)
	if got := r.balance(alice); got != won {
		t.Fatalf("alice 回來時餘額 %d，離開時是 %d：被擠出帳本、重新發了一份", got, won)
	}
	if g, err := r.led.Granted(t.Context()); err != nil || g != (2+sybils)*ledger.NewPlayerGrant {
		t.Fatalf("發出的積分 %d（%v），應為 %d 份：alice 被移出後又重新發了一次", g, err, 2+sybils)
	}
}

// 開局就在座的玩家保有自己的 64 筆額度：別人同一局輪流進出、用積分 0 的注（檢查 6 被拒、記入去重紀錄，不經過帳本、不花積分）
// 把全桌的筆數灌滿，他照樣押得進去。擋下的只有灌滿之後才進來的人，全桌每局記下的筆數仍不超過座位數 × 64；
// 被擋的人下一局開局時已經在座，就押得進去。
func TestRotationCannotStarveSeatedPlayers(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	round := r.c.roundID
	everyone := make([]ledger.PlayerID, 0, Seats+2)
	everyone = append(everyone, alice)
	busy := 0
	for i := range Seats {
		p := ledger.PlayerID(fmt.Sprintf("guest-%d", i))
		everyone = append(everyone, p)
		r.join(p)
		for range BetIDsPerRound {
			b := &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 0}
			m := r.bet(p, b)
			reason := m.GetBetRejected().GetReason()
			if reason == pb.BetRejectReason_BET_REJECT_REASON_BUSY {
				busy++
			} else if reason != pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT {
				t.Fatalf("%s 的注應回 BAD_AMOUNT 或 BUSY，得到 %v", p, m)
			}
		}
		r.leave(p)
	}
	r.mustBet(alice, pb.Area_AREA_BANKER, 100)
	if busy == 0 {
		t.Fatal("輪流進出的人應該把全桌的筆數灌滿，測試才有意義")
	}
	if n := r.c.recordedThisRound(); n > Seats*BetIDsPerRound {
		t.Fatalf("一局記下 %d 個注單編號，超過 %d", n, Seats*BetIDsPerRound)
	}
	late := ledger.PlayerID("late")
	everyone = append(everyone, late)
	r.join(late)
	b := &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 100}
	if m := r.bet(late, b); m.GetBetRejected().GetReason() != pb.BetRejectReason_BET_REJECT_REASON_BUSY {
		t.Fatalf("灌滿之後才進來的人應回 BUSY，得到 %v", m)
	}
	if _, ok := r.c.seen[late][string(b.GetBetId())]; ok {
		t.Fatal("BUSY 的注不該記入去重紀錄")
	}
	if got := r.balance(late); got != ledger.NewPlayerGrant {
		t.Fatalf("BUSY 還扣款：餘額 %d", got)
	}
	r.toResult()
	r.step(ResultHold)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN {
		t.Fatalf("下一局沒有開：%v", r.c.phase)
	}
	r.mustBet(late, pb.Area_AREA_BANKER, 100)
	r.mustBet(alice, pb.Area_AREA_PLAYER, 100)
	r.checkConservation(everyone)
}

// 開局就在座的玩家這局離開時，全桌額度只留他用掉的：坐滿 100 人開局、其中一位用了 10 筆就離開，
// 之後才進來的人剛好拿得到他沒用的 54 筆，第 55 筆回 BUSY。少退或多退都會讓這個數字不對；多退時全桌會超過上限。
func TestLeavingKeepsOnlyUsedIDs(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.join(alice)
	for i := range Seats - 1 {
		r.join(ledger.PlayerID(fmt.Sprintf("seat-%d", i)))
	}
	r.toResult()
	r.step(ResultHold)
	if r.c.phase != pb.TablePhase_TABLE_PHASE_OPEN || len(r.c.openSeats) != Seats {
		t.Fatalf("下一局應該坐滿 %d 人開局：%v、%d 人", Seats, r.c.phase, len(r.c.openSeats))
	}
	round := r.c.roundID
	zero := func(p ledger.PlayerID) pb.BetRejectReason {
		b := &pb.PlaceBet{RoundId: round, BetId: r.newID(), Area: pb.Area_AREA_BANKER, Amount: 0}
		return r.bet(p, b).GetBetRejected().GetReason()
	}
	const used = 10
	for range used {
		if got := zero(alice); got != pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT {
			t.Fatalf("alice 的注應回 BAD_AMOUNT，得到 %v", got)
		}
	}
	r.leave(alice)
	late := ledger.PlayerID("late")
	r.join(late)
	for i := range BetIDsPerRound - used {
		if got := zero(late); got != pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT {
			t.Fatalf("後來的人第 %d 筆應拿得到 alice 沒用的額度（BAD_AMOUNT），得到 %v", i+1, got)
		}
	}
	if got := zero(late); got != pb.BetRejectReason_BET_REJECT_REASON_BUSY {
		t.Fatalf("後來的人第 %d 筆應回 BUSY，得到 %v", BetIDsPerRound-used+1, got)
	}
	// 同一局離開又回來，就算開局之後才入座的人：共用額度已經用完。還當成開局在座的話，他再離開一次會再退一次額度，全桌就超過上限。
	r.join(alice)
	if got := zero(alice); got != pb.BetRejectReason_BET_REJECT_REASON_BUSY {
		t.Fatalf("同一局離開又回來的 alice 應回 BUSY，得到 %v", got)
	}
	for i := range Seats - 1 {
		r.mustBet(ledger.PlayerID(fmt.Sprintf("seat-%d", i)), pb.Area_AREA_BANKER, 100)
	}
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

// 帳本的注的紀錄上限要裝得下保留範圍內每一局都被灌滿：保留的局數加上進行中的那一局，每局最多座位數 × 64 筆（目前一桌）。
// 裝不下時帳本會提早忘局、甚至拒絕正常的注。
func TestLedgerBetCapCoversRetention(t *testing.T) {
	t.Parallel()
	const tables = 1
	if need := (ledger.KeepRounds + 1) * Seats * BetIDsPerRound * tables; ledger.MaxBets < need {
		t.Fatalf("帳本的注的紀錄上限 %d 小於保留範圍內灌滿的筆數 %d", ledger.MaxBets, need)
	}
}
