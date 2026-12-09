// Package token 簽發與驗證訪客登入的 HS256 JWT。只實作需要的最小子集：固定 header、HS256、iss 與 exp 檢查。
//
// 待遷移：platform/session 還不存在，本檔從搶記憶體的 internal/token 複製（遊戲之間不得 import，憲法第 13 條）。
package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Issuer 是 iss 欄位。各款遊戲可能共用同一把密鑰，靠它分開：別款簽的 token 在這裡驗不過。
const Issuer = "baccarat"

// AccessTTL 是登入的效期。
const AccessTTL = 24 * time.Hour

// 驗證失敗。
var (
	ErrMalformed = errors.New("token 格式錯誤")
	ErrSignature = errors.New("token 簽章不符")
	ErrExpired   = errors.New("token 已過期")
)

// Claims 是登入 token 的內容。
type Claims struct {
	Sub  string `json:"sub"` // 玩家 id
	Name string `json:"name,omitempty"`
	Iss  string `json:"iss"`
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
}

var header = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// Signer 以固定密鑰簽發與驗證。
type Signer struct{ key []byte }

// New 建立簽發器。
func New(key []byte) *Signer { return &Signer{key: key} }

// Sign 簽發 token；now 由呼叫端注入。
func (s *Signer) Sign(c Claims, now time.Time, ttl time.Duration) (string, error) {
	c.Iss = Issuer
	c.Iat = now.Unix()
	c.Exp = now.Add(ttl).Unix()
	body, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}
	payload := header + "." + base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + s.mac(payload), nil
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Verify 驗證簽章、iss 與 exp。
func (s *Signer) Verify(tok string, now time.Time) (Claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != header {
		return Claims{}, ErrMalformed
	}
	if !hmac.Equal([]byte(s.mac(parts[0]+"."+parts[1])), []byte(parts[2])) {
		return Claims{}, ErrSignature
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrMalformed
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil {
		return Claims{}, ErrMalformed
	}
	if c.Iss != Issuer || c.Sub == "" {
		return Claims{}, ErrMalformed
	}
	if now.Unix() >= c.Exp {
		return Claims{}, ErrExpired
	}
	return c, nil
}
