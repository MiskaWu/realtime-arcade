// Package token 簽發與驗證 HS256 JWT（protocol.md §4）。只實作本專案需要的最小子集：固定 header、HS256、exp 檢查。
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

// Issuer 是 iss 欄位。
const Issuer = "memoryrush"

// 效期。
const (
	AccessTTL = 24 * time.Hour
	RoomTTL   = 180 * time.Second
)

// 驗證失敗。
var (
	ErrMalformed = errors.New("token 格式錯誤")
	ErrSignature = errors.New("token 簽章不符")
	ErrExpired   = errors.New("token 已過期")
	ErrKind      = errors.New("token 種類不符")
)

// Claims 是兩種 token 的聯集；Kind 區分 access 與 room。
type Claims struct {
	Kind  string `json:"knd"`
	Sub   string `json:"sub"`
	Name  string `json:"name,omitempty"`
	Room  string `json:"room,omitempty"`
	Match string `json:"match,omitempty"`
	Seat  uint32 `json:"seat"`
	Iss   string `json:"iss"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

// Kind 值。
const (
	KindAccess = "access"
	KindRoom   = "room"
)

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

// Verify 驗證簽章、iss、exp 與種類。
func (s *Signer) Verify(tok, kind string, now time.Time) (Claims, error) {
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
	if c.Iss != Issuer {
		return Claims{}, ErrMalformed
	}
	if c.Kind != kind {
		return Claims{}, ErrKind
	}
	if now.Unix() >= c.Exp {
		return Claims{}, ErrExpired
	}
	return c, nil
}
