package room

import (
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/session"
)

// 房間 token（protocol.md §4）：配對成功時簽發，只經由 Hello 送回來。
const (
	TokenKind = "room"
	TokenTTL  = 180 * time.Second
)

// TokenClaims 是房間 token 的內容：平台的欄位之外，帶玩家被分到的房間、局與座位。
type TokenClaims struct {
	session.Claims
	Room  string `json:"room,omitempty"`
	Match string `json:"match,omitempty"`
	Seat  uint32 `json:"seat"`
}
