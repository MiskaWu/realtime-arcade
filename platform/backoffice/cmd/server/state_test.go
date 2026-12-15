package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 驗收 BR12：狀態檔放在 MR_STATE_DIR（部署單元給卷的掛載點），後台重啟後倒退標記還在。
// 預備站（正式模式）沒設就不啟動；示範模式與本機試跑沒設時用暫存資料夾，結束就刪。
func TestStateDir(t *testing.T) {
	vol := t.TempDir()
	dir, cleanup, err := stateDir(envOf(map[string]string{"MR_STAGE": "next", "MR_STATE_DIR": vol}))
	if err != nil || dir != vol {
		t.Fatalf("有 MR_STATE_DIR 時用它：得到 %q %v", dir, err)
	}
	cleanup()
	if _, err := os.Stat(vol); err != nil {
		t.Fatalf("部署給的卷不能在結束時被刪掉：%v", err)
	}

	if _, _, err := stateDir(envOf(map[string]string{"MR_STAGE": "next"})); !errors.Is(err, backoffice.ErrConfig) {
		t.Errorf("預備站沒設 MR_STATE_DIR 應該不啟動，得到 %v", err)
	}
	if _, _, err := stateDir(envOf(map[string]string{"MR_STAGE": "next", "MR_STATE_DIR": filepath.Join(vol, "沒有這個")})); !errors.Is(err, backoffice.ErrConfig) {
		t.Errorf("MR_STATE_DIR 指到不存在的資料夾應該不啟動，得到 %v", err)
	}

	for _, stage := range []string{"", "prod"} {
		dir, cleanup, err := stateDir(envOf(map[string]string{"MR_STAGE": stage}))
		if err != nil {
			t.Fatalf("MR_STAGE=%q 沒設 MR_STATE_DIR 時用暫存資料夾：%v", stage, err)
		}
		cleanup()
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("暫存資料夾結束時要刪掉：%v", err)
		}
	}
}

// 驗收 BR12：人工清除指令。部署時在容器裡跑 `/app/backoffice/server clear-regressed <遊戲>`，
// 和執行中的後台開同一個狀態檔：清掉之後執行中的後台下一次刷新就照常判斷（檔案是唯一的真相，見 boundary.go）。
func TestClearRegressedCommand(t *testing.T) {
	vol := t.TempDir()
	env := envOf(map[string]string{"MR_STATE_DIR": vol})
	running, err := backoffice.OpenTracker(filepath.Join(vol, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	if err = running.Observe("baccarat", 0, 2000); err != nil {
		t.Fatal(err)
	}
	if err = running.Observe("baccarat", running.Begin("baccarat"), 1000); err != nil {
		t.Fatal(err)
	}
	if err = running.Observe("slots", 0, 500); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err = command([]string{"clear-regressed", "baccarat"}, env, &out); err != nil {
		t.Fatalf("清除失敗：%v", err)
	}
	if !strings.Contains(out.String(), "已清除 baccarat") || !strings.Contains(out.String(), "早於") {
		t.Errorf("清除後要印出清了哪款與原來的原因，得到 %q", out.String())
	}
	if running.Regressed("baccarat") {
		t.Error("清除之後，執行中的後台仍標著倒退")
	}

	out.Reset()
	if err = command([]string{"clear-regressed", "slots"}, env, &out); err != nil || !strings.Contains(out.String(), "沒有界線倒退的標記") {
		t.Errorf("沒有標記的那款：不用清、照實說，得到 %q %v", out.String(), err)
	}

	// #240 資安快審的建議三：打錯代號時列出狀態檔裡有的代號，照著重打就好
	if err := command([]string{"clear-regressed", "bacarat"}, env, &out); !errors.Is(err, errUnknownGame) || !strings.Contains(err.Error(), "baccarat、slots") {
		t.Errorf("打錯代號時要列出狀態檔裡有的代號（baccarat、slots），得到 %v", err)
	}
	for name, args := range map[string][]string{
		"狀態檔裡沒有這款（打錯字）": {"clear-regressed", "bacarat"},
		"少了遊戲":   {"clear-regressed"},
		"不認得的指令": {"reset"},
	} {
		if err := command(args, env, &out); err == nil {
			t.Errorf("%s：應該失敗", name)
		}
	}
	if err := command([]string{"clear-regressed", "baccarat"}, envOf(nil), &out); !errors.Is(err, backoffice.ErrConfig) {
		t.Errorf("沒有 MR_STATE_DIR 時不知道要清哪個檔，應該失敗，得到 %v", err)
	}
}
