package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	s := New([]byte("k"))
	tok, exp, err := s.Sign("p1", now)
	if err != nil || !exp.Equal(now.Add(TTL)) {
		t.Fatal(exp, err)
	}
	if got, err := s.Verify(tok, exp.Add(-time.Second)); got != "p1" || err != nil {
		t.Fatalf("Verify = %q, %v", got, err)
	}
	forge := func(h, body string) string {
		p := base64.RawURLEncoding.EncodeToString([]byte(h)) + "." + base64.RawURLEncoding.EncodeToString([]byte(body))
		m := hmac.New(sha256.New, []byte("k"))
		m.Write([]byte(p))
		return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	}
	parts := strings.Split(tok, ".")
	const hs = `{"alg":"HS256","typ":"JWT"}`
	for name, c := range map[string]struct {
		tok  string
		at   time.Time
		want error
	}{
		"到期":          {tok, exp, ErrExpired},
		"別的密鑰":        {func() string { x, _, _ := New([]byte("other")).Sign("p1", now); return x }(), now, ErrSignature},
		"改了內容":        {parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"p2","iss":"slots","exp":9999999999}`)) + "." + parts[2], now, ErrSignature},
		"alg none":    {forge(`{"alg":"none","typ":"JWT"}`, `{"sub":"p2","iss":"slots","exp":9999999999}`), now, ErrMalformed},
		"別款遊戲簽的":      {forge(hs, `{"sub":"p1","iss":"memoryrush","exp":9999999999}`), now, ErrMalformed},
		"沒有玩家":        {forge(hs, `{"iss":"slots","exp":9999999999}`), now, ErrMalformed},
		"空字串":         {"", now, ErrMalformed},
		"內容不是 base64": {parts[0] + ".!." + parts[2], now, ErrSignature},
	} {
		if got, err := s.Verify(c.tok, c.at); !errors.Is(err, c.want) || got != "" {
			t.Errorf("%s：%q, %v，要 %v", name, got, err, c.want)
		}
	}
}
