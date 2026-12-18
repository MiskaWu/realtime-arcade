package gm_test

import (
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Codes 列出所有寫進稽核紀錄的拒絕原因代碼：畫面靠它確認每個代碼都有名稱。新增一個拒絕原因時這裡先紅，提醒畫面補名稱。
func TestCodesListsEveryRefusal(t *testing.T) {
	t.Parallel()
	want := []gm.Code{
		"forbidden", "writes_disabled", "self_approval", "insufficient", "no_request", "not_pending", "expired",
		"balance_limit", "game_unavailable", "no_player", "game_cap", "demo_game", "demo_request", "not_adjustable", "not_applied",
	}
	got := gm.Codes()
	if !slices.Equal(got, want) {
		t.Fatalf("Codes() = %v，要 %v", got, want)
	}
	got[0] = "changed"
	if gm.Codes()[0] != "forbidden" {
		t.Fatal("改了 Codes 的回傳值，對照表跟著變了")
	}
}
