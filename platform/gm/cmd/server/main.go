// GM 後台的部署進入點（部署包編的是 platform/<id>/cmd/server）。依 MR_STAGE 選跑法（ADR-0005 決策 5；和營運後台同一個變數）：
//
//   - 正式環境（沒設，或 prod）：給訪客看的唯讀示範頁。權限表直接由 platform/gm 的權限表產生，稽核紀錄是啟動時
//     用記憶體替身跑一段示範操作寫出來的；沒有登入、沒有 API、沒有任何寫入的路徑，不連遊戲（G5：正式站維持關閉寫入）。
//   - 預備環境（next；本機開發也用它）：GM 服務（platform/gm/internal/app）：API 在 /v1/、示範登入、寫入打開；
//     設定了百家樂的 GM 監聽就經 svclink 接它的真帳（示範身分不能動它）。示範頁掛在同一個埠，最上面多一塊
//     帳號＋金鑰登入（主控台腳本 static/console.js，只有這種頁面送）。
//
// 網址前綴 /gm/：edge 剝掉前綴再轉進來。健康檢查是根路徑的 /readyz、/healthz。
// 設定一律從 MR_ 前綴的環境變數讀（internal/app.Load），任何一項不合規定就起不來。
//
//	MR_STAGE=next MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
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
	"sync/atomic"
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

// service 是依環境組好的跑法：app 為 nil 是正式環境的唯讀示範頁，draining 是它的排空旗標（只有正式環境有）。
type service struct {
	cfg      app.Config
	handler  http.Handler
	app      *app.App
	draining *atomic.Bool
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
	if s.app == nil {
		return servePage(ctx, logger, pub, s.handler, s.draining, drainDelay)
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
	if cfg.Env == api.EnvProd {
		draining := new(atomic.Bool)
		return service{cfg: cfg, handler: newHandler(p, draining.Load), draining: draining}, nil
	}
	// 頁面的 /gm/readyz 跟著服務的排空狀態走：a 在開始服務之前就指定好了，請求進來時一定不是 nil。
	var a *app.App
	a, err = app.New(cfg, logger, realClock{}, newHandler(p, func() bool { return a.Draining() }))
	if err != nil {
		return service{}, fmt.Errorf("組 GM 服務：%w", err)
	}
	return service{cfg: cfg, handler: a.Handler(), app: a}, nil
}

// drainDelay 是收到停止訊號後、/readyz 回 503 到關監聽之間等的時間：一個健康檢查週期（部署單元的 HealthInterval 5 秒），
// 讓前面的轉送有機會發現這個位子要停了。加上關機的 10 秒共 15 秒：部署單元的 MR_SHUTDOWN_TIMEOUT_MS 照這個總數寫，
// 部署檢查（deploy/bundle/check.sh）拿它比單元的停止等待（StopTimeout）。改這裡的秒數要一起改單元與 deploy/bundle/check.test.sh。
// 正式環境這條路的秒數寫死在這裡，不讀 MR_SHUTDOWN_TIMEOUT_MS（設定照樣讀、照樣驗）；那個變數是 GM 服務的停止寬限。
const drainDelay = 5 * time.Second

// servePage 是正式環境的跑法：在 ln 上只提供唯讀示範頁 h，直到 ctx 結束。關機照遊戲伺服器的約定（docs/backend.md §8）：
// 先讓 draining 為真（/readyz 回 503），等 delay 讓前面的轉送發現，再關監聽、等進行中的請求做完（最多 10 秒）。
func servePage(ctx context.Context, logger *slog.Logger, ln net.Listener, h http.Handler, draining *atomic.Bool, delay time.Duration) error {
	hs := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	logger.InfoContext(ctx, "GM 後台啟動（唯讀示範頁）", "listen", ln.Addr().String())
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
