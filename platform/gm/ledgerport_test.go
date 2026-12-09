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
