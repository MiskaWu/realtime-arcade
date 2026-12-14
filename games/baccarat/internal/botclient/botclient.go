// Package botclient 是百家樂的無頭用戶端：訪客登入、連上牌桌、押一注、等到結算。
// 走和瀏覽器相同的 HTTPS 與 WebSocket（protocol.md），給 L6 冒煙與本機試跑用；不做策略，押哪一區由呼叫端決定。
package botclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

const (
	protocolVersion = 1
	betIDLen        = 16
	pingEvery       = 5 * time.Second // 伺服器 15 秒沒收到任何訊息就關線（table.md 的閒置期限）
	minRemaining    = 1500            // 快照裡的下注時間剩不到這麼多毫秒就等下一局，避免晚到被退
	maxAttempts     = 3               // 注被退回時最多再試幾局
)

var (
	// ErrLogin 是登入失敗（訪客或演練）。
	ErrLogin = errors.New("登入失敗")
	// ErrClosed 是還沒等到結算連線就結束了。
	ErrClosed = errors.New("連線在結算前結束")
	// ErrRejected 是連續幾局的注都被退回。
	ErrRejected = errors.New("注一直被退回")
	// ErrServer 是伺服器送來錯誤訊息。
	ErrServer = errors.New("伺服器回錯誤")
	// ErrVoided 是押注的那一局作廢：注已退回，但這一局沒有打完，冒煙不算通過。
	ErrVoided = errors.New("這一局作廢")
	// ErrInsecure 是要把演練憑證送到不是 https、也不是本機的服務根。
	ErrInsecure = errors.New("演練憑證只能送到 https 或本機")
)

// Client 連到一個百家樂服務。
type Client struct {
	// Base 是服務根：伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/baccarat）；結尾斜線可有可無。
	Base string
	// HTTP 用來登入與建立 WebSocket；nil 用 http.DefaultClient。
	HTTP *http.Client
	// Drill 不是 nil 時用演練登入（統計依演練與族群分得出這個 bot）；nil 是訪客登入（真人）。
	Drill *Drill
}

// Drill 是演練登入要帶的東西（platform/opsmetrics/SPEC.md §3）：演練憑證只送到 https 或本機。
type Drill struct {
	Key        string // 演練憑證（秘密：從環境變數讀，不放命令列、不寫日誌）
	ID, Cohort string // 演練編號、bot 族群
}

// Result 是一局的結果。
type Result struct {
	RoundID string
	Area    pb.Area
	Amount  uint32
	Winner  pb.Area
	Before  uint64 // 押注前的積分
	After   uint64 // 結算後的積分
}

// PlayOne 以訪客登入，在下一個還來得及的下注時段押 amount 在 area，等到這一局的結算再關線。
// 押注的那一局作廢時回 ErrVoided：注雖然退回了，這一局沒有打完。
func (c *Client) PlayOne(ctx context.Context, name string, area pb.Area, amount uint32) (*Result, error) {
	base, err := c.BaseURL()
	if err != nil {
		return nil, err
	}
	login, err := c.Login(ctx, base, name)
	if err != nil {
		return nil, err
	}
	ws, err := c.Dial(ctx, base, login.GetWsUrl())
	if err != nil {
		return nil, err
	}
	defer func() { _ = ws.CloseNow() }()
	s := &session{ws: ws, area: area, amount: amount, res: &Result{Area: area, Amount: amount, Before: login.GetBalance()}}
	if err := s.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{
		Hello: &pb.Hello{ProtocolVersion: protocolVersion, AccessToken: login.GetAccessToken(), ClientBuild: "bot"},
	}}); err != nil {
		return nil, err
	}
	if err := s.run(ctx); err != nil {
		return nil, err
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
	return s.res, nil
}

// BaseURL 是服務根，結尾補上斜線：相對參照（v1/…）才會解析在前綴底下。
func (c *Client) BaseURL() (*url.URL, error) {
	base, err := url.Parse(strings.TrimSuffix(c.Base, "/") + "/")
	if err != nil {
		return nil, fmt.Errorf("服務根 %q: %w", c.Base, err)
	}
	return base, nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Login 登入：有 Drill 時用演練登入，否則是訪客登入；base 是服務根（結尾帶斜線，見 BaseURL）。
func (c *Client) Login(ctx context.Context, base *url.URL, name string) (*pb.GuestLoginResponse, error) {
	body, err := proto.Marshal(&pb.GuestLoginRequest{DisplayName: name})
	if err != nil {
		return nil, fmt.Errorf("編碼登入請求: %w", err)
	}
	u := base.ResolveReference(&url.URL{Path: "v1/auth/guest"})
	if c.Drill != nil {
		if !safeForSecret(base) {
			return nil, fmt.Errorf("服務根 %s: %w", base.Redacted(), ErrInsecure)
		}
		u = base.ResolveReference(&url.URL{Path: "v1/auth/drill", RawQuery: url.Values{"drill_id": {c.Drill.ID}, "bot_cohort": {c.Drill.Cohort}}.Encode()})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("建立登入請求: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	hc := c.httpClient()
	if c.Drill != nil {
		req.Header.Set("Authorization", "Bearer "+c.Drill.Key)
		// 不跟轉址：Go 轉到同一台主機時照樣帶 Authorization（https 轉成 http 也是），收到轉址就當登入失敗。
		noRedirect := *hc
		noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		hc = &noRedirect
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrLogin, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("%w: 讀回應: %w", ErrLogin, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: HTTP %d", ErrLogin, resp.StatusCode)
	}
	var out pb.GuestLoginResponse
	if err := proto.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%w: 解回應: %w", ErrLogin, err)
	}
	return &out, nil
}

// Dial 依登入回應的 ws_url 建立 WebSocket（還沒送 Hello）。
func (c *Client) Dial(ctx context.Context, base *url.URL, wsURL string) (*websocket.Conn, error) {
	ref, err := url.Parse(wsURL)
	if err != nil {
		return nil, fmt.Errorf("ws_url %q: %w", wsURL, err)
	}
	u := base.ResolveReference(ref)
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	ws, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: c.httpClient()}) //nolint:bodyclose // 由 websocket 套件管理
	if err != nil {
		return nil, fmt.Errorf("連線 %s: %w", u.Redacted(), err)
	}
	return ws, nil
}

// session 是一條連線上的一局：押注送出後等接受，接受後等這一局的個人結算。
type session struct {
	ws       *websocket.Conn
	area     pb.Area
	amount   uint32
	res      *Result
	pending  []byte // 送出、還沒回覆的注
	placed   string // 被接受的注所屬的局
	attempts int
}

func (s *session) send(ctx context.Context, m *pb.ClientMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return fmt.Errorf("編碼上行訊息: %w", err)
	}
	if err := s.ws.Write(ctx, websocket.MessageBinary, b); err != nil {
		return fmt.Errorf("送出: %w", err)
	}
	return nil
}

