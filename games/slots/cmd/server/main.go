// Command server 是老虎機的伺服器：讀設定、開 listener、收到 SIGTERM／SIGINT 後優雅關機。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.ErrorContext(context.Background(), "伺服器結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	a, err := app.New(cfg, logger, clock.Real{})
	if err != nil {
		return fmt.Errorf("assemble: %w", err)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	var stats net.Listener
	if cfg.StatsAddr != "" {
		if stats, err = lc.Listen(ctx, "tcp", cfg.StatsAddr); err != nil {
			_ = ln.Close()
			return fmt.Errorf("listen stats: %w", err)
		}
	}
	if err := a.Serve(ctx, ln, stats); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
