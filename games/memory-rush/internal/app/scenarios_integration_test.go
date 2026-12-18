//go:build integration

package app

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// solo 讓一位玩家單獨配對（等滿 3 秒，由伺服器 bot 補位）。
func (h *harness) solo(name string) *seat {
	h.t.Helper()
	return h.joinAll(name)[0]
}

func (h *harness) dial(s *seat) *websocket.Conn {
	h.t.Helper()
	ws, err := h.cli.Dial(h.t.Context(), s.join)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = ws.CloseNow() })
	return ws
}

// readUntil 讀到 pred 成立為止；連線關閉時回傳關線碼。
func readUntil(t *testing.T, ws *websocket.Conn, pred func(*pb.ServerMessage) bool) (*pb.ServerMessage, websocket.StatusCode) {
	t.Helper()
	for {
		m, err := botclient.Read(t.Context(), ws)
		if err != nil {
			return nil, websocket.CloseStatus(err)
		}
		if pred(m) {
			return m, -1
		}
	}
}

func isPlaying(m *pb.ServerMessage) bool {
	for _, e := range m.GetFrame().GetEvents() {
		if e.GetPhaseChanged().GetPhase() == pb.RoomPhase_ROOM_PHASE_PLAYING {
			return true
		}
	}
	return false
}

func send(t *testing.T, ws *websocket.Conn, m *pb.ClientMessage) {
	t.Helper()
	if err := botclient.Send(t.Context(), ws, m); err != nil {
		t.Fatal(err)
	}
}

func fire(seq, angle, bet uint32) *pb.ClientMessage {
	return &pb.ClientMessage{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{ClientSeq: seq, Angle: angle, Bet: bet}}}
}

// expectClose 讀到關線為止，斷言關線前最後一則是 Error{code}（若 code 非 0）且關線碼相符。
func expectClose(t *testing.T, ws *websocket.Conn, code pb.ErrorCode, status websocket.StatusCode) {
	t.Helper()
	var last *pb.ServerMessage
	for {
		m, err := botclient.Read(t.Context(), ws)
		if err != nil {
			if got := websocket.CloseStatus(err); got != status {
				t.Fatalf("關線碼應為 %d，實際 %d（%v）", status, got, err)
			}
			break
		}
		last = m
	}
	if code != 0 && last.GetError().GetCode() != code {
		t.Fatalf("關線前應收到 Error{%v}，實際最後一則 %v", code, last)
	}
}

func angles(seat uint8) (good, bad uint32) {
	lo, hi := view.AngleRange(seat)
	good = lo + (hi-lo)/2
	for a := uint32(0); a < rules.AngleUnits; a++ {
		if a < lo || a > hi {
			return good, a
		}
	}
	panic("找不到範圍外的角度")
}

