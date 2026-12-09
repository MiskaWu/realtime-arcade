package gameday

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// logLine 是伺服器 JSON 日誌（slog.JSONHandler）裡這裡會讀的欄位。
type logLine struct {
	Level   string `json:"level"`
	Msg     string `json:"msg"`
	RoundID string `json:"round_id"`
	Bets    *int   `json:"bets"`
}

const (
	msgRoundEnded = "一局結束" // table/core.go：bets 是這一局收下的注數
	maxLogLine    = 1 << 20
)

// reconcileLog 用伺服器日誌的每局注數對 bot 的帳：bot 押過的每一局，伺服器記的注數要等於所有 bot 被接受的注數加總；
// 伺服器記了注、bot 卻一注都沒有的局算伺服器多出來的。日誌裡的錯誤（ERROR）照訊息分類計數，有就不算通過。
// 這是 arcadeops 的統計介面合併之前的做法：百家樂的帳本在伺服器記憶體裡，只有日誌與協定看得到。
func reconcileLog(r *Result, perRound map[string]int, open func() (io.ReadCloser, error)) error {
	f, err := open()
	if err != nil {
		return fmt.Errorf("開伺服器日誌: %w", err)
	}
	defer func() { _ = f.Close() }()
	server := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), maxLogLine)
	for sc.Scan() {
		var l logLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue // 不是 JSON 的行（例如啟動訊息）不讀
		}
		if l.Level == "ERROR" {
			r.Errors["server: "+l.Msg]++
		}
		if l.Msg == msgRoundEnded && l.RoundID != "" && l.Bets != nil {
			if _, dup := server[l.RoundID]; dup {
				r.Duplicates++
				r.Examples = append(r.Examples, Mismatch{Key: l.RoundID, What: "伺服器日誌裡同一局結束了兩次", BotV: 1, Server: 2})
			}
			server[l.RoundID] += *l.Bets
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("讀伺服器日誌: %w", err)
	}
	rounds := make([]string, 0, len(perRound))
	for id := range perRound {
		rounds = append(rounds, id)
	}
	slices.Sort(rounds)
	for _, id := range rounds {
		want := perRound[id]
		r.Rows++
		got, ok := server[id]
		switch {
		case !ok:
			r.MissingOnServer++
			r.Examples = append(r.Examples, Mismatch{Key: id, What: "bot 押過的局，伺服器日誌沒有結束紀錄", BotV: int64(want)})
		case got != want:
			r.Mismatched++
			r.Examples = append(r.Examples, Mismatch{Key: id, What: "這一局的注數：bot 加總和伺服器日誌不同", BotV: int64(want), Server: int64(got)})
		}
	}
	for id, n := range server {
		if _, ok := perRound[id]; !ok && n > 0 {
			r.MissingOnBot++
			r.Examples = append(r.Examples, Mismatch{Key: id, What: "伺服器記了注，bot 一注都沒有", Server: int64(n)})
		}
	}
	return nil
}
