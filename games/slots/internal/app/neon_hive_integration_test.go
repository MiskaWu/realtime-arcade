//go:build integration

package app

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

const hive = "neon-hive"

// enterHive 是第五款的進場（同 server.enter，款式換成 neon-hive）。
func (s *server) enterHive(t *testing.T, tok string) *client {
	t.Helper()
	c := s.dial(t)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: tok, TitleId: hive}}})
	c.welcome = c.recv().GetWelcome()
	if c.welcome == nil {
		t.Fatal("沒有收到 Welcome")
	}
	if a := c.welcome.GetSeeds().GetActive(); a != nil {
		c.commit = a.GetCommit()
		return c
	}
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: "l3", ExpectedCommit: c.welcome.GetSeeds().GetPending().GetCommit()}}})
	c.commit = c.recv().GetSeedActivated().GetSeeds().GetActive().GetCommit()
	return c
}

func hiveSpin(id string, lineBet int64, commit string) *pb.ClientMessage {
	return &pb.ClientMessage{Payload: &pb.ClientMessage_Spin{Spin: &pb.Spin{RoundId: id, TitleId: hive, LineBet: lineBet, ExpectedCommit: commit}}}
}

// game-rules §7「換連線的順序」、§9.4、驗收 c-neon-hive H5、H13：被頂掉的舊連線那一局已經進了結算，新連線的 Welcome
// 等它寫完才讀狀態：未確認的局就是那一局，收集條是那一局的局後，局前等於舊連線 Welcome 的收集條，用戶端照它的局後畫（H13）。
// 重複到那一局有花蜜為止（每局約 41%），收集條一定變過。改之前（#284）Welcome 先送出、那一局才寫進去，
// 新連線畫的是局前的收集條，直到下一次 Spin 被擋成 UNSEEN_RESULTS。
func TestHiveWelcomeAfterOldSpinSettles(t *testing.T) {
	var gated *gatedGame
	cfg := l3Config()
	cfg.Stage = "next"
	s := startWith(t, cfg, nil, gateTitle(hive, &gated))
	tok := s.login(t)
	for try := range 30 {
		held, release, settled := gated.arm(t)
		old := s.enterHive(t, tok)
		before := old.welcome.GetMeter()
		id := ids.UUID()
		old.send(hiveSpin(id, 10, old.commit))
		waitStep(t, held, try, "舊連線那一局停在結算裡")
		gated.releaseLater(release)
		c := s.enterHive(t, tok) // 頂掉舊連線；Welcome 等那一局寫完才讀狀態
		waitStep(t, settled, try, "放行後舊連線那一局寫完")
		u := c.welcome.GetUnacked()
		if n := gated.readsWhileHeld(); n != 0 || u.GetRoundId() != id ||
			!proto.Equal(u.GetMeterBefore(), before) || !proto.Equal(c.welcome.GetMeter(), u.GetMeterAfter()) {
			t.Fatalf("第 %d 次：停住期間讀狀態 %d 次；未確認 %q（要 %q）；局前 %v、局後 %v；舊 Welcome %v、新 Welcome %v",
				try, n, u.GetRoundId(), id, u.GetMeterBefore(), u.GetMeterAfter(), before, c.welcome.GetMeter())
		}
		c.ack(id)
		if u.GetMeterDrops() > 0 {
			if proto.Equal(before, c.welcome.GetMeter()) {
				t.Fatalf("第 %d 次：有花蜜的局寫進去之後，收集條應和局前不同", try)
			}
			return
		}
	}
	t.Fatal("30 次都沒有花蜜（機率約 1.4 × 10⁻⁷）")
}