func TestMaliciousFiresAreRejectedWithoutSideEffects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("cheater")
		ws := h.dial(s)
		mySeat := uint8(s.join.GetSeat())
		good, bad := angles(mySeat)
		rejected := func(seq uint32) func(*pb.ServerMessage) bool {
			return func(m *pb.ServerMessage) bool {
				return m.GetFireRejected() != nil && m.GetFireRejected().GetClientSeq() == seq
			}
		}

		send(t, ws, fire(1, good, 1)) // 倒數中
		m, _ := readUntil(t, ws, rejected(1))
		if m.GetFireRejected().GetReason() != pb.RejectReason_REJECT_REASON_NOT_PLAYING {
			t.Errorf("倒數中開火應 NOT_PLAYING：%v", m)
		}
		readUntil(t, ws, isPlaying)
		// netcode §2：開局前的開火由 room 直接拒絕、不進 sim，last_client_seq 不前進。
		first, _ := readUntil(t, ws, func(m *pb.ServerMessage) bool { return m.GetSnapshot() != nil })
		if got := first.GetSnapshot().GetPlayers()[mySeat].GetLastClientSeq(); got != 0 {
			t.Errorf("開局前被拒的開火不應推進 last_client_seq：%d", got)
		}

		cases := []struct {
			name         string
			seq, ang, bt uint32
			want         pb.RejectReason
		}{
			{"角度超出座位範圍", 2, bad, 1, pb.RejectReason_REJECT_REASON_INVALID_ANGLE},
			{"押注 3", 3, good, 3, pb.RejectReason_REJECT_REASON_INVALID_BET},
			{"重用 client_seq", 3, good, 1, pb.RejectReason_REJECT_REASON_STALE_SEQ},
			{"倒退 client_seq", 1, good, 1, pb.RejectReason_REJECT_REASON_STALE_SEQ},
		}
		for _, c := range cases {
			send(t, ws, fire(c.seq, c.ang, c.bt))
			m, st := readUntil(t, ws, rejected(c.seq))
			if m.GetFireRejected().GetReason() != c.want {
				t.Errorf("%s：應 %v，實際 %v（關線 %d）", c.name, c.want, m.GetFireRejected().GetReason(), st)
			}
		}
		snap, _ := readUntil(t, ws, func(m *pb.ServerMessage) bool { return m.GetSnapshot() != nil })
		if p := snap.GetSnapshot().GetPlayers()[mySeat]; p.GetChips() != rules.StartingChips || p.GetWagered() != 0 {
			t.Errorf("被拒的開火不應動到籌碼：chips=%d wagered=%d", p.GetChips(), p.GetWagered())
		}

		// 同一 tick 連發兩發：第一發接受，第二發在冷卻內被拒。
		send(t, ws, fire(10, good, 1))
		send(t, ws, fire(11, good, 1))
		m, _ = readUntil(t, ws, rejected(11))
		if m.GetFireRejected().GetReason() != pb.RejectReason_REJECT_REASON_RATE_LIMITED {
			t.Errorf("冷卻內第二發應 RATE_LIMITED：%v", m)
		}
	})
}

func TestProtocolViolationsCloseOnlyTheOffender(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("vandal")
		big := make([]byte, 2048)
		cases := []struct {
			name   string
			act    func(ws *websocket.Conn)
			code   pb.ErrorCode
			status websocket.StatusCode
		}{
			{"每秒超過 30 則", func(ws *websocket.Conn) {
				for range 31 {
					send(t, ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
				}
			}, pb.ErrorCode_ERROR_CODE_RATE_LIMITED, 4006},
			{"超過 1024 位元組", func(ws *websocket.Conn) { _ = ws.Write(t.Context(), websocket.MessageBinary, big) }, 0, websocket.StatusMessageTooBig},
			{"未知的 oneof", func(ws *websocket.Conn) { send(t, ws, &pb.ClientMessage{}) }, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003},
			{"重複 Hello", func(ws *websocket.Conn) {
				send(t, ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, RoomToken: s.join.GetRoomToken()}}})
			}, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003},
			{"無法解碼", func(ws *websocket.Conn) { _ = ws.Write(t.Context(), websocket.MessageBinary, []byte{0xff, 0xff, 0xff}) }, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003},
			{"文字訊息", func(ws *websocket.Conn) { _ = ws.Write(t.Context(), websocket.MessageText, []byte("hi")) }, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003},
		}
		for _, c := range cases {
			ws := h.dial(s) // 同座位重連：每次違規後都能回到同一間房
			readUntil(t, ws, func(m *pb.ServerMessage) bool { return m.GetSnapshot() != nil })
			c.act(ws)
			t.Log("情境：", c.name) // bubble 內不能 t.Run
			expectClose(t, ws, c.code, c.status)
			if _, ok := h.app.Hub.Get(s.join.GetRoomId()); !ok {
				t.Fatalf("%s 之後房間不應被關掉", c.name)
			}
		}
		// 房間照常打完：最後以守規矩的連線收到 RoundResult。
		st, err := botclient.PlayOn(t.Context(), h.dial(s), uint8(s.join.GetSeat()), botclient.Options{Bot: botai.Default, Seed: 9})
		if err != nil || st.Result == nil {
			t.Fatalf("違規者被踢之後房間應照常打完：%v", err)
		}
	})
}

