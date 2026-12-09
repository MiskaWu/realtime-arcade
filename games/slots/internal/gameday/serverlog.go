package gameday

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

const maxLogLine = 1 << 20

// countServerErrors 讀伺服器的 JSON 日誌（slog.JSONHandler），錯誤行（ERROR）照訊息分類算進 bot 錯誤，有就不算通過。
// 老虎機的伺服器每局不寫日誌（帳本在記憶體、對外只有協定），所以帳只從協定對；日誌只用來抓伺服器自己記下的失敗。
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
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue // 不是 JSON 的行不讀
		}
		if l.Level == "ERROR" {
			r.Errors["server: "+l.Msg]++
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("讀伺服器日誌: %w", err)
	}
	return nil
}
