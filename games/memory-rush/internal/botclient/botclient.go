// Package botclient 是走真實 HTTPS 與 WebSocket 的無頭用戶端：games/memory-rush/cmd/bot、L3 整合測試與 L5 壓測共用。
// 它只看伺服器送來的公開資訊（不 import sim 的內部套件），決策交給 botai。
package botclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// ProtocolVersion 是用戶端說的協定版本（protocol.md §2）。
const ProtocolVersion = 1

// Client 是一個服務根加上傳輸設定。
type Client struct {
	// Base 是服務根（protocol.md §4「網址的基準」）：例如 http://127.0.0.1:8080，掛在網址前綴底下時是 https://host/memory-rush。
	// 結尾的 / 可有可無；請求路徑與 ws_url 都對它解析。
	Base string
	HTTP *http.Client // nil 用 http.DefaultClient
	// DialHTTP 可替換 WebSocket 握手用的 HTTP 用戶端（L3 測試用記憶體網路）。
	DialHTTP *http.Client
}

// APIError 是非 2xx 的 HTTP 回應。
type APIError struct {
	Status int
	Code   pb.ErrorCode
	// RetryAfter 是 Retry-After 標頭（protocol.md §6：503、429 會帶）；沒有或無法解析時為 0。
	RetryAfter time.Duration
}

func (e *APIError) Error() string { return fmt.Sprintf("HTTP %d %v", e.Status, e.Code) }

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// resolve 把相對參照（v1/…）或絕對網址對服務根解析（RFC 3986 §5）。
// 服務根結尾補上 /：否則 https://host/memory-rush 加 v1/ws 會解析成 https://host/v1/ws。
func (c *Client) resolve(ref string) (*url.URL, error) {
	base, err := url.Parse(c.Base)
	if err != nil {
		return nil, fmt.Errorf("解析服務根 %q: %w", c.Base, err)
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
		base.RawPath = ""
	}
	r, err := url.Parse(ref)
	if err != nil {
		return nil, fmt.Errorf("解析 %q: %w", ref, err)
	}
	return base.ResolveReference(r), nil
}

