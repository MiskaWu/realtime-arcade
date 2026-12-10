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
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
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
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", listen)
	if err != nil {
		return fmt.Errorf("監聽 %s: %w", listen, err)
	}
	return serve(ctx, logger, ln, p, drainDelay)
}

// drainDelay 是收到停止訊號後、/readyz 回 503 到關監聽之間等的時間：一個健康檢查週期（部署單元的 HealthInterval 5 秒），
// 讓前面的轉送有機會發現這個位子要停了。加上關機的 10 秒共 15 秒：部署單元的 MR_SHUTDOWN_TIMEOUT_MS 照這個總數寫，
// 部署檢查（deploy/bundle/check.sh）拿它比單元的停止等待（StopTimeout）。改這裡的秒數要一起改單元與 deploy/bundle/check.test.sh。
const drainDelay = 5 * time.Second

// serve 在 ln 上提供頁面，直到 ctx 結束。關機照遊戲伺服器的約定（docs/backend.md §8）：先讓 /readyz 回 503，
// 等 delay 讓前面的轉送發現，再關監聽、等進行中的請求做完（最多 10 秒）。
func serve(ctx context.Context, logger *slog.Logger, ln net.Listener, p *page, delay time.Duration) error {
	var draining atomic.Bool
	hs := &http.Server{
		Handler:           newHandler(p, &draining),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	logger.InfoContext(ctx, "GM 後台啟動", "listen", ln.Addr().String())
	select {
	case err := <-errc:
		return fmt.Errorf("監聽 %s: %w", ln.Addr(), err)
	case <-ctx.Done():
	}
	draining.Store(true)
	logger.InfoContext(ctx, "開始排空", "delay", delay.String())
	wait := time.NewTimer(delay)
	select {
	case <-wait.C:
	case err := <-errc: // 排空期間監聽自己掛了，就不用再等
		wait.Stop()
		return fmt.Errorf("排空時監聽結束: %w", err)
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("關閉: %w", err)
	}
	return nil
}
