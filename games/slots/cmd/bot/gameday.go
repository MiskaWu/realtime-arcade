package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gameday"
)

// errDrillFailed 是演練跑完、對帳沒過：結果檔照寫，結束碼不是 0。
var errDrillFailed = errors.New("演練對帳沒過")

// drill 照計畫檔（tools/gameday 產生）讓 bot 轉輪；每一局和自己記的帳比，結束時讀最近的局紀錄逐筆對、
// 以揭露的種子重算每一局，伺服器日誌的錯誤行算進判定，結果寫成 JSON。
func drill(ctx context.Context, logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("gameday", flag.ContinueOnError)
	planPath := fs.String("plan", "", "計畫檔（JSON，tools/gameday 由劇本產生）")
	base := fs.String("base", "http://127.0.0.1:8080", "服務根：伺服器網址，掛在網址前綴底下時帶前綴")
	serverLog := fs.String("server-log", "", "伺服器的 JSON 日誌（錯誤行算進判定）；空字串表示不讀，結果檔會寫明")
	out := fs.String("out", "", "結果檔路徑（JSON）")
	check := fs.Bool("check", false, "只讀計畫檔、檢查參數與款式資料，不連線")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("gameday: %w", err)
	}
	if *planPath == "" || !*check && *out == "" {
		return fmt.Errorf("gameday: 要有 --plan 與 --out: %w", errUsage)
	}
	f, err := os.Open(*planPath)
	if err != nil {
		return fmt.Errorf("gameday: %w", err)
	}
	plan, err := gameday.LoadPlan(f)
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("gameday: %w", err)
	}
	if *check {
		logger.InfoContext(ctx, "計畫檔可用", "game", plan.Game, "bots", len(plan.Bots))
		return nil
	}
	cfg := gameday.Config{Base: *base, Plan: plan, Clock: clock.Real{}, Logger: logger}
	if p := *serverLog; p != "" {
		cfg.ServerLog = func() (io.ReadCloser, error) { return os.Open(p) } //nolint:gosec // 路徑由執行的人指定
	}
	res, err := gameday.Run(ctx, cfg)
	if err != nil {
		return fmt.Errorf("gameday: %w", err)
	}
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return fmt.Errorf("gameday: 編碼結果: %w", err)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
		return fmt.Errorf("gameday: 寫結果: %w", err)
	}
	if !res.OK {
		return fmt.Errorf("%w: %s", errDrillFailed, res.Verdict)
	}
	return nil
}
