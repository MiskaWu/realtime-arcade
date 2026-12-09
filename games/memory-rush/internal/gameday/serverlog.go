package gameday

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

const maxLogLine = 1 << 20

// countServerErrors 讀伺服器的 JSON 日誌（slog.JSONHandler），把錯誤（ERROR）照訊息分類記進 Errors。
// 帳已經和資料庫逐筆對過；這裡抓的是對帳看不到的失敗，例如落庫重試、房間崩潰。
func countServerErrors(r *Result, open func() (io.ReadCloser, error)) error {
	f, err := open()
	if err != nil {
		return fmt.Errorf("開伺服器日誌: %w", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), maxLogLine)
	for sc.Scan() {
		var l struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		}
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Level == "ERROR" {
			r.Errors["server: "+l.Msg]++
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("讀伺服器日誌: %w", err)
	}
	return nil
}
