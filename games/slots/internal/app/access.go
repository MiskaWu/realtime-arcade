package app

import (
	"fmt"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/session"
)

// tokenIssuer 是登入憑證的簽發者（platform/session）：各款遊戲可能共用同一把密鑰，靠它分開，別款簽的憑證在這裡驗不過。
const tokenIssuer = "slots"

// access 把 platform/session 接到 api（簽）與 wsconn（驗）各自定義的小介面：只處理用途是 access 的登入憑證。
type access struct{ s *session.Signer }

func newAccess(key []byte) (access, error) {
	s, err := session.New(tokenIssuer, key)
	if err != nil {
		return access{}, fmt.Errorf("建立登入憑證的簽發器: %w", err)
	}
	return access{s}, nil
}

// Sign 替玩家簽發登入憑證，回傳憑證與它的到期時間（就是憑證裡的 exp）。
func (a access) Sign(player string, now time.Time) (string, time.Time, error) {
	c := session.Claims{Kind: session.KindAccess, Sub: player}
	tok, err := a.s.Sign(&c, now, session.AccessTTL)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("簽發登入憑證: %w", err)
	}
	return tok, time.Unix(c.Exp, 0), nil
}

// Verify 驗證登入憑證（格式、簽章、簽發者、用途、到期），回傳玩家 id。
func (a access) Verify(tok string, now time.Time) (string, error) {
	var c session.Claims
	if err := a.s.Verify(tok, session.KindAccess, now, &c); err != nil {
		return "", fmt.Errorf("驗證登入憑證: %w", err)
	}
	return c.Sub, nil
}
