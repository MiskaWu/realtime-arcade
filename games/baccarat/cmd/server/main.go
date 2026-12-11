// Command server 是百家樂伺服器：讀設定、開公開埠與管理埠、收到 SIGTERM／SIGINT 後打完這一局再關。
package main

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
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
	a, err := app.New(ctx, cfg, logger, clock.Real{}, cmp.Or(cfg.BuildVersion, gitBuild()))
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
	// 營運統計的監聽（有 MR_STATS_PORT 才開）由 app 在 Serve 裡經 svclink 開，綁在 edge 網段裡自己的位址。
	if err := a.Serve(ctx, app.Listeners{Public: pub, Admin: adm}); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// gitBuild 是沒給 MR_BUILD_VERSION 時的部署版本：git 版本（vcs.revision 前 12 碼，有未提交變更時加 -dirty），沒有就是 dev。
// 部署版本寫進 Welcome.server_build、統計的 build_version 與 Describe。
func gitBuild() string {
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
