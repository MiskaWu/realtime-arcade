package gm_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 玩家帳戶的建構方式不讓玩家識別碼冒用系統帳戶：不合格式的識別碼拒絕；建出來的一定是 player/ 開頭、不是 sys/ 開頭。
func TestPlayerAccountCannotBeSystem(t *testing.T) {
	t.Parallel()
	for _, p := range []gm.PlayerID{"sys/gm-adjust", "sys/", "/sys/grant", "../sys/grant", "", "p 1", "p\n1", gm.PlayerID(strings.Repeat("p", 129))} {
		if a, err := gm.PlayerAccount(p); !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("PlayerAccount(%q) = %q, %v，要 ErrInvalid", p, a, err)
		}
	}
	for _, p := range []gm.PlayerID{"p1", "sys", "sys.gm-adjust", "SYS", "sys:x"} {
		a, err := gm.PlayerAccount(p)
		if err != nil || a.IsSystem() || a != gm.Account("player/"+string(p)) {
			t.Errorf("PlayerAccount(%q) = %q, %v，要 player/%s 而且不是系統帳戶", p, a, err, p)
		}
	}
	if !gm.AdjustAccount.IsSystem() {
		t.Errorf("GM 調整帳戶 %q 不是系統帳戶", gm.AdjustAccount)
	}
}

// 從帳戶讀回玩家：只有 PlayerAccount 建得出來的帳戶讀得回來，系統帳戶與格式不對的都不是玩家（遊戲帳本的轉接器用）。
func TestAccountPlayer(t *testing.T) {
	t.Parallel()
	for _, p := range []gm.PlayerID{"p1", "3f6c1e2a-8b4d-4c7e-9a1f-2d5b8e0c4a71", "sys"} {
		a, err := gm.PlayerAccount(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := a.Player(); !ok || got != p {
			t.Errorf("%q.Player() = %q, %v，要 %q", a, got, ok, p)
		}
	}
	for _, a := range []gm.Account{gm.AdjustAccount, "player/", "player/p 1", "player/a/b", "players/p1", "p1", ""} {
		if p, ok := a.Player(); ok {
			t.Errorf("%q.Player() = %q，不該是玩家", a, p)
		}
	}
}
