// Package botclient 是老虎機的無頭用戶端：走真實的 HTTPS 與 WebSocket，只用公開的協定（proto/slots/v1）。
// 給 bot 與部署後檢查（L6）用。每一局用自己記的帳核對伺服器回的餘額，對不上就失敗。
package botclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	neturl "net/url"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// 用戶端的錯誤。
var (
	ErrLogin    = errors.New("登入失敗")
	ErrProtocol = errors.New("伺服器回的訊息不符協定")
	ErrRejected = errors.New("伺服器拒絕")
	ErrLedger   = errors.New("餘額和自己記的帳對不上")
	ErrOption   = errors.New("設定不合用")
	// ErrTitleClosed：伺服器沒有開放這一款（不存在、沒在這個部署環境開放、或維護中）。
	ErrTitleClosed = errors.New("這一款沒有開放")
)

// protocolVersion 是 Hello 帶的協定版本。
const protocolVersion = 1

// replyWait 是等一則回覆的上限。
const replyWait = 10 * time.Second

// 一條連線每秒收 wsconn.RatePerSecond 則、最多連發 wsconn.RateBurst 則，超過就關線；一局是轉與確認兩則。
// 前 BurstRounds 局不等，之後平均每 SpinGap 最多開一局（上限的八成速度），所以轉幾局都不會被關線；來回本來就比它久時不再多等。
const (
	BurstRounds = 8
	SpinGap     = 250 * time.Millisecond
)

// 進場（Hello、ActivateSeed）加上不等的那幾局放得進連發量，間隔不短於速率上限；改了任一邊而放不進去時這裡編譯失敗。
const (
	_ = uint(wsconn.RateBurst - 2 - 2*BurstRounds)
	_ = uint(SpinGap - 2*time.Second/wsconn.RatePerSecond)
)

// Client 連到一個服務根。Base 是伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/slots），結尾有沒有斜線都可以。
type Client struct {
	Base string
	HTTP *http.Client // nil 用 http.DefaultClient
}

// Options 是一次遊玩的設定。
type Options struct {
	Title      string // 款式 id，必填
	Rounds     int
	LineBet    int64
	ClientSeed string
	Drill      *Drill // nil = 訪客登入（真人）
	Token      string // 已經登入的憑證（Login 給的）：有給就不再登入，同一位玩家可以依序玩好幾款；空字串用 Drill 登入
}

// Drill 是演練登入：帶演練憑證、演練編號與 bot 族群，統計才分得出這個 bot（platform/opsmetrics/SPEC.md §3）。
type Drill struct {
	Key    string // 演練憑證：秘密，呼叫端從環境變數讀，不放命令列
	ID     string // 演練編號
	Cohort string // bot 族群
}

// Result 是打完之後的狀態。
type Result struct {
	Rounds  int
	Balance int64 // 最後的餘額（和自己記的帳相同）
	Won     int64 // 各局贏分的合計
	Wagered int64 // 各局總押注的合計（驗收 F2：和統計的 wager_total 逐位對帳）
}

// Play 以新的訪客登入（或演練登入，或 Token 那位玩家）、啟用種子期，轉 Rounds 局。
func (c *Client) Play(ctx context.Context, o Options) (Result, error) {
	if o.Title == "" {
		return Result{}, fmt.Errorf("沒有指定款式: %w", ErrOption)
	}
	tok := o.Token
	if tok == "" {
		var err error
		if tok, err = c.Login(ctx, o.Drill); err != nil {
			return Result{}, err
		}
	}
	base := strings.TrimSuffix(c.Base, "/")
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/v1/ws", &websocket.DialOptions{HTTPClient: c.HTTP})
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		return Result{}, fmt.Errorf("連線: %w", err)
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(wsconn.MaxServerMessage) // 不用函式庫預設的 32 KiB（lessons L-1600）
	s := &session{ws: ws}

	m, err := s.call(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: protocolVersion, AccessToken: tok, TitleId: o.Title}}})
	if websocket.CloseStatus(err) == wsconn.CloseTitle {
		return Result{}, fmt.Errorf("款式 %s: %w", o.Title, ErrTitleClosed)
	}
	if err != nil {
		return Result{}, err
	}
	w := m.GetWelcome()
	if w == nil {
		return Result{}, fmt.Errorf("回 Hello 的要是 Welcome，收到 %v: %w", m, ErrProtocol)
	}
	if !slices.Contains(w.GetLineBetOptions(), o.LineBet) {
		return Result{}, fmt.Errorf("線注 %d，選項 %v: %w", o.LineBet, w.GetLineBetOptions(), ErrOption)
	}
	commit := w.GetSeeds().GetActive().GetCommit()
	if commit == "" {
		if commit, err = s.activate(ctx, w.GetSeeds().GetPending().GetCommit(), o.ClientSeed); err != nil {
			return Result{}, err
		}
	}
	r := Result{Balance: w.GetBalance()}
	pace := time.NewTicker(SpinGap)
	defer pace.Stop()
	for n := range o.Rounds {
		if n >= BurstRounds {
			select {
			case <-pace.C:
			case <-ctx.Done():
				return r, fmt.Errorf("第 %d 局: %w", r.Rounds+1, ctx.Err())
			}
		}
		if err := s.spin(ctx, o, commit, w.GetBetUnits(), &r); err != nil {
			return r, fmt.Errorf("第 %d 局: %w", r.Rounds+1, err)
		}
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
	return r, nil
}

