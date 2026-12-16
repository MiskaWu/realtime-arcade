package gm_test

import (
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 編號會拼進往遊戲的路徑（局號）與日誌；url.PathEscape 不跳脫點，「.」與「..」會被當成這一層與上一層
// （lessons L-1315）。
func TestValidID(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		id string
		ok bool
	}{
		{"p-1024", true},
		{"AZaz09._:-", true},
		{"a.b", true},
		{"...", true},
		{".a", true},
		{strings.Repeat("a", 128), true},
		{"", false},
		{strings.Repeat("a", 129), false},
		{"a/b", false},
		{"a b", false},
		{"小明", false},
		{".", false},
		{"..", false},
	} {
		if got := gm.ValidID(c.id); got != c.ok {
			t.Errorf("ValidID(%q) = %v，要 %v", c.id, got, c.ok)
		}
	}
}
