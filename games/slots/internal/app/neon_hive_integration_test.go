//go:build integration

package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

const hive = "neon-hive"

// gatedGame 讓下一次 Spin 停在結算之前，等測試放行：重現「新連線的 Welcome 已經送出，舊連線的那一局才寫進去」的先後。
type gatedGame struct {
	wsconn.Game
	mu      sync.Mutex
	gate    chan struct{} // 非 nil 時，下一次 Spin 先停在這裡
	held    chan struct{} // 那一次 Spin 停住時關閉
	settled chan struct{} // 那一次 Spin 寫完時關閉
}

// arm 讓下一次 Spin 停住；回傳的 release 由測試呼叫放行（可重複呼叫）。測試結束時一定放行：
// 中途失敗時停住的那一局不放行，關伺服器會一直等它，失敗變成整包等到逾時、看不到失敗訊息（lessons L-506）。
func (g *gatedGame) arm(t *testing.T) (held <-chan struct{}, release func(), settled <-chan struct{}) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	gate := make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(gate) }) }
	t.Cleanup(open)
	g.gate, g.held, g.settled = gate, make(chan struct{}), make(chan struct{})
	return g.held, open, g.settled
}

func (g *gatedGame) Spin(ctx context.Context, player string, req settle.SpinRequest) (settle.Round, error) {
	g.mu.Lock()
	gate, held, settled := g.gate, g.held, g.settled
	g.gate = nil
	g.mu.Unlock()
	if gate == nil {
		return g.Game.Spin(ctx, player, req) //nolint:wrapcheck // 測試替身照原樣轉交
	}
	close(held)
	<-gate
	defer close(settled)
	// 這一局的結算已經進了原子寫入：舊連線這時被頂掉、連線的 context 被取消，也不會中斷它（game-rules §6）。
	return g.Game.Spin(context.WithoutCancel(ctx), player, req) //nolint:wrapcheck // 同上
}

// waitStep 等替身的訊號，最多 10 秒（掛在 t.Context 上）；等不到就寫出第幾次、卡在哪一步，不讓整包等到 go test 的逾時（lessons L-506）。
func waitStep(t *testing.T, ch <-chan struct{}, try int, step string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatalf("第 %d 次：卡在「%s」，10 秒沒等到", try, step)
	}
}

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

// game-rules §9.4、驗收 c-neon-hive H5、H13（#293 審查補的那一條）：新連線的 Welcome 送出之後，被頂掉的舊連線那一局才寫進去。
// 新連線看到的收集條是那一局之前的；它再送 Spin 被擋（UNSEEN_RESULTS），擋回的局局前等於 Welcome 的收集條、
// 局後等於帳戶現在的收集條（下一條連線的 Welcome），用戶端照擋回的局把收集條畫對。
// 重複到擋回的局有花蜜為止（每局約 41%），那一次 Welcome 的收集條和帳戶現在的一定不同。
func TestHiveWelcomeBeforeOldSpinSettles(t *testing.T) {
	var gated *gatedGame
	wrap := func(a *App) {
		a.wrapGame = func(title string, g wsconn.Game) wsconn.Game {
			if title != hive {
				return g
			}
			gated = &gatedGame{Game: g}
			return gated
		}
	}
	cfg := l3Config()
	cfg.Stage = "next"
	s := startWith(t, cfg, nil, wrap)
	tok := s.login(t)
	for try := range 30 {
		held, release, settled := gated.arm(t)
		old := s.enterHive(t, tok)
		id := ids.UUID()
		old.send(hiveSpin(id, 10, old.commit))
		waitStep(t, held, try, "舊連線那一局停在結算之前")
		c := s.enterHive(t, tok) // 頂掉舊連線；Welcome 在那一局寫進去之前送出
		if c.welcome.GetUnacked() != nil {
			t.Fatalf("第 %d 次：那一局還沒寫進去，Welcome 卻帶了未確認的局", try)
		}
		release()
		waitStep(t, settled, try, "放行後舊連線那一局寫完")
		c.send(hiveSpin(ids.UUID(), 10, c.commit))
		got := c.recv().GetRejected()
		unseen := got.GetUnseen()
		if got.GetCode() != pb.RejectCode_REJECT_CODE_UNSEEN_RESULTS || unseen.GetRoundId() != id {
			t.Fatalf("第 %d 次：新連線再送 Spin 應被擋並帶回舊連線那一局：%v", try, got)
		}
		now := s.enterHive(t, tok) // 帳戶現在的收集條
		if !proto.Equal(unseen.GetMeterBefore(), c.welcome.GetMeter()) || !proto.Equal(unseen.GetMeterAfter(), now.welcome.GetMeter()) ||
			!proto.Equal(now.welcome.GetUnacked(), unseen) {
			t.Fatalf("第 %d 次：擋回的局 局前 %v、局後 %v；舊 Welcome %v；現在 %v（未確認 %v）",
				try, unseen.GetMeterBefore(), unseen.GetMeterAfter(), c.welcome.GetMeter(), now.welcome.GetMeter(), now.welcome.GetUnacked().GetRoundId())
		}
		now.ack(id)
		if unseen.GetMeterDrops() > 0 {
			if proto.Equal(c.welcome.GetMeter(), now.welcome.GetMeter()) {
				t.Fatalf("第 %d 次：有花蜜的局寫進去之後，收集條應和舊 Welcome 不同", try)
			}
			return
		}
	}
	t.Fatal("30 次都沒有花蜜（機率約 1.4 × 10⁻⁷）")
}
