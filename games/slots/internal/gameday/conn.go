package gameday

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// protocolVersion 是 Hello 帶的協定版本。
const protocolVersion = 1

// replyWait 是等一則回覆的上限（伺服器處理一個請求的上限是 2 秒，game-rules §16 的「確認中」是 3 秒）。
const replyWait = 10 * time.Second

// closeInvalid 是伺服器收到解不開的訊息時的關線碼（platform/wsconn 的 INVALID_REQUEST）。
const closeInvalid websocket.StatusCode = 4003

// 連線的錯誤：都會讓 bot 重連，不是對帳的差異。
var (
	errLogin    = errors.New("訪客登入失敗")
	errProtocol = errors.New("伺服器回的訊息不符協定")
	errConn     = errors.New("連線中斷")
)

// login 以新的訪客登入（POST /v1/auth/guest，application/x-protobuf），回 Hello 用的憑證。
func login(ctx context.Context, h *http.Client, base string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/auth/guest", bytes.NewReader(nil))
	if err != nil {
		return "", fmt.Errorf("登入請求: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	res, err := h.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errLogin, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if err != nil {
		return "", fmt.Errorf("%w: %w", errLogin, err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: HTTP %d", errLogin, res.StatusCode)
	}
	var out pb.GuestLoginResponse
	if err := proto.Unmarshal(b, &out); err != nil {
		return "", fmt.Errorf("%w: %w", errLogin, err)
	}
	if out.GetAccessToken() == "" {
		return "", fmt.Errorf("%w: 回應沒有憑證", errLogin)
	}
	return out.GetAccessToken(), nil
}

// dial 連 WebSocket（/v1/ws）。
func dial(ctx context.Context, h *http.Client, base string) (*websocket.Conn, error) {
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+"/v1/ws", &websocket.DialOptions{HTTPClient: h})
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: 連線: %w", errConn, err)
	}
	ws.SetReadLimit(wsconn.MaxServerMessage) // 紀錄頁 50 局可以超過函式庫預設的 32 KiB（lessons L-1600）
	return ws, nil
}

// write 送一則訊息；raw 不是 nil 時送原始位元組（惡意輸入）。
func write(ctx context.Context, ws *websocket.Conn, m *pb.ClientMessage, raw []byte) error {
	b := raw
	if b == nil {
		var err error
		if b, err = proto.Marshal(m); err != nil {
			return fmt.Errorf("編碼: %w", err)
		}
	}
	if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
		return fmt.Errorf("%w: 送出: %w", errConn, err)
	}
	return nil
}

// read 讀下一則回覆，跳過 Pong 以外的推播（VersionChanged：演練期間不換版本）與 Pong（want 為 false 時）。
// 讀不到回 errConn，附關線碼。
func read(ctx context.Context, ws *websocket.Conn, wantPong bool) (*pb.ServerMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, replyWait)
	defer cancel()
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return nil, &closedError{code: websocket.CloseStatus(err), err: err}
		}
		var m pb.ServerMessage
		if err := proto.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("%w: %w", errProtocol, err)
		}
		switch {
		case m.GetPong() != nil && !wantPong, m.GetVersionChanged() != nil:
			continue
		}
		return &m, nil
	}
}

// closedError 是讀取時連線已結束；code 是關線碼（沒有就是 -1）。
type closedError struct {
	code websocket.StatusCode
	err  error
}

func (e *closedError) Error() string {
	return fmt.Sprintf("%v（關線碼 %d）: %v", errConn, e.code, e.err)
}

func (e *closedError) Unwrap() []error { return []error{errConn, e.err} }
