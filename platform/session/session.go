// Package session 是訪客登入的共用部分：簽發與驗證登入 token，以及訪客顯示名稱的整理規則。
//
// token 是 HS256 JWT 的最小子集：固定 header、HS256，檢查簽章、簽發者（iss）、玩家（sub）、用途（knd）與到期（exp）。
// 平台管 Claims 裡的欄位；遊戲要多帶欄位時（例如搶記憶體的房間 token 帶 room、match、seat），
// 定義一個嵌入 Claims 的 struct，把它的指標交給 Sign 與 Verify。遊戲的欄位不得用平台的 JSON 名稱。
//
// 登入的 HTTP 路由、請求與回應的格式、玩家存檔都屬於各遊戲的協定，不在這裡。
package session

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

// MinKeyBytes 是簽章密鑰的最短長度（HS256 的密鑰不短於雜湊輸出，RFC 7518 §3.2）。
const MinKeyBytes = 32

// KindAccess 是登入 token 的用途；AccessTTL 是它的效期。
const (
	KindAccess = "access"
	AccessTTL  = 24 * time.Hour
)

// 錯誤。驗證失敗的四種給呼叫端決定回應；ErrConfig 與 ErrClaims 是呼叫端自己的錯。
var (
	ErrMalformed = errors.New("token 格式錯誤")
	ErrSignature = errors.New("token 簽章不符")
	ErrExpired   = errors.New("token 已過期")
	ErrKind      = errors.New("token 用途不符")
	ErrConfig    = errors.New("session 設定錯誤")
	ErrClaims    = errors.New("token 內容不能簽")
)

// Claims 是平台管的欄位。Iss、Iat、Exp 由 Sign 填入。
type Claims struct {
	Kind string `json:"knd"`
	Sub  string `json:"sub"` // 玩家 id
	Name string `json:"name,omitempty"`
	Iss  string `json:"iss"`
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
}

// Token 是能簽進 token 的內容：*Claims，或嵌入 Claims 的遊戲型別的指標。
type Token interface{ claims() *Claims }

func (c *Claims) claims() *Claims { return c }

var header = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// Signer 以一把密鑰與一個簽發者簽發、驗證 token。各款遊戲可以共用密鑰，靠簽發者分開：別款簽的 token 驗不過。
type Signer struct {
	key    []byte
	issuer string
}

// New 建立簽發器。issuer 通常是遊戲 id；key 至少 MinKeyBytes 位元組，會複製一份。
func New(issuer string, key []byte) (*Signer, error) {
	if issuer == "" || len(key) < MinKeyBytes {
		return nil, fmt.Errorf("issuer 不得為空、密鑰至少 %d 位元組: %w", MinKeyBytes, ErrConfig)
	}
	return &Signer{key: append([]byte(nil), key...), issuer: issuer}, nil
}

// Sign 簽發 token，並把 Iss、Iat、Exp 填回 t；now 由呼叫端注入。Sub 與 Kind 不得為空、ttl 要是正數。
func (s *Signer) Sign(t Token, now time.Time, ttl time.Duration) (string, error) {
	c := t.claims()
	if c.Sub == "" || c.Kind == "" || ttl <= 0 {
		return "", fmt.Errorf("sub 與 knd 不得為空、效期要是正數: %w", ErrClaims)
	}
	c.Iss, c.Iat, c.Exp = s.issuer, now.Unix(), now.Add(ttl).Unix()
	body, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}
	// 遊戲的欄位若用了平台的 JSON 名稱，簽出去的會是遊戲的值；讀回比對，擋下這種型別。
	var back Claims
	if err := json.Unmarshal(body, &back); err != nil || back != *c {
		return "", fmt.Errorf("遊戲欄位蓋到平台欄位: %w", ErrClaims)
	}
	payload := header + "." + base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + s.mac(payload), nil
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Verify 驗證簽章、簽發者、玩家、用途與到期，通過後內容寫進 into。
// 檢查順序是格式、簽章、內容、用途、到期；失敗時 into 的平台欄位清空，遊戲欄位的內容不保證。
func (s *Signer) Verify(tok, kind string, now time.Time, into Token) error {
	c := into.claims()
	*c = Claims{}
	err := s.verify(tok, kind, now, into)
	if err != nil {
		*c = Claims{}
	}
	return err
}

func (s *Signer) verify(tok, kind string, now time.Time, into Token) error {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != header {
		return ErrMalformed
	}
	if !hmac.Equal([]byte(s.mac(parts[0]+"."+parts[1])), []byte(parts[2])) {
		return ErrSignature
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ErrMalformed
	}
	if err := json.Unmarshal(body, into); err != nil {
		return ErrMalformed
	}
	c := into.claims()
	if c.Iss != s.issuer || c.Sub == "" {
		return ErrMalformed
	}
	if kind == "" || c.Kind != kind {
		return ErrKind
	}
	if now.Unix() >= c.Exp {
		return ErrExpired
	}
	return nil
}
