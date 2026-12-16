//go:build integration

package app

import (
	"context"
	"encoding/hex"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// gatedGame 讓下一次 Spin 停在結算裡、等測試放行，並記下停住期間有沒有人讀狀態（Open）。
// 用來釘住換連線的順序（game-rules §7）：舊連線那一局已經進了結算，新連線的 Welcome 要等它寫完才讀狀態。
type gatedGame struct {
	wsconn.Game
	mu      sync.Mutex
	gate    chan struct{} // 非 nil 時，下一次 Spin 先停在這裡
	held    chan struct{} // 那一次 Spin 停住時關閉
	settled chan struct{} // 那一次 Spin 寫完時關閉
	holding bool          // 那一次 Spin 停住到寫完之間
	readMid chan struct{} // 停住期間第一次有人讀狀態時關閉
	reads   int           // 停住期間讀狀態的次數
}

// gateTitle 把款式 id 的結算包成 gatedGame，放進 *out。
func gateTitle(id string, out **gatedGame) Option {
	return func(a *App) {
		a.wrapGame = func(title string, g wsconn.Game) wsconn.Game {
			if title != id {
				return g
			}
			*out = &gatedGame{Game: g}
			return *out
		}
	}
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
	g.gate, g.held, g.settled, g.readMid, g.reads = gate, make(chan struct{}), make(chan struct{}), make(chan struct{}), 0
	return g.held, open, g.settled
}

func (g *gatedGame) Spin(ctx context.Context, player string, req settle.SpinRequest) (settle.Round, error) {
	g.mu.Lock()
	gate, held, settled := g.gate, g.held, g.settled
	g.gate = nil
	g.holding = gate != nil
	g.mu.Unlock()
	if gate == nil {
		return g.Game.Spin(ctx, player, req)
	}
	close(held)
	<-gate
	defer close(settled)
	// 這一局的結算已經進了原子寫入：連線的 context 這時被取消，也不會中斷它（game-rules §6）。
	r, err := g.Game.Spin(context.WithoutCancel(ctx), player, req)
	g.mu.Lock()
	g.holding = false
	g.mu.Unlock()
	return r, err
}

func (g *gatedGame) Open(ctx context.Context, player string) (settle.State, error) {
	g.mu.Lock()
	if g.holding {
		if g.reads == 0 {
			close(g.readMid)
		}
		g.reads++
	}
	g.mu.Unlock()
	return g.Game.Open(ctx, player)
}

// readsWhileHeld 是那一次 Spin 停住期間讀狀態的次數。
func (g *gatedGame) readsWhileHeld() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reads
}

