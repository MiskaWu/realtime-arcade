// 營運後台的部署進入點（部署包編的是 platform/<id>/cmd/server），也是唯一的進入點。MR_STAGE 選模式：
//   - next、prod：讀那個環境內嵌的站台設定（platform/backoffice/sites/<環境>.yaml），經 platform/svclink 呼叫各遊戲的統計監聽，
//     正式模式；允許的版本是 MR_BUILD_VERSION（裁決 D-2026-12-11-D-01、D-2026-12-18-D-01）。
//   - 沒設：示範資料（platform/backoffice/demo），頁首標「示範資料」。只給本機看畫面，部署的單元一定有 MR_STAGE。
//   - 其他值：不啟動。
//
// 「界線倒退」的標記（SPEC §4）存在 MR_STATE_DIR（部署單元給的卷），重啟還在；正式模式沒設就不啟動（state.go）。
// 網址前綴 /backoffice/：edge 剝掉前綴再轉進來，這裡補回去。
// 監聽位址讀 MR_ADDR；健康檢查是根路徑的 /readyz、/healthz；限流按訪客分開算：只信 MR_TRUSTED_PROXIES 列的代理覆寫的 X-Real-IP。
//
//	MR_ADDR=127.0.0.1:18090 go run ./platform/backoffice/cmd/server
//	然後開 http://127.0.0.1:18090/backoffice/
package main

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/demo"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

const base = "/backoffice/"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	var err error
	msg := "營運後台結束"
	if len(os.Args) > 1 {
		err, msg = command(os.Args[1:], os.Getenv, os.Stdout), "指令失敗" // 子指令（state.go）：人工清除倒退標記
	} else {
		err = run(logger, listenAddr(os.Getenv), os.Getenv)
	}
	if err != nil {
		logger.ErrorContext(context.Background(), msg, "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

// listenAddr 讀 MR_ADDR；沒設時只聽本機。
func listenAddr(getenv func(string) string) string {
	return cmp.Or(getenv("MR_ADDR"), "127.0.0.1:8080")
}

// trustedProxies 讀 MR_TRUSTED_PROXIES（部署單元給 edge-caddy 的固定位址）：只有從它連進來的請求才採用它覆寫的 X-Real-IP，
// 限流才會按訪客分開算。沒設時一律用連線位址。
func trustedProxies(getenv func(string) string) ([]netip.Addr, error) {
	ps, err := backoffice.ParseTrustedProxies(getenv("MR_TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("MR_TRUSTED_PROXIES: %w", err)
	}
	return ps, nil
}

func run(logger *slog.Logger, listen string, getenv func(string) string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, cleanup, err := stateDir(getenv)
	if err != nil {
		return err
	}
	defer cleanup()
	a, err := newApp(logger, backoffice.LinkEnv{Getenv: getenv, ReadFile: os.ReadFile, Now: backoffice.RealNow}, dir)
	if err != nil {
		return err
	}
	if err := backoffice.Run(ctx, logger, listen, a.h, a.srv, a.ref, 30*time.Second, backoffice.RealNow); err != nil {
		return fmt.Errorf("營運後台: %w", err)
	}
	return nil
}

// app 是組好的服務：h 交給監聽（edge 的前綴與根路徑健康檢查包在外面），srv 與 ref 交給刷新。
type app struct {
	h   http.Handler
	srv *backoffice.Server
	ref *backoffice.Refresher
}

// newApp 讀主機給的環境組出服務：受信任的代理、限流、資料來源（MR_STAGE）都從這裡接進去；run 只負責執行，接線由測試守（L-604）。
// host 是環境變數、讀檔與時鐘（正式模式讀內部連線的憑據、核對憑證期限）；Resolve 不設時用系統的名稱查詢。
func newApp(logger *slog.Logger, host backoffice.LinkEnv, stateDir string) (app, error) {
	trusted, err := trustedProxies(host.Getenv)
	if err != nil {
		return app{}, err
	}
	games, clients, notAfter, err := source(host)
	if err != nil {
		return app{}, err
	}
	tracker, err := backoffice.OpenTracker(filepath.Join(stateDir, stateFile))
	if err != nil {
		return app{}, fmt.Errorf("狀態檔: %w", err)
	}
	srv, err := backoffice.NewServer(base, backoffice.RateConfig{PerMinute: 600, Burst: 100}, trusted, backoffice.RealNow)
	if err != nil {
		return app{}, fmt.Errorf("公開頁: %w", err)
	}
	srv.Logger = logger
	srv.SetLinkNotAfter(notAfter) // 健康回應帶憑據的到期日，排程讀它提醒換發（驗收 d-cert-expiry CE2）
	ref := backoffice.NewRefresher(games, clients, tracker)
	ref.Logger = logger
	return app{h: backoffice.EdgeHandler(base, srv), srv: srv, ref: ref}, nil
}

// source 依 MR_STAGE 決定資料來源：預備站與正式站接真的統計監聽；沒設（本機看畫面）用示範資料。
// 另外回傳內部連線憑據的到期時刻（健康回應帶它，驗收 d-cert-expiry CE2）；示範資料不讀憑據，是零值。
func source(host backoffice.LinkEnv) ([]backoffice.GameConfig, map[string]statsapi.Client, time.Time, error) {
	switch stage := host.Getenv("MR_STAGE"); stage {
	case "":
		games, clients := demo.Setup(backoffice.RealNow())
		return games, clients, time.Time{}, nil
	case backoffice.StageNext, backoffice.StageProd:
		cfg, err := backoffice.Site(stage)
		if err != nil {
			return nil, nil, time.Time{}, fmt.Errorf("%s 的站台設定: %w", stage, err)
		}
		if err = cfg.ApplyDeployedBuild(host.Getenv("MR_BUILD_VERSION")); err != nil {
			return nil, nil, time.Time{}, fmt.Errorf("%s 的允許版本: %w", stage, err)
		}
		clients, notAfter, err := backoffice.Clients(cfg, host)
		if err != nil {
			return nil, nil, time.Time{}, fmt.Errorf("%s 的用戶端: %w", stage, err)
		}
		return cfg.Games, clients, notAfter, nil
	default:
		return nil, nil, time.Time{}, fmt.Errorf("%w: MR_STAGE %q 不是認得的環境（next、prod 或不設）", backoffice.ErrConfig, stage)
	}
}