// 別的網站的頁面不得替玩家開 WebSocket（protocol.md §4「檢查 Origin」）：不在白名單的 Origin 在升級時就被拒（403）；
// 同源、白名單內、沒帶 Origin 的非瀏覽器用戶端照常升級。2026-12-05 審查：原本沒有任何測試守住這道檢查。
func TestWebSocketOriginCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := testConfig()
		cfg.AllowedOrigins = []string{"game.example"}
		h := newHarness(t, cfg)
		tests := []struct {
			name, origin string
			ok           bool
		}{
			{"沒帶 Origin（bot 等非瀏覽器用戶端）", "", true},
			{"同源", h.srv.URL, true},
			{"白名單", "https://game.example", true},
			{"別的網站", "https://evil.example", false},
			{"白名單的子網域不算", "https://a.game.example", false},
		}
		for _, tt := range tests {
			hdr := http.Header{}
			if tt.origin != "" {
				hdr.Set("Origin", tt.origin)
			}
			ws, resp, err := websocket.Dial(t.Context(), h.wsURL(), &websocket.DialOptions{HTTPClient: h.srv.Client(), HTTPHeader: hdr}) //nolint:bodyclose // websocket 管理
			if tt.ok {
				if err != nil {
					t.Errorf("%s：應升級成功，得到 %v", tt.name, err)
					continue
				}
				_ = ws.CloseNow()
				continue
			}
			if err == nil {
				_ = ws.CloseNow()
				t.Errorf("%s：應在升級時被拒", tt.name)
				continue
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s：應回 403，得到 %v（%v）", tt.name, resp, err)
			}
		}
	})
}

func TestHandshakeFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("hs")
		raw := func() *websocket.Conn {
			ws, _, err := websocket.Dial(t.Context(), h.wsURL(), &websocket.DialOptions{HTTPClient: h.srv.Client()}) //nolint:bodyclose // websocket 管理
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ws.CloseNow() })
			return ws
		}
		hello := func(v uint32, tok string) *pb.ClientMessage {
			return &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: v, RoomToken: tok}}}
		}

		start := time.Now() //nolint:forbidigo // synctest 假時鐘
		silent := raw()
		expectClose(t, silent, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		if d := time.Since(start); d != 3*time.Second { //nolint:forbidigo // synctest 假時鐘
			t.Errorf("沒有 Hello 應在 3 秒時關線，實際 %v", d)
		}
		ws := raw()
		send(t, ws, hello(1, "forged.token.x"))
		expectClose(t, ws, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, 4001)
		ws = raw()
		send(t, ws, hello(99, s.join.GetRoomToken()))
		expectClose(t, ws, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, 4004)
		ws = raw()
		send(t, ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
		expectClose(t, ws, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, 4003)
	})
}

func TestSecondConnectionReplacesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("twin")
		first := h.dial(s)
		readUntil(t, first, func(m *pb.ServerMessage) bool { return m.GetWelcome() != nil })
		second := h.dial(s)
		readUntil(t, second, func(m *pb.ServerMessage) bool { return m.GetWelcome() != nil })
		expectClose(t, first, pb.ErrorCode_ERROR_CODE_REPLACED, 4009)
		st, err := botclient.PlayOn(t.Context(), second, uint8(s.join.GetSeat()), botclient.Options{Bot: botai.Default, Seed: 3})
		if err != nil || st.Result == nil {
			t.Fatalf("新連線應能打完：%v", err)
		}
	})
}