// post 送出 protobuf 請求；path 是相對參照（v1/…），對服務根解析。
func (c *Client) post(ctx context.Context, path, bearer string, in, out proto.Message) error {
	body, err := proto.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	u, err := c.resolve(path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("new request %s: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("Accept", "application/x-protobuf")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		var e pb.Error
		_ = proto.Unmarshal(b, &e)
		sec, _ := strconv.Atoi(resp.Header.Get("Retry-After")) // 伺服器只送秒數；HTTP 日期格式不支援，當成沒有
		return &APIError{Status: resp.StatusCode, Code: e.GetCode(), RetryAfter: time.Duration(max(sec, 0)) * time.Second}
	}
	if err := proto.Unmarshal(b, out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

// Login 以訪客身分登入。
func (c *Client) Login(ctx context.Context, name string) (*pb.GuestLoginResponse, error) {
	var out pb.GuestLoginResponse
	if err := c.post(ctx, "v1/auth/guest", "", &pb.GuestLoginRequest{DisplayName: name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ErrInsecureDrill 是服務根不是 https 也不是本機，演練憑證不送（platform/opsmetrics/SPEC.md §3）。
var ErrInsecureDrill = errors.New("演練憑證只送 https 或本機")

// DrillLogin 用演練憑證登入（protocol.md §4）：簽出的工作階段是 drillID 這個演練、cohort 族群的 bot，配對時只和同一個演練同房。
// 服務根不是 https、也不是本機（localhost 或迴路位址）時不送出，回 ErrInsecureDrill。
func (c *Client) DrillLogin(ctx context.Context, name, drillID, cohort, key string) (*pb.GuestLoginResponse, error) {
	u, err := c.resolve("v1/auth/drill")
	if err != nil {
		return nil, err
	}
	if !secretSafe(u) {
		return nil, fmt.Errorf("%s://%s: %w", u.Scheme, u.Host, ErrInsecureDrill)
	}
	q := url.Values{"drill_id": {drillID}, "bot_cohort": {cohort}}
	var out pb.GuestLoginResponse
	if err := c.post(ctx, "v1/auth/drill?"+q.Encode(), key, &pb.GuestLoginRequest{DisplayName: name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// secretSafe 回報 u 能不能帶秘密：https，或 http 但主機是本機。
func secretSafe(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		ip, err := netip.ParseAddr(h)
		return h == "localhost" || err == nil && ip.IsLoopback()
	}
	return false
}

// Join 配對（長輪詢）。
func (c *Client) Join(ctx context.Context, access string) (*pb.JoinMatchResponse, error) {
	var out pb.JoinMatchResponse
	if err := c.post(ctx, "v1/match/join", access, &pb.JoinMatchRequest{ProtocolVersion: ProtocolVersion}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WSURL 把 ws_url（伺服器給相對參照 v1/ws，也可能是絕對網址）對服務根解析，再把 http(s) 換成 ws(s)。
func (c *Client) WSURL(wsURL string) (string, error) {
	u, err := c.resolve(wsURL)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	return u.String(), nil
}

// Dial 建立 WebSocket 並送出 Hello。
func (c *Client) Dial(ctx context.Context, join *pb.JoinMatchResponse) (*websocket.Conn, error) {
	wsURL, err := c.WSURL(join.GetWsUrl())
	if err != nil {
		return nil, err
	}
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: c.DialHTTP}) //nolint:bodyclose // 由 websocket 套件管理
	if err != nil {
		return nil, fmt.Errorf("dial ws: %w", err)
	}
	ws.SetReadLimit(64 << 10)
	if err := Send(ctx, ws, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{
		ProtocolVersion: ProtocolVersion, RoomToken: join.GetRoomToken(), ClientBuild: "botclient",
	}}}); err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	return ws, nil
}

// Send 編碼並送出一則上行訊息。
func Send(ctx context.Context, ws *websocket.Conn, m *pb.ClientMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode client message: %w", err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
		return fmt.Errorf("ws write: %w", err)
	}
	return nil
}

// Read 讀一則下行訊息。
func Read(ctx context.Context, ws *websocket.Conn) (*pb.ServerMessage, error) {
	_, b, err := ws.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("ws read: %w", err)
	}
	var m pb.ServerMessage
	if err := proto.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("decode server message: %w", err)
	}
	return &m, nil
}

// Stats 是一局的統計（壓測與測試斷言用）。
type Stats struct {
	Seat        uint8
	Frames      int
	Snapshots   int
	Fired       int // 送出的 Fire
	Accepted    int // 自己的 BulletFired
	Rejected    map[pb.RejectReason]int
	Result      *pb.RoundResult
	CloseStatus websocket.StatusCode
	LastTick    uint32
	// MaxGap 是相鄰兩個 Frame 的最大到達間隔（抖動觀察）。
	MaxGap time.Duration
}

// Mirror 是用戶端可見的公開狀態（給 botai 的 view.View）。
type Mirror struct {
	View    view.View
	mine    map[uint32]uint32 // 自己的子彈 id → 押注
	started bool
}

// NewMirror 建立空鏡像。
func NewMirror() *Mirror { return &Mirror{mine: map[uint32]uint32{}} }

// ApplySnapshot 以快照整個取代鏡像。
func (m *Mirror) ApplySnapshot(s *pb.Snapshot) {
	v := &m.View
	v.Tick, v.Phase = s.GetTick(), view.Phase(s.GetPhase())
	copy(v.Prices[:], s.GetPrices())
	v.Targets = v.Targets[:0]
	for _, t := range s.GetTargets() {
		v.Targets = append(v.Targets, view.Target{ID: t.GetId(), Kind: view.Kind(t.GetKind()), PathID: uint16(t.GetPathId()), SpawnTick: t.GetSpawnTick()})
	}
	for _, p := range s.GetPlayers() {
		if uint8(p.GetSeat()) == v.Seat {
			v.Chips, v.LastClientSeq, v.NextFireTick = p.GetChips(), p.GetLastClientSeq(), p.GetNextFireTick()
		}
	}
	clear(m.mine)
	for _, b := range s.GetBullets() {
		if uint8(b.GetSeat()) == v.Seat {
			m.mine[b.GetId()] = b.GetBet()
		}
	}
	m.started = true
}

// ApplyFrame 依序套用一個 tick 的事件（protocol.md §5：事件順序即處理順序）。
func (m *Mirror) ApplyFrame(f *pb.Frame) {
	v := &m.View
	v.Tick = f.GetTick()
	copy(v.Prices[:], f.GetPrices())
	for _, e := range f.GetEvents() {
		switch k := e.GetKind().(type) {
		case *pb.Event_PhaseChanged:
			v.Phase = view.Phase(k.PhaseChanged.GetPhase())
		case *pb.Event_Spawned:
			s := k.Spawned
			v.Targets = append(v.Targets, view.Target{ID: s.GetTargetId(), Kind: view.Kind(s.GetKind()), PathID: uint16(s.GetPathId()), SpawnTick: s.GetSpawnTick()})
		case *pb.Event_BulletFired:
			b := k.BulletFired
			if uint8(b.GetSeat()) == v.Seat {
				m.mine[b.GetBulletId()] = b.GetBet()
				v.Chips -= uint64(b.GetBet())
				v.NextFireTick = b.GetFireTick() + uint32(view.FireCooldown)
				v.LastClientSeq = max(v.LastClientSeq, b.GetClientSeq())
			}
		case *pb.Event_Hit:
			h := k.Hit
			if _, ok := m.mine[h.GetBulletId()]; ok {
				v.Chips += h.GetPayout()
				delete(m.mine, h.GetBulletId())
			}
			if h.GetKilled() {
				v.Targets = removeTarget(v.Targets, h.GetTargetId())
			}
		case *pb.Event_BulletExpired:
			if bet, ok := m.mine[k.BulletExpired.GetBulletId()]; ok {
				v.Chips += uint64(bet)
				delete(m.mine, k.BulletExpired.GetBulletId())
			}
		}
	}
	// 走完路徑的目標沒有事件，依路徑時長移除。
	alive := v.Targets[:0]
	for i := range v.Targets {
		if view.Alive(&v.Targets[i], int64(v.Tick)) {
			alive = append(alive, v.Targets[i])
		}
	}
	v.Targets = alive
}

func removeTarget(ts []view.Target, id uint32) []view.Target {
	for i := range ts {
		if ts[i].ID == id {
			return append(ts[:i], ts[i+1:]...)
		}
	}
	return ts
}

// Options 是 Play 的參數。
type Options struct {
	Bot       botai.Config
	Seed      uint64
	PingEvery time.Duration // 預設 2 秒（protocol.md §3：保活）
	// OnMessage 在每則下行訊息套用後呼叫（測試觀察用，可為 nil）。
	OnMessage func(m *pb.ServerMessage, mirror *Mirror)
}

// ErrClosedEarly 表示局終前連線就被關了。
var ErrClosedEarly = errors.New("連線在 RoundResult 之前關閉")

// Play 連上房間並打完一局：每收到一個 Frame 就問 botai 要不要開火。回傳時連線已關。
func (c *Client) Play(ctx context.Context, join *pb.JoinMatchResponse, opt Options) (*Stats, error) {
	ws, err := c.Dial(ctx, join)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ws.CloseNow() }()
	return PlayOn(ctx, ws, uint8(join.GetSeat()), opt)
}

// PlayOn 在已送出 Hello 的連線上打完一局。
func PlayOn(ctx context.Context, ws *websocket.Conn, seat uint8, opt Options) (*Stats, error) {
	if opt.PingEvery == 0 {
		opt.PingEvery = 2 * time.Second
	}
	st := &Stats{Seat: seat, Rejected: map[pb.RejectReason]int{}}
	mirror := NewMirror()
	mirror.View.Seat = seat
	bot := botai.New(seat, opt.Seed, opt.Bot)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	msgs := make(chan *pb.ServerMessage, 64)
	readErr := make(chan error, 1)
	// 讀取協程只有一個退出點：先回報原因、再關佇列。主迴圈看到佇列關了就讀原因，
	// 任何一條退出路徑漏了回報，主迴圈就會永遠等（lessons L-016）。
	go func() {
		var err error
		defer func() {
			readErr <- err
			close(msgs)
		}()
		for {
			var m *pb.ServerMessage
			if m, err = Read(ctx, ws); err != nil {
				return
			}
			select {
			case msgs <- m:
			case <-ctx.Done():
				err = ctx.Err()
				return
			}
		}
	}()
	ping := time.NewTicker(opt.PingEvery)
	defer ping.Stop()
	// 寫入失敗（多半是伺服器送完結算後已關線）之後不再送任何東西，只把下行讀完：
	// 這一局算不算正常結束，以讀到的 RoundResult 與關線碼為準（lessons L-007）。
	writable := true
	send := func(m *pb.ClientMessage) {
		if err := Send(ctx, ws, m); err != nil {
			writable = false
			ping.Stop()
		}
	}
	var lastFrame time.Time
	for {
		select {
		case <-ping.C:
			if writable {
				send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}})
			}
		case m, ok := <-msgs:
			if !ok {
				return st, finish(st, <-readErr)
			}
			switch p := m.GetPayload().(type) {
			case *pb.ServerMessage_Snapshot:
				st.Snapshots++
				mirror.ApplySnapshot(p.Snapshot)
				bot.SetSeq(mirror.View.LastClientSeq)
			case *pb.ServerMessage_Frame:
				st.Frames++
				now := time.Now() //nolint:forbidigo // 用戶端量測到達間隔
				if !lastFrame.IsZero() && view.Playing(mirror.View.Phase) {
					st.MaxGap = max(st.MaxGap, now.Sub(lastFrame))
				}
				lastFrame = now
				mirror.ApplyFrame(p.Frame)
				st.LastTick = mirror.View.Tick
				for _, e := range p.Frame.GetEvents() {
					if b := e.GetBulletFired(); b != nil && uint8(b.GetSeat()) == seat {
						st.Accepted++
					}
				}
				if mirror.started && writable {
					if f, ok := bot.Decide(&mirror.View); ok {
						st.Fired++
						send(&pb.ClientMessage{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{
							ClientSeq: f.ClientSeq, Angle: f.Angle, Bet: f.Bet,
						}}})
					}
				}
			case *pb.ServerMessage_FireRejected:
				st.Rejected[p.FireRejected.GetReason()]++
			case *pb.ServerMessage_RoundResult:
				st.Result = p.RoundResult
			}
			if opt.OnMessage != nil {
				opt.OnMessage(m, mirror)
			}
		}
	}
}

// finish 把讀取結束的原因轉成結果：拿到 RoundResult 且以 1000 關閉視為正常。
func finish(st *Stats, err error) error {
	st.CloseStatus = websocket.CloseStatus(err)
	if st.Result != nil && st.CloseStatus == websocket.StatusNormalClosure {
		return nil
	}
	if st.CloseStatus != -1 {
		return fmt.Errorf("%w：關線碼 %d", ErrClosedEarly, st.CloseStatus)
	}
	return err
}
