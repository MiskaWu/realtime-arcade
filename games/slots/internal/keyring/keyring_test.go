package keyring

import (
	"strings"
	"testing"
)

func TestRingAcceptsCurrentAndPrevious(t *testing.T) {
	cur, prev := strings.Repeat("c", MinBytes), strings.Repeat("p", MinBytes)
	r := New([]byte(cur), []byte(prev), nil)
	cases := []struct {
		in   string
		want bool
	}{
		{cur, true},
		{prev, true},
		{"", false},
		{cur[:MinBytes-1], false},
		{cur + "x", false},
		{strings.ToUpper(cur), false},
	}
	for _, c := range cases {
		if got := r.Match(c.in); got != c.want {
			t.Errorf("Match(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEmptyRingAcceptsNothing(t *testing.T) {
	var zero *Ring
	for _, r := range []*Ring{zero, New(), New(nil, []byte{})} {
		if !r.Empty() || r.Match("") || r.Match("anything") {
			t.Fatalf("空的一組應該什麼都不收")
		}
	}
}

func TestBearer(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"Bearer abc", "abc", true},
		{"bearer abc", "abc", true},
		{"Bearer ", "", false},
		{"Basic abc", "", false},
		{"", "", false},
		{"Bearerabc", "", false},
	}
	for _, c := range cases {
		got, ok := Bearer(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("Bearer(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