func TestReconnectResumesSeatAndSequence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("flaky")
		mySeat := uint8(s.join.GetSeat())
		ctx, cancel := context.WithCancel(t.Context())
		ws := h.dial(s)
		var firstHalf *botclient.Stats
		go func() {
			firstHalf, _ = botclient.PlayOn(ctx, ws, mySeat, botclient.Options{Bot: botai.Default, Seed: 5})
		}()
		time.Sleep(30 * time.Second) //nolint:forbidigo // synctest 假時鐘：打到一半
		cancel()
		_ = ws.CloseNow()
		synctest.Wait()
		time.Sleep(2 * time.Second) //nolint:forbidigo // 斷線 2 秒

		var presence []bool
		st, err := botclient.PlayOn(t.Context(), h.dial(s), mySeat, botclient.Options{
			Bot: botai.Default, Seed: 5,
			OnMessage: func(m *pb.ServerMessage, _ *botclient.Mirror) {
				if snap := m.GetSnapshot(); snap != nil {
					presence = append(presence, snap.GetPlayers()[mySeat].GetConnected())
				}
			},
		})
		if err != nil || st.Result == nil {
			t.Fatalf("重連後應打完：%v", err)
		}
		if firstHalf.Accepted == 0 || st.Accepted == 0 {
			t.Fatalf("前後半都應有開火：%d／%d", firstHalf.Accepted, st.Accepted)
		}
		if len(st.Rejected) != 0 {
			t.Errorf("重連後 client_seq 應以快照接續，不應被拒：%v", st.Rejected)
		}
		if len(presence) == 0 || !presence[0] {
			t.Errorf("重連後的第一個快照應顯示已連線：%v", presence)
		}
		var mine *pb.PlayerResult
		for _, r := range st.Result.GetResults() {
			if r.GetSeat() == uint32(mySeat) {
				mine = r
			}
		}
		if mine == nil || mine.GetIsBot() || mine.GetDisplayName() != "flaky" {
			t.Errorf("座位應保留給原玩家：%v", mine)
		}
	})
}

// 憲法第 3 條「每局只結算一次」經真實連線：開一發、斷線、重連後把同一個 client_seq 再送一次
// （用戶端沒照 netcode §6 以快照對齊序號），伺服器回 STALE_SEQ；局終落庫一次，帳本分錄裡這一發只有一筆押注、一筆結清。
func TestRetriedFireAfterReconnectSettlesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recordingStore{Memory: store.NewMemory()}
		a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3", WithStore(rec))
		if err != nil {
			t.Fatal(err)
		}
		h := startHarness(t, a)
		s := h.solo("retry")
		mySeat := uint8(s.join.GetSeat())
		good, _ := angles(mySeat)
		ws := h.dial(s)
		readUntil(t, ws, isPlaying)
		send(t, ws, fire(1, good, 2))
		readUntil(t, ws, func(m *pb.ServerMessage) bool {
			for _, e := range m.GetFrame().GetEvents() {
				if b := e.GetBulletFired(); b != nil && uint8(b.GetSeat()) == mySeat && b.GetClientSeq() == 1 {
					return true
				}
			}
			return false
		})
		_ = ws.CloseNow()
		synctest.Wait()
		time.Sleep(2 * time.Second) //nolint:forbidigo // synctest 假時鐘：斷線 2 秒，開火冷卻早已過去，擋重送的只剩序號檢查

		// 重送之後交給 bot 打完（它會送心跳；序號以快照接續，不會再用到 1）。
		ws = h.dial(s)
		send(t, ws, fire(1, good, 2))
		var retried []pb.RejectReason
		st, err := botclient.PlayOn(t.Context(), ws, mySeat, botclient.Options{
			Bot: botai.Default, Seed: 7,
			OnMessage: func(m *pb.ServerMessage, _ *botclient.Mirror) {
				if r := m.GetFireRejected(); r != nil && r.GetClientSeq() == 1 {
					retried = append(retried, r.GetReason())
				}
			},
		})
		if err != nil || st.Result == nil {
			t.Fatalf("重連後應打到局終：%v", err)
		}
		if !slices.Equal(retried, []pb.RejectReason{pb.RejectReason_REJECT_REASON_STALE_SEQ}) {
			t.Errorf("重連後重送同一個序號應恰好被拒一次、原因 STALE_SEQ：%v", retried)
		}

		synctest.Wait() // 局終結果已排入落庫，等落庫器寫完
		rec.mu.Lock()
		defer rec.mu.Unlock()
		if len(rec.saved) != 1 {
			t.Fatalf("應落庫 1 局，實際 %d", len(rec.saved))
		}
		var wager, settle int
		for _, e := range rec.saved[0].Ops.Ledger {
			if e.Seat != mySeat || e.ClientSeq != 1 {
				continue
			}
			switch e.Kind {
			case opsrec.EntryWager:
				wager++
			case opsrec.EntryPayout, opsrec.EntryLose, opsrec.EntryRefund:
				settle++
			}
		}
		if wager != 1 || settle != 1 {
			t.Errorf("這一發應押注 1 筆、結清 1 筆，實際押注 %d、結清 %d", wager, settle)
		}
	})
}

