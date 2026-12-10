// Command server 是遊戲伺服器：讀設定、開兩個 listener、收到 SIGTERM／SIGINT 後優雅關機（backend.md §8）。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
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
	a, err := app.New(ctx, cfg, logger, clock.Real{}, build())
	if err != nil {
		return fmt.Errorf("assemble: %w", err)
	}
	var lc net.ListenConfig
	pub, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen public: %w", err)
	}
	adm, err := lc.Listen(ctx, "tcp", cfg.AdminAddr)
	if err != nil {
		_ = pub.Close()
		return fmt.Errorf("listen admin: %w", err)
	}
	var stats net.Listener
	if cfg.StatsAddr != "" {
		if stats, err = lc.Listen(ctx, "tcp", cfg.StatsAddr); err != nil {
			_, _ = pub.Close(), adm.Close()
			return fmt.Errorf("listen stats: %w", err)
		}
	}
	if err := a.Serve(ctx, pub, adm, stats); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// build 是 git 版本（vcs.revision 前 12 碼，有未提交變更時加 -dirty）；寫進 Welcome.server_build 與重播檔。
func build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	var rev, dirty string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if rev == "" {
		return "dev"
	}
	return rev + dirty
}
