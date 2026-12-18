package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// stateFile 是狀態檔在 MR_STATE_DIR 裡的檔名（界線追蹤：每款收到過的最大界線與倒退標記）。
const stateFile = "state.json"

// errUsage 是指令列寫錯；errUnknownGame 是狀態檔裡沒有那款（多半是代號打錯）。
var (
	errUsage       = errors.New("用法：server（啟動服務）或 server clear-regressed <遊戲代號>")
	errUnknownGame = errors.New("狀態檔裡沒有這款（遊戲代號打錯了？）")
)

// stateDir 決定狀態檔放哪（驗收 BR12）：MR_STATE_DIR 是部署單元給卷的掛載點，後台重啟、換位子都還在；
// 有 MR_STAGE 的（預備站與正式站，正式模式）一定要有，沒設就不啟動，免得倒退標記一重啟就消失。
// 示範模式（沒設 MR_STAGE，本機看畫面）用暫存資料夾，cleanup 結束時刪掉（示範資料沒有要長期記住的界線）。
func stateDir(getenv func(string) string) (dir string, cleanup func(), err error) {
	if dir = getenv("MR_STATE_DIR"); dir != "" {
		st, serr := os.Stat(dir)
		if serr != nil || !st.IsDir() {
			return "", nil, fmt.Errorf("%w: MR_STATE_DIR %q 不是存在的資料夾", backoffice.ErrConfig, dir)
		}
		return dir, func() {}, nil
	}
	if stage := getenv("MR_STAGE"); stage != "" {
		return "", nil, fmt.Errorf("%w: MR_STAGE=%s 要有 MR_STATE_DIR（狀態檔的卷），倒退標記才不會一重啟就消失", backoffice.ErrConfig, stage)
	}
	dir, err = os.MkdirTemp("", "backoffice-")
	if err != nil {
		return "", nil, fmt.Errorf("暫存資料夾: %w", err)
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

// command 是進入點的子指令。clear-regressed：人工確認後清除一款的「界線倒退」標記（驗收 BR12）。
// 部署時在任一個位子的容器裡執行；它和執行中的後台開同一個狀態檔，下一次刷新（30 秒內）就照常判斷那款能不能公開。
func command(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 2 || args[0] != "clear-regressed" {
		return errUsage
	}
	game := args[1]
	dir := getenv("MR_STATE_DIR")
	if dir == "" {
		return fmt.Errorf("%w: 沒有 MR_STATE_DIR，不知道要清哪個狀態檔", backoffice.ErrConfig)
	}
	tr, err := backoffice.OpenTracker(filepath.Join(dir, stateFile))
	if err != nil {
		return fmt.Errorf("開狀態檔: %w", err)
	}
	known, regressed, detail := tr.Detail(game)
	switch {
	case !known:
		ids := strings.Join(tr.Games(), "、")
		if ids == "" {
			ids = "（還沒有任何一款）"
		}
		return fmt.Errorf("%w: %q；狀態檔裡有：%s", errUnknownGame, game, ids)
	case !regressed:
		return say(out, "%s 沒有界線倒退的標記，不用清。\n", game)
	}
	if err = tr.Clear(game); err != nil {
		return fmt.Errorf("清除 %s: %w", game, err)
	}
	return say(out, "已清除 %s 的界線倒退標記（原因：%s）。後台下一次刷新（30 秒內）照常判斷是否公開。\n", game, detail)
}

func say(out io.Writer, format string, a ...any) error {
	if _, err := fmt.Fprintf(out, format, a...); err != nil {
		return fmt.Errorf("輸出: %w", err)
	}
	return nil
}
