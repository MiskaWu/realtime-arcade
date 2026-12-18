// GM 後台示範那一份的部署進入點（服務 gm-demo，網址 /gm-demo/；ADR-0007 第 4 題乙、B5，驗收 b-gm-demo-service）。
// 部署包每個服務編自己的 platform/<id>/cmd/server；程式是 GM 的（platform/gm/server），這裡只選「只跑示範」的跑法：
// MR_GM_MODE 只能沒設或 demo，給了正式帳號、稽核紀錄的資料夾、憑據或任何遊戲的埠就起不來。
//
//	MR_ADDR=127.0.0.1:18093 go run ./platform/gm-demo/cmd/server
//	然後開 http://127.0.0.1:18093/gm-demo/ ；API 是 http://127.0.0.1:18093/v1/info
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/MiskaWu/realtime-arcade/platform/gm/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := server.Run(server.Demo(), logger, os.LookupEnv); err != nil {
		logger.ErrorContext(context.Background(), "GM 示範結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}
