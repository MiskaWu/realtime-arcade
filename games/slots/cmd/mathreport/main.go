// Command mathreport 對每一款老虎機產生數學報告 titles/<id>/math-report.md（games/slots/docs/spec/engine.md §7）。
// 用法：在 repo 根目錄執行 `go run ./games/slots/cmd/mathreport`。
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
)

func main() {
	dir := flag.String("titles", "games/slots/titles", "款式資料的目錄")
	flag.Parse()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(ctx, logger, *dir); err != nil {
		logger.ErrorContext(ctx, "產生數學報告失敗", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, dir string) error {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return fmt.Errorf("註冊機制: %w", err)
	}
	cat, err := engine.LoadAll(os.DirFS(dir), reg)
	if err != nil {
		return fmt.Errorf("載入款式: %w", err)
	}
	for _, t := range cat.Titles() {
		load := func() (*engine.Title, error) { return engine.Load(os.DirFS(dir), t.Model.ID, reg) }
		r, err := mathreport.Analyze(load, parallel)
		if err != nil {
			return fmt.Errorf("分析款式: %w", err)
		}
		path := filepath.Join(dir, t.Model.ID, mathreport.FileName)
		if err := os.WriteFile(path, r.Markdown(), 0o644); err != nil { //nolint:gosec // 版控內的報告檔
			return fmt.Errorf("寫報告: %w", err)
		}
		logger.InfoContext(ctx, "已產生數學報告", "path", path)
	}
	return nil
}

// parallel 把工作分給全部的核心。
func parallel(n int, job func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				job(i)
			}
		})
	}
	wg.Wait()
}
