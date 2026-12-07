package token

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	t.Parallel()
	s := New([]byte(strings.Repeat("k", 32)))
	now := time.Unix(1_800_000_000, 0)
	tok, err := s.Sign(Claims{Kind: KindRoom, Sub: "p1", Room: "r1", Match: "m1", Seat: 2}, now, RoomTTL)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Verify(tok, KindRoom, now.Add(time.Minute))
	if err != nil || c.Sub != "p1" || c.Seat != 2 || c.Room != "r1" {
		t.Fatalf("Verify = %+v, %v", c, err)
	}
	cases := []struct {
		name string
		tok  string
		kind string
		at   time.Time
		want error
	}{
		{"過期", tok, KindRoom, now.Add(RoomTTL), ErrExpired},
		{"種類不符", tok, KindAccess, now, ErrKind},
		{"竄改內容", tok[:len(tok)-50] + "x" + tok[len(tok)-49:], KindRoom, now, ErrSignature},
		{"別把密鑰的 token", mustSign(t, New([]byte(strings.Repeat("z", 32))), now), KindRoom, now, ErrSignature},
		{"格式錯誤", "abc", KindRoom, now, ErrMalformed},
	}
	for _, c := range cases {
		if _, err := s.Verify(c.tok, c.kind, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s：err = %v, want %v", c.name, err, c.want)
		}
	}
}

func mustSign(t *testing.T, s *Signer, now time.Time) string {
	t.Helper()
	tok, err := s.Sign(Claims{Kind: KindRoom, Sub: "x"}, now, RoomTTL)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}
