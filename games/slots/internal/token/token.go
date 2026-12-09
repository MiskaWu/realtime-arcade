// Package token 簽發與驗證訪客的 HS256 JWT。只實作需要的最小子集：固定 header、HS256、iss 與 exp 檢查。
// 待遷移：從 games/memory-rush/internal/token 複製並只留 access 一種，platform/session 交付後改用它。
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

// Issuer 是 iss 欄位。和別款遊戲共用密鑰時，靠它擋下別款簽的 token。
const Issuer = "slots"

// TTL 是效期。
const TTL = 24 * time.Hour

// 驗證失敗。
var (
	ErrMalformed = errors.New("token 格式錯誤")
	ErrSignature = errors.New("token 簽章不符")
	ErrExpired   = errors.New("token 已過期")
)

type claims struct {
	Sub string `json:"sub"`
	Iss string `json:"iss"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

var header = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// Signer 以固定密鑰簽發與驗證。
type Signer struct{ key []byte }

// New 建立簽發器。
func New(key []byte) *Signer { return &Signer{key: key} }

// Sign 替玩家簽發 token，回傳 token 與到期時間；now 由呼叫端注入。
func (s *Signer) Sign(player string, now time.Time) (string, time.Time, error) {
	exp := now.Add(TTL)
	body, err := json.Marshal(claims{Sub: player, Iss: Issuer, Iat: now.Unix(), Exp: exp.Unix()})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal claims: %w", err)
	}
	payload := header + "." + base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + s.mac(payload), exp, nil
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Verify 驗證簽章、iss 與 exp，回傳玩家 id。
func (s *Signer) Verify(tok string, now time.Time) (string, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != header {
		return "", ErrMalformed
	}
	if !hmac.Equal([]byte(s.mac(parts[0]+"."+parts[1])), []byte(parts[2])) {
		return "", ErrSignature
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrMalformed
	}
	var c claims
	if err := json.Unmarshal(body, &c); err != nil || c.Iss != Issuer || c.Sub == "" {
		return "", ErrMalformed
	}
	if now.Unix() >= c.Exp {
		return "", ErrExpired
	}
	return c.Sub, nil
}
