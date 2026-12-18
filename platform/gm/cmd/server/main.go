// GM 後台的部署進入點（部署包編的是 platform/<id>/cmd/server）：程式都在 platform/gm/server，這裡只決定結束碼。
//
//	MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
//	然後開 http://127.0.0.1:18091/gm/ ；API 是 http://127.0.0.1:18091/v1/info
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/MiskaWu/realtime-arcade/platform/gm/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := server.Run(server.GM(), logger, os.LookupEnv); err != nil {
		logger.ErrorContext(context.Background(), "GM 後台結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}
