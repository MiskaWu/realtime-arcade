// GM 後台的部署進入點（部署包編的是 platform/<id>/cmd/server）。這一版是給訪客看的唯讀示範頁：
// 權限表直接由 platform/gm 的權限表產生，稽核紀錄是啟動時用記憶體替身跑一段示範操作寫出來的，沒有接任何遊戲的帳本、
// 沒有登入、沒有任何寫入的路徑。網址前綴 /gm/：edge 剝掉前綴再轉進來，這裡補回去。
// 監聽位址讀 MR_ADDR；健康檢查是根路徑的 /readyz、/healthz。不需要秘密或資料庫。
//
//	MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
//	然後開 http://127.0.0.1:18091/gm/
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger, listenAddr(os.Getenv)); err != nil {
		logger.ErrorContext(context.Background(), "GM 後台結束", "err", err)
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
	v, err := seedDemo(ctx)
	if err != nil {
		return fmt.Errorf("示範資料: %w", err)
	}
	p, err := renderPage(v)
	if err != nil {
		return fmt.Errorf("頁面: %w", err)
	}
	hs := &http.Server{
		Addr:              listen,
		Handler:           newHandler(p),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	logger.InfoContext(ctx, "GM 後台啟動", "listen", listen)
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