// readBufferSetter 是記憶體網路連線（internal/nettest.Conn）的方法：把接收緩衝設小，對端的寫入就會卡住。
type readBufferSetter interface{ SetReadBufferSize(size int) }

func TestSlowConsumerIsKickedWithoutHurtingOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		seats := h.joinAll("slow", "ok1", "ok2", "ok3")
		var wg sync.WaitGroup
		wg.Go(func() { h.playAll(seats[1:], botai.Default) })

		// slow 用自己的 transport，拿到底層連線後把接收緩衝設為 0：伺服器寫給它的訊息會卡住。
		var raw net.Conn
		tr := h.srv.Client().Transport.(*http.Transport).Clone()
		dial := tr.DialContext
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial(ctx, network, addr)
			raw = c
			return c, err //nolint:wrapcheck // 測試替身
		}
		slowCli := &botclient.Client{Base: h.srv.URL, HTTP: h.srv.Client(), DialHTTP: &http.Client{Transport: tr}}
		slow, err := slowCli.Dial(t.Context(), seats[0].join)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = slow.CloseNow() }()
		// 開局之後才停止接收（lessons L-915）：開局前的倒數（3 秒）房間不送訊息，在那之前停的話，寫入要等開局才卡住，
		// 踢人晚 3 秒，落在原本「等 5 秒」的同一刻，先後交給排程。開局之後每個 tick 都有 Frame。
		readUntil(t, slow, isPlaying)
		setter, ok := raw.(readBufferSetter)
		if !ok {
			t.Fatalf("記憶體網路連線沒有 SetReadBufferSize：%T", raw)
		}
		setter.SetReadBufferSize(0)

		// 下一則（開局的快照或下一個 tick 的 Frame）寫不出去，寫入期限一到就踢：最晚在一個 tick 加寫入期限。
		// 再多一個 tick 才看，檢查的時刻和踢人的時刻不在同一刻（佇列 64 則要 3.2 秒，比寫入期限晚）。
		time.Sleep(room.WriteTimeout + 2*room.TickInterval) //nolint:forbidigo // synctest 假時鐘
		rec := httptest.NewRecorder()
		h.app.AdminHandler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", nil))
		if !regexp.MustCompile(`(?m)^mr_ws_(slow_consumer|write_timeout)_total [1-9]`).MatchString(rec.Body.String()) {
			t.Error("慢用戶端應被踢，並計入 mr_ws_slow_consumer_total 或 mr_ws_write_timeout_total")
		}
		setter.SetReadBufferSize(-1)
		if _, status := readUntil(t, slow, func(*pb.ServerMessage) bool { return false }); status == websocket.StatusNormalClosure {
			t.Errorf("被踢的連線不應以 1000 正常結束")
		}

		// 重連後以快照追上，打完這一局。
		st, err := botclient.PlayOn(t.Context(), h.dial(seats[0]), uint8(seats[0].join.GetSeat()), botclient.Options{Bot: botai.Default, Seed: 4})
		if err != nil || st.Result == nil || st.Snapshots == 0 {
			t.Fatalf("重連後應以快照追上並打完：%v", err)
		}
		wg.Wait()
		for _, s := range seats[1:] {
			if s.err != nil || s.stats.MaxGap != 50*time.Millisecond {
				t.Errorf("%s 不應受慢用戶端影響：err=%v 最大 Frame 間隔 %v", s.name, s.err, s.stats.MaxGap)
			}
		}
	})
}

