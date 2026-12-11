// GM 後台的部署進入點（部署包編的是 platform/<id>/cmd/server）。依 MR_GM_ENV 選跑法（ADR-0005 決策 5）：
//
//   - 正式環境（沒設，或 prod）：給訪客看的唯讀示範頁。權限表直接由 platform/gm 的權限表產生，稽核紀錄是啟動時
//     用記憶體替身跑一段示範操作寫出來的；沒有登入、沒有 API、沒有任何寫入的路徑，不連遊戲（G5：正式站維持關閉寫入）。
//   - 本機與預備環境（local、staging）：GM 服務（platform/gm/internal/app）：API 在 /v1/、示範登入、寫入打開；
//     設定了百家樂的 GM 監聽就經 svclink 接它的真帳（示範身分不能動它）。示範頁掛在同一個埠，最上面多一塊
//     帳號＋金鑰登入（主控台腳本 static/console.js，只有這種頁面送）。
//
// 網址前綴 /gm/：edge 剝掉前綴再轉進來。健康檢查是根路徑的 /readyz、/healthz。
// 設定一律從 MR_ 前綴的環境變數讀（internal/app.Load），任何一項不合規定就起不來。
//
//	MR_GM_ENV=local MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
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

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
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

// service 是依環境組好的跑法：app 為 nil 是正式環境的唯讀示範頁。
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
	if s.app == nil {
		return servePage(ctx, logger, s.cfg.Addr, s.handler)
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

// newService 讀設定並依環境組起：正式環境只有唯讀示範頁；本機與預備環境是 GM 服務，示範頁掛在同一個埠。
func newService(ctx context.Context, logger *slog.Logger, lookup func(string) (string, bool)) (service, error) {
	cfg, err := app.Load(lookup)
	if err != nil {
		return service{}, fmt.Errorf("設定：%w", err)
	}
	v, err := seedDemo(ctx)
	if err != nil {
		return service{}, fmt.Errorf("示範資料：%w", err)
	}
	p, err := renderPage(v, cfg.Env != api.EnvProd)
	if err != nil {
		return service{}, fmt.Errorf("頁面：%w", err)
	}
	page := newHandler(p)
	if cfg.Env == api.EnvProd {
		return service{cfg: cfg, handler: page}, nil
	}
	a, err := app.New(cfg, logger, realClock{}, page)
	if err != nil {
		return service{}, fmt.Errorf("組 GM 服務：%w", err)
	}
	return service{cfg: cfg, handler: a.Handler(), app: a}, nil
}

// servePage 是正式環境的跑法：只有唯讀示範頁。關機期限 10 秒（部署單元的 StopTimeout 照這個值比，check.sh 擋）。
func servePage(ctx context.Context, logger *slog.Logger, listen string, h http.Handler) error {
	hs := &http.Server{
		Addr:              listen,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	logger.InfoContext(ctx, "GM 後台啟動（唯讀示範頁）", "listen", listen)
	select {
	case err := <-errc:
		return fmt.Errorf("監聽 %s: %w", listen, err)
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("關閉: %w", err)
	}
	return nil
}
