// 營運後台的部署進入點（部署包編的是 platform/<id>/cmd/server）。各遊戲的統計端點接上之前，資料是示範資料
// （platform/backoffice/demo），頁首標「示範資料」。網址前綴 /backoffice/：edge 剝掉前綴再轉進來，這裡補回去。
// 監聽位址讀 MR_ADDR；健康檢查是根路徑的 /readyz、/healthz。
//
//	MR_ADDR=127.0.0.1:18090 go run ./platform/backoffice/cmd/server
//	然後開 http://127.0.0.1:18090/backoffice/
package main

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/demo"
)

const base = "/backoffice/"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger, listenAddr(os.Getenv)); err != nil {
		logger.ErrorContext(context.Background(), "營運後台結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

// listenAddr 讀 MR_ADDR；沒設時只聽本機。
func listenAddr(getenv func(string) string) string {
	return cmp.Or(getenv("MR_ADDR"), "127.0.0.1:8080")
}

func run(logger *slog.Logger, listen string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	games, clients := demo.Setup(backoffice.RealNow())
	dir, err := os.MkdirTemp("", "backoffice-")
	if err != nil {
		return fmt.Errorf("暫存資料夾: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tracker, err := backoffice.OpenTracker(filepath.Join(dir, "state.json"))
	if err != nil {
		return fmt.Errorf("狀態檔: %w", err)
	}
	srv, err := backoffice.NewServer(base, backoffice.RateConfig{PerMinute: 600, Burst: 100}, 0, backoffice.RealNow)
	if err != nil {
		return fmt.Errorf("公開頁: %w", err)
	}
	srv.Logger = logger
	ref := backoffice.NewRefresher(games, clients, tracker)
	ref.Logger = logger
	if err := backoffice.Run(ctx, logger, listen, backoffice.EdgeHandler(base, srv), srv, ref, 30*time.Second, backoffice.RealNow); err != nil {
		return fmt.Errorf("營運後台: %w", err)
	}
	return nil
}
