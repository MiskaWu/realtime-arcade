// Package app 把各模組組裝成一個可執行的伺服器，並負責優雅關機。
// cmd/server 只讀設定與訊號；整合測試直接用這個套件在進程內起整個伺服器。
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/api"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/token"
)

// tableID 是唯一的一張牌桌。局號由它加流水號組成，前面加上啟動時的隨機碼：
// 帳本在記憶體裡，重啟後流水號從頭算，局號仍不能和上一次的重複。
func tableID() string { return "t1-" + ids.UUID()[:8] }

// App 是組裝好的伺服器。
type App struct {
	cfg     config.Config
	logger  *slog.Logger
	table   *table.Table
	api     *api.Server
	webRoot *os.Root // 前端目錄；nil 表示不提供靜態檔
	public  *http.Server
	admin   *http.Server
	gm      *http.Server // GM 埠（protocol.md §8）；沒有 GM 埠的 listener 時不服務

	stopTable context.CancelFunc
	tableErr  chan error // 容量 1：牌桌結束的原因
}

// New 組裝伺服器。
func New(_ context.Context, cfg config.Config, logger *slog.Logger, clk clock.Clock, build string) (*App, error) {
	a := &App{cfg: cfg, logger: logger, tableErr: make(chan error, 1)}
	// 前端目錄以 os.Root 開：「..」與指到目錄外的符號連結都打不開。開不了就啟動失敗，不默默回 404。
	var web fs.FS
	if cfg.WebDir != "" {
		root, err := os.OpenRoot(cfg.WebDir)
		if err != nil {
			return nil, fmt.Errorf("開啟前端目錄: %w", err)
		}
		a.webRoot, web = root, root.FS()
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	signer := token.New(cfg.JWTSecret)
	led := ledger.NewMemory()
	registerLedger(reg, led)
	a.table = table.New(table.Config{
		ID: tableID(), Ledger: led, NewSeed: func() prf.Seed { return ids.Seed32() }, Signer: signer, Clock: clk,
		Metrics: table.NewMetrics(reg), Logger: logger, ServerBuild: build, Origins: cfg.AllowedOrigins,
	})
	a.api = api.New(api.Config{
		Signer: signer, WS: a.table, Down: a.table.Done(), Web: web, Clock: clk, Logger: logger,
		GuestCap: cfg.GuestPerMin, Proxies: cfg.TrustedProxies,
	})
	a.public = &http.Server{Handler: a.api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	a.admin = &http.Server{Handler: adminHandler(reg), ReadHeaderTimeout: 5 * time.Second}
	// GM 埠只有 GM 的兩個端點；本文上限 4 KiB，10 秒讀不完就斷。
	gm := http.NewServeMux()
	gmapi.Register(gm, gmapi.Config{Token: cfg.GMToken, Ledger: led, Logger: logger})
	a.gm = &http.Server{Handler: gm, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	return a, nil
}

// registerLedger 把記憶體帳本碰到上界的次數接成指標，營運看得到帳本是不是常常滿（game-rules §6「記憶體替身只留最近的帳」）。
func registerLedger(reg prometheus.Registerer, led *ledger.Memory) {
	counter := func(name, help string, get func(ledger.Stats) int64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help}, func() float64 { return float64(get(led.Stats())) })
	}
	reg.MustRegister(
		counter("baccarat_ledger_evicted_players_total", "記憶體帳本到了玩家數上界時移除的玩家數",
			func(s ledger.Stats) int64 { return s.EvictedPlayers }),
		counter("baccarat_ledger_early_forgotten_rounds_total", "注的紀錄滿了、在保留的局數內提早忘掉的局數",
			func(s ledger.Stats) int64 { return s.EarlyForgottenRounds }),
		counter("baccarat_ledger_full_bets_total", "注的紀錄滿了而拒絕的扣款數（玩家收到 BUSY）",
			func(s ledger.Stats) int64 { return s.FullBets }),
		counter("baccarat_ledger_full_players_total", "沒有可以移除的玩家而拒絕的新帳戶數（玩家進桌收到坐不下）",
			func(s ledger.Stats) int64 { return s.FullPlayers }),
		counter("baccarat_ledger_full_adjust_keys_total", "GM 鍵的紀錄滿了而拒絕的 GM 調整數（GM 收到結果不明）",
			func(s ledger.Stats) int64 { return s.FullAdjustKeys }),
	)
}

func adminHandler(reg *prometheus.Registry) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

// Handler 是公開埠的路由。
func (a *App) Handler() http.Handler { return a.public.Handler }

// Start 啟動牌桌。之後必須呼叫 Shutdown。
func (a *App) Start(ctx context.Context) {
	// 牌桌不跟著 ctx 結束：收到訊號只是開始排空，要先打完這一局。
	tctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	a.stopTable = stop
	go func() { a.tableErr <- a.table.Run(tctx) }()
}

// Listeners 是 Serve 要服務的埠。GM 是 nil 就沒有 GM 埠（MR_GM_ADDR 與 MR_GM_TOKEN 缺一個時）。
type Listeners struct {
	Public, Admin, GM net.Listener
}

// gmCloseWait 是關 GM 埠時等處理中的請求的上限：本文最多 4 KiB、帳本一筆交易，正常幾毫秒就完。
const gmCloseWait = 2 * time.Second

// Serve 在各個 listener 上服務，直到 ctx 取消（收到訊號）或牌桌出錯，然後優雅關機。
func (a *App) Serve(ctx context.Context, l Listeners) error {
	a.Start(ctx)
	errc := make(chan error, 3)
	go func() { errc <- serve(a.public, l.Public) }()
	go func() { errc <- serve(a.admin, l.Admin) }()
	attrs := append(a.cfg.Masked(), "public", l.Public.Addr().String(), "admin", l.Admin.Addr().String())
	if l.GM != nil {
		go func() { errc <- serve(a.gm, l.GM) }()
		attrs = append(attrs, "gm", l.GM.Addr().String())
	}
	a.logger.InfoContext(ctx, "伺服器啟動", attrs...)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	case <-a.table.Done(): // 牌桌只會因為 panic 提早結束：整個程序跟著結束，由平台重啟
	}
	total, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	// GM 埠最先關，之後才排空（protocol.md §8）：換版時新舊位子共用同一個名稱，舊位子關了 GM 才會改打新位子；
	// 不先關，排空那半分鐘的調整會進舊位子的帳，然後跟著程序消失。
	gmCtx, gmCancel := context.WithTimeout(total, gmCloseWait)
	gmErr := closeHTTP(gmCtx, a.gm)
	gmCancel()
	err := errors.Join(runErr, gmErr, a.Shutdown(total), closeHTTP(total, a.public), closeHTTP(total, a.admin))
	if a.webRoot != nil {
		_ = a.webRoot.Close() // 唯讀目錄，關閉失敗沒有資料會遺失
	}
	a.logger.InfoContext(ctx, "關機完成", "err", err)
	return err
}