// releaseLater 在停住期間有人讀狀態時馬上放行，不然 300 毫秒後放行。新連線照規格會等那一局寫完才讀狀態，
// 沒有人放行就一直等；改之前新連線不等、在停住期間就讀了。測試的判定只看停住期間有沒有人讀（readsWhileHeld），不看時間。
func (g *gatedGame) releaseLater(release func()) {
	g.mu.Lock()
	read := g.readMid
	g.mu.Unlock()
	go func() {
		select {
		case <-read:
		case <-time.After(300 * time.Millisecond):
		}
		release()
	}()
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

// write 送一則訊息，不管寫不寫得進去：送到正在被頂掉的舊連線上，連線可能已經關了。
func (c *client) write(m *pb.ClientMessage) {
	c.t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = c.ws.Write(c.t.Context(), websocket.MessageBinary, b)
}

// service 是款式 id 的結算服務。
func (s *server) service(t *testing.T, id string) *settle.Service {
	t.Helper()
	for _, svc := range s.app.services {
		if svc.Title() == id {
			return svc
		}
	}
	t.Fatalf("沒有款式 %s 的結算服務", id)
	return nil
}

// leave 由用戶端關掉連線，關機時伺服器就不用等它回關線框。
func (c *client) leave() { _ = c.ws.Close(websocket.StatusNormalClosure, "") }

// finalState 關機，等每條連線的處理都結束，再讀這位玩家在第一款的帳戶狀態。
func (s *server) finalState(t *testing.T, player string) settle.State {
	t.Helper()
	if err := s.app.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := s.service(t, title).Open(t.Context(), player)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// differsFromWelcome 寫出帳戶狀態和 Welcome 讀到的不同之處（餘額、未確認的局、已啟用種子期的承諾）；相同回空字串。
func differsFromWelcome(st settle.State, w *pb.Welcome) string {
	unacked := ""
	if st.Unacked != nil {
		unacked = st.Unacked.ID
	}
	commit := ""
	if st.Account.Active != nil {
		commit = hex.EncodeToString(st.Account.Active.Commit[:])
	}
	if st.Account.Balance == w.GetBalance() && unacked == w.GetUnacked().GetRoundId() && commit == w.GetSeeds().GetActive().GetCommit() {
		return ""
	}
	return fmt.Sprintf("帳戶：餘額 %d、未確認 %q、承諾 %.8s；Welcome：餘額 %d、未確認 %q、承諾 %.8s",
		st.Account.Balance, unacked, commit, w.GetBalance(), w.GetUnacked().GetRoundId(), w.GetSeeds().GetActive().GetCommit())
}

// #284，game-rules §7「換連線的順序」，RULES「同時只有一條連線」後半：舊連線那一局已經進了結算（停在替身裡），後面還排著
// 同一局的確認。這時同一位玩家開新連線：已經開始的那一局做完，新連線的 Welcome 才讀狀態，帶回那一局（未確認）與局後的餘額；
// 排在後面、還沒開始處理的確認丟掉，所以之後帳戶的狀態和 Welcome 相同，新分頁照常呈現那一局再確認。
// 改之前新連線不等就讀：Welcome 沒有那一局、餘額是局前的，那一局的結果只送到正在關閉的舊連線，
// 新分頁要等下一次 Spin 被擋成 UNSEEN_RESULTS 才看到。
func TestReplacedWelcomeWaitsForStartedSpin(t *testing.T) {
	var gated *gatedGame
	s := startWith(t, l3Config(), nil, gateTitle(title, &gated))
	g := s.guest(t)
	old := s.enter(t, g.GetAccessToken(), "")
	held, release, settled := gated.arm(t)
	id := ids.UUID()
	old.send(spinMsg(id, 1, old.commit))
	waitStep(t, held, 0, "舊連線那一局停在結算裡")
	old.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ack{Ack: &pb.Ack{RoundId: id}}})
	gated.releaseLater(release)
	fresh := s.enter(t, g.GetAccessToken(), "")
	waitStep(t, settled, 0, "放行後舊連線那一局寫完")
	if n := gated.readsWhileHeld(); n != 0 {
		t.Fatalf("新連線在舊連線那一局結算途中讀了狀態（%d 次）", n)
	}
	u := fresh.welcome.GetUnacked()
	if u.GetRoundId() != id || fresh.welcome.GetBalance() != u.GetBalanceAfter() {
		t.Fatalf("新連線的 Welcome 要帶回舊連線那一局與局後的餘額：未確認 %q、餘額 %d（那一局的局後 %d）",
			u.GetRoundId(), fresh.welcome.GetBalance(), u.GetBalanceAfter())
	}
	if got := old.closed(); got != wsconn.CloseReplaced {
		t.Fatalf("舊連線的關線碼 %d", got)
	}
	fresh.leave()
	if d := differsFromWelcome(s.finalState(t, g.GetPlayerId()), fresh.welcome); d != "" {
		t.Fatalf("排在那一局後面的確認不該處理：%s", d)
	}
}

// game-rules §7「換連線的順序」：新連線的 Welcome 送出之後，舊連線才送來的請求一律不處理，不結算、不換種子；
// 關機（等每條連線的處理都結束）之後，帳戶的狀態和新連線的 Welcome 讀到的相同。改之前也成立（舊連線的關線框先送出，
// 之後收到的資料不交給伺服器），這裡釘住它：換連線改成先等舊連線手上那一則做完，關線框晚一點才送。
func TestReplacedDropsLaterRequests(t *testing.T) {
	cases := map[string]func(old, fresh *client) *pb.ClientMessage{
		"下注": func(old, _ *client) *pb.ClientMessage { return spinMsg(ids.UUID(), 1, old.commit) },
		"換種子": func(_, fresh *client) *pb.ClientMessage {
			pending := fresh.welcome.GetSeeds().GetPending().GetCommit()
			return &pb.ClientMessage{Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: "old-tab", ExpectedCommit: pending}}}
		},
	}
	for name, msg := range cases {
		t.Run(name, func(t *testing.T) {
			s := start(t)
			g := s.guest(t)
			old := s.enter(t, g.GetAccessToken(), "")
			fresh := s.enter(t, g.GetAccessToken(), "")
			old.write(msg(old, fresh))
			if got := old.closed(); got != wsconn.CloseReplaced {
				t.Fatalf("舊連線的關線碼 %d", got)
			}
			fresh.leave()
			if d := differsFromWelcome(s.finalState(t, g.GetPlayerId()), fresh.welcome); d != "" {
				t.Fatalf("新連線的 Welcome 之後，舊連線的%s還是生效了：%s", name, d)
			}
		})
	}
}