func TestGracefulShutdownFinishesRoundsAndRejectsNewMatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		s := h.solo("last")
		var (
			st     *botclient.Stats
			playEr error
			wg     sync.WaitGroup
		)
		wg.Go(func() {
			st, playEr = h.cli.Play(t.Context(), s.join, botclient.Options{Bot: botai.Default, Seed: 2})
		})
		time.Sleep(20 * time.Second) //nolint:forbidigo // synctest 假時鐘
		var shutErr error
		wg.Go(func() { shutErr = h.app.Shutdown(context.Background()) })
		synctest.Wait()

		if resp := h.get("/readyz"); resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("排空中 /readyz 應 503，實際 %d", resp.StatusCode)
		}
		login, err := h.cli.Login(t.Context(), "late")
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.cli.Join(t.Context(), login.GetAccessToken())
		var apiErr *botclient.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN || apiErr.Status != http.StatusServiceUnavailable {
			t.Errorf("關機中配對應回 503 SHUTTING_DOWN，實際 %v", err)
		}
		wg.Wait()
		if playEr != nil || st.Result == nil {
			t.Fatalf("進行中的局應打完：%v", playEr)
		}
		if shutErr != nil {
			t.Fatalf("shutdown：%v", shutErr)
		}
		if resp := h.get("/v1/replays/" + s.join.GetMatchId()); resp.StatusCode != http.StatusOK {
			t.Errorf("關機前打完的局應已落庫，取重播 %d", resp.StatusCode)
		}
	})
}

func TestPublicPortHidesAdminAndMetricsStayLowCardinality(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		for _, p := range []string{"/metrics", "/debug/pprof/", "/debug/pprof/goroutine"} {
			if resp := h.get(p); resp.StatusCode != http.StatusNotFound {
				t.Errorf("公開埠 %s 應 404，實際 %d", p, resp.StatusCode)
			}
		}
		seats := h.joinAll("m1", "m2", "m3", "m4")
		h.playAll(seats, botai.Default)
		synctest.Wait()

		rec := httptest.NewRecorder()
		h.app.AdminHandler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", nil))
		series := map[string]map[string]bool{}
		sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
		le := regexp.MustCompile(`,?le="[^"]*"`)
		for sc.Scan() {
			line := sc.Text()
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key := line[:strings.LastIndexByte(line, ' ')]
			name, labels, _ := strings.Cut(key, "{")
			for _, suf := range []string{"_bucket", "_sum", "_count"} {
				name = strings.TrimSuffix(name, suf)
			}
			if series[name] == nil {
				series[name] = map[string]bool{}
			}
			series[name][le.ReplaceAllString(labels, "")] = true
		}
		if len(series["mr_fire_total"]) == 0 || len(series["mr_rtp_ratio"]) == 0 {
			t.Fatalf("指標輸出缺少遊戲指標：%d 個家族", len(series))
		}
		for name, s := range series {
			if strings.HasPrefix(name, "mr_") && len(s) > 50 {
				t.Errorf("%s 有 %d 個序列（上限 50，backend.md §7）", name, len(s))
			}
		}
		// 房間 id、玩家 id 不得出現在標籤裡。
		if strings.Contains(rec.Body.String(), seats[0].join.GetRoomId()) || strings.Contains(rec.Body.String(), seats[0].login.GetPlayerId()) {
			t.Error("指標標籤含 room_id 或 player_id")
		}
	})
}

// recordingStore 記下落庫的每一局，讓 bubble 外把真實的局終結果寫進 PostgreSQL。
type recordingStore struct {
	*store.Memory
	mu    sync.Mutex
	saved []*store.Match
	names []store.Player
}

func (r *recordingStore) SaveMatch(ctx context.Context, rec *store.Match) error {
	r.mu.Lock()
	r.saved = append(r.saved, rec)
	r.mu.Unlock()
	return r.Memory.SaveMatch(ctx, rec) //nolint:wrapcheck // 測試替身
}

func (r *recordingStore) CreatePlayer(ctx context.Context, p store.Player) error {
	r.mu.Lock()
	r.names = append(r.names, p)
	r.mu.Unlock()
	return r.Memory.CreatePlayer(ctx, p) //nolint:wrapcheck // 測試替身
}