// Login 登入一位新玩家，回傳憑證：d 是 nil 就是訪客（真人），有給就是演練登入（演練 bot）。
func (c *Client) Login(ctx context.Context, d *Drill) (string, error) {
	base := strings.TrimSuffix(c.Base, "/")
	url := base + "/v1/auth/guest"
	if d != nil {
		if err := safeForSecret(base); err != nil {
			return "", err
		}
		url = base + "/v1/auth/drill?" + neturl.Values{"drill_id": {d.ID}, "bot_cohort": {d.Cohort}}.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(nil))
	if err != nil {
		return "", fmt.Errorf("登入請求: %w", err)
	}
	if d != nil {
		req.Header.Set("Authorization", "Bearer "+d.Key)
	}
	h := c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	res, err := h.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrLogin, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrLogin, err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: HTTP %d", ErrLogin, res.StatusCode)
	}
	var out pb.GuestLoginResponse
	if err := proto.Unmarshal(b, &out); err != nil {
		return "", fmt.Errorf("%w: %w", ErrLogin, err)
	}
	if out.GetAccessToken() == "" {
		return "", fmt.Errorf("%w: 回應沒有憑證", ErrLogin)
	}
	return out.GetAccessToken(), nil
}

type session struct{ ws *websocket.Conn }

// call 送一則訊息，回傳下一則不是 Pong 的回覆。
func (s *session) call(ctx context.Context, m *pb.ClientMessage) (*pb.ServerMessage, error) {
	if err := s.send(ctx, m); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, replyWait)
	defer cancel()
	for {
		_, b, err := s.ws.Read(ctx)
		if err != nil {
			return nil, fmt.Errorf("等回覆（關線碼 %d）: %w", websocket.CloseStatus(err), err)
		}
		var out pb.ServerMessage
		if err := proto.Unmarshal(b, &out); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrProtocol, err)
		}
		if rej := out.GetRejected(); rej != nil {
			return nil, fmt.Errorf("%w: %s", ErrRejected, rej.GetCode())
		}
		if out.GetPong() == nil {
			return &out, nil
		}
	}
}

func (s *session) activate(ctx context.Context, pending, clientSeed string) (string, error) {
	m, err := s.call(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: clientSeed, ExpectedCommit: pending}}})
	if err != nil {
		return "", fmt.Errorf("啟用種子期: %w", err)
	}
	a := m.GetSeedActivated().GetSeeds().GetActive()
	if a.GetCommit() != pending || a.GetClientSeed() != clientSeed {
		return "", fmt.Errorf("啟用的種子期和送出的不同: %v: %w", m, ErrProtocol)
	}
	return a.GetCommit(), nil
}

// spin 轉一局並確認，用 r 記的帳核對伺服器回的餘額。
func (s *session) spin(ctx context.Context, o Options, commit string, betUnits int64, r *Result) error {
	id := ids.UUID()
	m, err := s.call(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Spin{Spin: &pb.Spin{RoundId: id, TitleId: o.Title, LineBet: o.LineBet, ExpectedCommit: commit}}})
	if err != nil {
		return err
	}
	rd := m.GetSpinResult().GetRound()
	if rd.GetRoundId() != id || rd.GetCommit() != commit || rd.GetLineBet() != o.LineBet {
		return fmt.Errorf("回的不是這一局: %v: %w", m, ErrProtocol)
	}
	var won int64 // 基本局加免費遊戲的每一轉（game-rules §9.1）
	for _, ws := range append([][]*pb.Win{rd.GetWins()}, freeWins(rd)...) {
		for _, w := range ws {
			won += w.GetAmount()
		}
	}
	bet := o.LineBet * betUnits
	if rd.GetTotalBet() != bet || won != rd.GetTotalWin() || rd.GetBalanceBefore() != r.Balance || rd.GetBalanceAfter() != r.Balance-bet+won {
		return fmt.Errorf("帳上 %d、押 %d、贏 %d，伺服器回 %d→%d（贏 %d）: %w",
			r.Balance, bet, won, rd.GetBalanceBefore(), rd.GetBalanceAfter(), rd.GetTotalWin(), ErrLedger)
	}
	if err := s.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Ack{Ack: &pb.Ack{RoundId: id}}}); err != nil {
		return err
	}
	r.Rounds, r.Balance, r.Won, r.Wagered = r.Rounds+1, rd.GetBalanceAfter(), r.Won+won, r.Wagered+bet
	return nil
}

func freeWins(rd *pb.Round) [][]*pb.Win {
	out := make([][]*pb.Win, len(rd.GetFreeSpins()))
	for i, f := range rd.GetFreeSpins() {
		out[i] = f.GetWins()
	}
	return out
}

func (s *session) send(ctx context.Context, m *pb.ClientMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return fmt.Errorf("編碼: %w", err)
	}
	if err := s.ws.Write(ctx, websocket.MessageBinary, b); err != nil {
		return fmt.Errorf("送出: %w", err)
	}
	return nil
}

// safeForSecret：演練憑證只走 https，或送到本機（測試與本機演練），不以明文送到別台機器。
func safeForSecret(base string) error {
	u, err := neturl.Parse(base)
	if err != nil {
		return fmt.Errorf("服務根解不開: %w", ErrOption)
	}
	if u.Scheme == "https" || u.Scheme == "http" && loopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("演練憑證只能送到 https 或本機，服務根是 %q: %w", base, ErrOption)
}

func loopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Unmap().IsLoopback()
}
