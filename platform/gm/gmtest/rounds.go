package gmtest

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// RunRounds 跑局紀錄的契約（各款遊戲實作 gm.Rounds 時跑同一套）：新的在前、欄位原樣、最多 limit 筆、
// limit 不合回 ErrInvalid、只回這位玩家的局、沒玩過回空的、拿出來的是副本。
// newRounds 回一份局紀錄，裡面照結算的順序有 played 的這些局。
func RunRounds(t *testing.T, newRounds func(t *testing.T, played map[gm.PlayerID][]gm.Round) gm.Rounds) {
	t.Helper()
	t.Run("新的在前，欄位原樣，只有這位玩家的局", func(t *testing.T) {
		p, q := rounds("p", 5), rounds("q", 2)
		r := newRounds(t, map[gm.PlayerID][]gm.Round{"p": p, "q": q})
		got := recent(t, r, "p", gm.MaxRounds)
		want := slices.Clone(p)
		slices.Reverse(want)
		if !sameRounds(got, want) {
			t.Fatalf("Recent(p) = %+v，要 %+v", got, want)
		}
	})
	t.Run("最多 limit 筆，取最新的", func(t *testing.T) {
		p := rounds("p", gm.MaxRounds+10)
		r := newRounds(t, map[gm.PlayerID][]gm.Round{"p": p})
		for _, limit := range []int{1, 3, gm.MaxRounds} {
			got := recent(t, r, "p", limit)
			want := slices.Clone(p[len(p)-limit:])
			slices.Reverse(want)
			if !sameRounds(got, want) {
				t.Errorf("Recent(p, %d) 有 %d 局，第一局 %+v；要最新的 %d 局", limit, len(got), first(got), limit)
			}
		}
	})
	t.Run("limit 不合回 ErrInvalid", func(t *testing.T) {
		r := newRounds(t, map[gm.PlayerID][]gm.Round{"p": rounds("p", 3)})
		for _, limit := range []int{0, -1, gm.MaxRounds + 1} {
			if _, err := r.Recent(t.Context(), "p", limit); !errors.Is(err, gm.ErrInvalid) {
				t.Errorf("Recent(p, %d) = %v，要 ErrInvalid", limit, err)
			}
		}
	})
	t.Run("沒玩過的玩家是空的", func(t *testing.T) {
		r := newRounds(t, map[gm.PlayerID][]gm.Round{"p": rounds("p", 3)})
		if got := recent(t, r, "nobody", gm.MaxRounds); len(got) != 0 {
			t.Fatalf("沒玩過的玩家 %+v，要空的", got)
		}
	})
	t.Run("拿出來的是副本", func(t *testing.T) {
		r := newRounds(t, map[gm.PlayerID][]gm.Round{"p": rounds("p", 3)})
		got := recent(t, r, "p", gm.MaxRounds)
		if len(got) != 3 {
			t.Fatalf("Recent(p) 有 %d 局，要 3 局", len(got))
		}
		got[0].Win, got[0].Verify = 999, "/改過"
		if again := recent(t, r, "p", gm.MaxRounds); len(again) != 3 || !reflect.DeepEqual(again[0], rounds("p", 3)[2]) {
			t.Fatalf("改了拿出來的局，存著的也變了：%+v", again[0])
		}
	})
}

// rounds 是玩家 p 照結算順序的 n 局。
func rounds(p gm.PlayerID, n int) []gm.Round {
	base := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	out := make([]gm.Round, n)
	for i := range out {
		out[i] = gm.Round{
			ID: fmt.Sprintf("%s-r%d", p, i), At: base.Add(time.Duration(i) * time.Minute), Version: "v1",
			Bet: 10, Win: int64(i%3) * 10, Balance: 1000 + int64(i), Verify: fmt.Sprintf("/verify/%s-r%d", p, i),
		}
	}
	return out
}

func recent(t *testing.T, r gm.Rounds, p gm.PlayerID, limit int) []gm.Round {
	t.Helper()
	got, err := r.Recent(t.Context(), p, limit)
	if err != nil {
		t.Fatalf("Recent(%s, %d)：%v", p, limit, err)
	}
	return got
}

func sameRounds(a, b []gm.Round) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}

func first(rs []gm.Round) any {
	if len(rs) == 0 {
		return nil
	}
	return rs[0]
}
