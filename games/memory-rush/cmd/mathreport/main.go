// Command mathreport 產生搶記憶體的數學報告 games/memory-rush/docs/math-report.md（憲法第 3 條）。
// 用法：在 repo 根目錄執行 `go run ./games/memory-rush/cmd/mathreport`。
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/mathreport"
)

func main() {
	out := flag.String("o", mathreport.FilePath, "報告寫到哪裡（從 repo 根目錄算）")
	flag.Parse()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(*out); err != nil {
		logger.ErrorContext(ctx, "產生數學報告失敗", "err", err)
		os.Exit(1)
	}
	logger.InfoContext(ctx, "已產生數學報告", "path", *out)
}

func run(out string) error {
	r, err := mathreport.Build()
	if err != nil {
		return fmt.Errorf("算報告: %w", err)
	}
	if err := os.WriteFile(out, r.Markdown(), 0o644); err != nil { //nolint:gosec // 版控內的報告檔
		return fmt.Errorf("寫報告: %w", err)
	}
	return nil
}