// 真實一局（含 bot 座位）的局終結果能滿足資料庫的所有約束，並能從排行榜與重播讀回。
// synctest bubble 內不能用真實網路，所以先在 bubble 內打完、記下要落庫的內容，再在外面寫進 PostgreSQL。
func TestRealOutcomePersistsToPostgres(t *testing.T) {
	rec := &recordingStore{Memory: store.NewMemory()}
	synctest.Test(t, func(t *testing.T) {
		a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3", WithStore(rec))
		if err != nil {
			t.Fatal(err)
		}
		h := startHarness(t, a)
		s := h.solo("pg")
		if _, err := h.cli.Play(t.Context(), s.join, botclient.Options{Bot: botai.Default, Seed: 1}); err != nil {
			t.Fatal(err)
		}
	})
	if len(rec.saved) != 1 {
		t.Fatalf("應落庫 1 局，實際 %d", len(rec.saved))
	}
	pg := storetest.OpenIsolated(t)
	for _, p := range rec.names {
		if err := pg.CreatePlayer(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	m := rec.saved[0]
	if err := pg.SaveMatch(t.Context(), m); err != nil {
		t.Fatalf("真實局終結果寫入 PostgreSQL 失敗：%v", err)
	}
	r, err := pg.GetReplay(t.Context(), m.ID)
	if err != nil || len(r.Log) == 0 {
		t.Fatalf("讀回重播：%v", err)
	}
	var log pb.ReplayLog
	if err := proto.Unmarshal(r.Log, &log); err != nil || log.GetFinalStateHash() != m.FinalHash {
		t.Fatalf("重播內容不符：%v", err)
	}
	rows, err := pg.DailyLeaderboard(t.Context(), store.Day(m.EndedAt), 10)
	if err != nil || len(rows) != 1 || rows[0].Name != "pg" {
		t.Fatalf("排行榜應只有 1 位真人（bot 不入榜）：%v %+v", err, rows)
	}
}

// 同一位玩家反覆配對不會一直開新房；配對後都不連線的房間在 HelloWait 後關閉（安全審查 2026-12-05；
// protocol.md §4、game-rules.md §2 WAITING）。
func TestRepeatedJoinDoesNotOpenRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		login, err := h.cli.Login(t.Context(), "flood")
		if err != nil {
			t.Fatal(err)
		}
		first, err := h.cli.Join(t.Context(), login.GetAccessToken())
		if err != nil {
			t.Fatal(err)
		}
		for i := range 5 {
			j, err := h.cli.Join(t.Context(), login.GetAccessToken())
			if err != nil || j.GetRoomId() != first.GetRoomId() || j.GetSeat() != first.GetSeat() {
				t.Fatalf("第 %d 次再配對應回原座位：%v / %v（%v）", i+2, j, first, err)
			}
		}
		if n := h.app.Hub.Count(); n != 1 {
			t.Errorf("反覆配對只應有 1 間房，實際 %d", n)
		}
		time.Sleep(testConfig().HelloWait + time.Second) //nolint:forbidigo // synctest 假時鐘
		synctest.Wait()
		if n := h.app.Hub.Count(); n != 0 {
			t.Errorf("沒有人連上的房間應已關閉，實際還有 %d 間", n)
		}
	})
}

// 慢慢送請求本文的連線不能一直佔著（安全審查 2026-12-05）：公開埠沒設 ReadTimeout（會連 WebSocket 一起切掉），
// 改在讀本文時設期限，5 秒內沒送完就回 400。
func TestSlowRequestBodyIsCutOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		u, err := url.Parse(h.srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		c, err := h.srv.Client().Transport.(*http.Transport).DialContext(t.Context(), "tcp", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		start := time.Now() //nolint:forbidigo // synctest 假時鐘
		// 宣告 100 位元組的本文，一個位元組都不送。
		if _, err := io.WriteString(c, "POST /v1/auth/guest HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-protobuf\r\nContent-Length: 100\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(start.Add(30 * time.Second)) // 修正前伺服器會一直等，用這個期限結束測試
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		elapsed := time.Since(start) //nolint:forbidigo // synctest 假時鐘
		if err != nil {
			t.Fatalf("%v 後仍沒有回應：%v", elapsed, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || elapsed > 6*time.Second {
			t.Errorf("應在約 5 秒時回 400，實際 %d、%v", resp.StatusCode, elapsed)
		}
	})
}