func (s *session) run(ctx context.Context) error {
	msgs := make(chan *pb.ServerMessage, 64)
	readErr := make(chan error, 1)
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			_, b, err := s.ws.Read(readCtx)
			if err != nil {
				readErr <- err
				return
			}
			var m pb.ServerMessage
			if err := proto.Unmarshal(b, &m); err != nil {
				readErr <- fmt.Errorf("解下行訊息: %w", err)
				return
			}
			select {
			case msgs <- &m:
			case <-readCtx.Done():
				return
			}
		}
	}()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case m := <-msgs:
			done, err := s.handle(ctx, m)
			if err != nil || done {
				return err
			}
		case err := <-readErr:
			return fmt.Errorf("%w（關線碼 %d）: %w", ErrClosed, websocket.CloseStatus(err), err)
		case <-ping.C:
			if err := s.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}}); err != nil {
				return err
			}
		case <-ctx.Done():
			return fmt.Errorf("等結算: %w", ctx.Err())
		}
	}
}

// handle 處理一則下行訊息；回 true 表示這一局的結算已收到。
func (s *session) handle(ctx context.Context, m *pb.ServerMessage) (bool, error) {
	switch p := m.GetPayload().(type) {
	case *pb.ServerMessage_TableSnapshot:
		snap := p.TableSnapshot
		if snap.GetPhase() == pb.TablePhase_TABLE_PHASE_OPEN && snap.GetClosesAtMs()-snap.GetServerTimeMs() > minRemaining {
			return false, s.bet(ctx, snap.GetRoundId())
		}
	case *pb.ServerMessage_RoundOpened:
		return false, s.bet(ctx, p.RoundOpened.GetRoundId())
	case *pb.ServerMessage_BetAccepted:
		if bytes.Equal(p.BetAccepted.GetBet().GetBetId(), s.pending) {
			s.pending, s.placed, s.res.RoundID = nil, p.BetAccepted.GetRoundId(), p.BetAccepted.GetRoundId()
		}
	case *pb.ServerMessage_BetRejected:
		if bytes.Equal(p.BetRejected.GetBetId(), s.pending) {
			s.pending = nil
			if s.attempts >= maxAttempts {
				return false, fmt.Errorf("%w: 最後一次是 %s", ErrRejected, p.BetRejected.GetReason())
			}
		}
	case *pb.ServerMessage_MyResult:
		r := p.MyResult
		if s.placed != "" && r.GetRoundId() == s.placed {
			if r.GetVoided() {
				return false, fmt.Errorf("%w: %s", ErrVoided, s.placed)
			}
			s.res.Winner, s.res.After = r.GetWinner(), r.GetBalance()
			return true, nil
		}
	case *pb.ServerMessage_RoundVoided:
		if s.placed != "" && p.RoundVoided.GetRoundId() == s.placed {
			return false, fmt.Errorf("%w: %s（%s）", ErrVoided, s.placed, p.RoundVoided.GetReason())
		}
	case *pb.ServerMessage_Error:
		return false, fmt.Errorf("%w: %s", ErrServer, p.Error.GetCode())
	}
	return false, nil
}

// bet 在這一局押注；已經有注在等回覆或已被接受時不重押。
func (s *session) bet(ctx context.Context, round string) error {
	if s.pending != nil || s.placed != "" || round == "" {
		return nil
	}
	id := make([]byte, betIDLen)
	_, _ = rand.Read(id) // crypto/rand.Read 不會失敗（Go 1.24 起）
	s.pending = id
	s.attempts++
	return s.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{
		PlaceBet: &pb.PlaceBet{RoundId: round, BetId: id, Area: s.area, Amount: s.amount},
	}})
}

// safeForSecret：演練憑證只走 https，或送到本機（測試與本機演練），不以明文送到別台機器。
func safeForSecret(base *url.URL) bool {
	if base.Scheme == "https" {
		return true
	}
	if base.Scheme != "http" {
		return false
	}
	h := base.Hostname()
	if h == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Unmap().IsLoopback()
}
