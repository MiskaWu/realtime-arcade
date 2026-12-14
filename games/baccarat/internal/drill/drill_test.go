package drill

import (
	"errors"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
)

// 驗收 D1：演練登入簽出的玩家編號帶演練身分，取得回來；同一次演練、同一族群的兩個 bot 是不同玩家。
func TestNewPlayerRoundTrips(t *testing.T) {
	t.Parallel()
	p, err := NewPlayer("d1", "cohort-a")
	if err != nil {
		t.Fatal(err)
	}
	if got := Of(p); got != (Tags{Bot: true, Drill: "d1", Cohort: "cohort-a"}) {
		t.Fatalf("Of(%q) = %+v", p, got)
	}
	q, err := NewPlayer("d1", "cohort-a")
	if err != nil || q == p {
		t.Fatalf("同一次演練、同一族群的兩個 bot 要是不同的玩家：%q %q %v", p, q, err)
	}
}

func TestNewPlayerRejectsBadIDs(t *testing.T) {
	t.Parallel()
	for _, c := range [][2]string{{"", "a"}, {"d1", ""}, {"D1", "a"}, {"d.1", "a"}, {"d1", "a b"}, {strings.Repeat("a", 41), "a"}} {
		if _, err := NewPlayer(c[0], c[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("NewPlayer(%q, %q) 應該被拒，得 %v", c[0], c[1], err)
		}
	}
}

// 驗收 D2：訪客的玩家編號、別的字串，一律是真人：拿不到 bot 身分（SPEC §3）。
func TestGuestsAreHuman(t *testing.T) {
	t.Parallel()
	for _, p := range []string{ids.UUID(), "", "bot.", "bot.d1.a", "bot.d1.a.", "bot.D1.a.x", "bot.d1.a.x.y", "xbot.d1.a.x"} {
		if got := Of(p); got != (Tags{}) {
			t.Errorf("Of(%q) = %+v，應該是真人", p, got)
		}
	}
}
