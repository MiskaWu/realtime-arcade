// 營運後台（公開唯讀頁）。用法：backoffice -config /etc/backoffice/config.yaml
// 人工確認界線倒退之後清除標記：backoffice -config … -clear-regression <遊戲代號>
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

func main() {
	config := flag.String("config", "/etc/backoffice/config.yaml", "設定檔（YAML）")
	clearGame := flag.String("clear-regression", "", "清除這款遊戲的「界線倒退」標記後結束")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger, *config, *clearGame); err != nil {
		logger.ErrorContext(context.Background(), "營運後台結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

func run(logger *slog.Logger, config, clearGame string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := backoffice.Main(ctx, logger, config, clearGame); err != nil {
		return fmt.Errorf("營運後台: %w", err)
	}
	return nil
}
