package token

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	t.Parallel()
	s, now := New([]byte(strings.Repeat("k", 32))), time.Unix(1_800_000_000, 0)
	sign := func(s *Signer, c Claims) string {
		tok, err := s.Sign(c, now, AccessTTL)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	tok := sign(s, Claims{Sub: "p1", Name: "阿明"})
	if c, err := s.Verify(tok, now.Add(time.Hour)); err != nil || c.Sub != "p1" || c.Name != "阿明" {
		t.Fatalf("Verify = %+v, %v", c, err)
	}

	// 把內容換成別人的 id，簽章照舊。
	parts := strings.Split(tok, ".")
	forged, err := json.Marshal(Claims{Sub: "p2", Iss: Issuer, Exp: now.Add(AccessTTL).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	swapped := parts[0] + "." + base64.RawURLEncoding.EncodeToString(forged) + "." + parts[2]
	// 各款遊戲可能共用同一把密鑰：簽章對，但發行者是別款。
	other := s.signRaw(t, Claims{Sub: "p1", Iss: "memoryrush", Exp: now.Add(AccessTTL).Unix()})

	for _, c := range []struct {
		name string
		tok  string
		at   time.Time
		want error
	}{
		{"過期", tok, now.Add(AccessTTL), ErrExpired},
		{"換掉內容", swapped, now, ErrSignature},
		{"別把密鑰", sign(New([]byte(strings.Repeat("z", 32))), Claims{Sub: "p1"}), now, ErrSignature},
		{"別款遊戲的 token", other, now, ErrMalformed},
		{"沒有玩家 id", sign(s, Claims{}), now, ErrMalformed},
		{"格式錯誤", "abc", now, ErrMalformed},
		{"空字串", "", now, ErrMalformed},
	} {
		if _, err := s.Verify(c.tok, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s：err = %v, want %v", c.name, err, c.want)
		}
	}
}

// signRaw 簽一份照原樣的內容（Sign 會覆寫發行者與效期）。
func (s *Signer) signRaw(t *testing.T, c Claims) string {
	t.Helper()
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	payload := header + "." + base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + s.mac(payload)
}