// Shutdown 讓 /readyz 失敗、打完這一局（table.md §10）、關掉所有連線，並等每條連線送完已排入的訊息；ctx 到期就不等了。
// 公開埠在這段期間保持開著，讓斷線的玩家能重連看到結果。返回之後程序就會結束（protocol.md §3 第 8 步）。
func (a *App) Shutdown(ctx context.Context) error {
	a.api.Drain()
	a.table.Drain()
	var err error
	select {
	case <-a.table.Drained():
	case <-a.table.Done():
	case <-ctx.Done():
		err = fmt.Errorf("牌桌沒在期限內打完: %w", ctx.Err())
	}
	a.stopTable()
	<-a.table.Done()
	// 牌桌停了，各連線還在送最後一局的結果與關線；不等就返回，程序結束時那些結果跟著消失（lessons L-804）。
	select {
	case <-a.table.Idle():
	case <-ctx.Done():
		err = errors.Join(err, fmt.Errorf("連線沒在期限內送完: %w", ctx.Err()))
	}
	return errors.Join(err, <-a.tableErr)
}

func closeHTTP(ctx context.Context, s *http.Server) error {
	if err := s.Shutdown(ctx); err != nil {
		return errors.Join(fmt.Errorf("http shutdown: %w", err), s.Close())
	}
	return nil
}

func serve(s *http.Server, ln net.Listener) error {
	if err := s.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve %s: %w", ln.Addr(), err)
	}
	return nil
}
