// GM 後台的部署進入點（部署包編的是 platform/<id>/cmd/server）。每個環境都跑同一個 GM 服務（platform/gm/internal/app）：
// API 在 /v1/，頁面（示範身分入口、帳號＋金鑰登入、工作台；主控台腳本 static/console.js）掛在同一個埠。
// MR_STAGE（和營運後台同一個變數）只決定收不收真的東西（ADR-0005 決策 5，2026-12-15 改）：
//
//   - 預備環境（next；本機開發也用它）：收部署注入的正式帳號；設定了遊戲的 GM 監聽就經 svclink 接它的真帳（示範身分不能動它）。
//   - 正式環境（沒設，或 prod）：只有示範身分，所有遊戲記在後台自己的記憶體帳本；給了正式帳號或接遊戲的設定就起不來。
//
// 網址前綴 /gm/：edge 剝掉前綴再轉進來。健康檢查是根路徑的 /readyz、/healthz。
// 設定一律從 MR_ 前綴的環境變數讀（internal/app.Load），任何一項不合規定就起不來。
//
//	MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
//	然後開 http://127.0.0.1:18091/gm/ ；API 是 http://127.0.0.1:18091/v1/info
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger, os.LookupEnv); err != nil {
		logger.ErrorContext(context.Background(), "GM 後台結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

// realClock 是唯一的真實時鐘。
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() } //nolint:forbidigo // 唯一的真實時鐘

// service 是組好的 GM 服務；handler 是它的公開埠（API 加頁面）。
type service struct {
	cfg     app.Config
	handler http.Handler
	app     *app.App
}

func run(logger *slog.Logger, lookup func(string) (string, bool)) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := newService(ctx, logger, lookup)
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	pub, err := lc.Listen(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("監聽 %s：%w", s.cfg.Addr, err)
	}
	adm, err := lc.Listen(ctx, "tcp", s.cfg.AdminAddr)
	if err != nil {
		return errors.Join(fmt.Errorf("監聽 %s：%w", s.cfg.AdminAddr, err), pub.Close())
	}
	if err := s.app.Serve(ctx, pub, adm); err != nil {
		return fmt.Errorf("GM 服務：%w", err)
	}
	return nil
}

// newService 讀設定並組起 GM 服務，頁面掛在同一個埠。
func newService(ctx context.Context, logger *slog.Logger, lookup func(string) (string, bool)) (service, error) {
	cfg, err := app.Load(lookup)
	if err != nil {
		return service{}, fmt.Errorf("設定：%w", err)
	}
	p, err := renderPage(cfg.Env, cfg.Mode)
	if err != nil {
		return service{}, fmt.Errorf("頁面：%w", err)
	}
	// 頁面的 /gm/readyz 跟著服務的排空狀態走：a 在開始服務之前就指定好了，請求進來時一定不是 nil。
	var a *app.App
	a, err = app.New(ctx, cfg, logger, realClock{}, newHandler(p, func() bool { return a.Draining() }))
	if err != nil {
		return service{}, fmt.Errorf("組 GM 服務：%w", err)
	}
	return service{cfg: cfg, handler: a.Handler(), app: a}, nil
}
