// Package app 組起 GM 服務：設定、帳本（設定了百家樂的 GM 監聽就經 svclink 接它的真帳，其他是替身）、稽核紀錄、API，
// 以及公開埠與管理埠兩個 HTTP 伺服器。
//
// v1 的稽核紀錄、申請與登入都在記憶體裡，重新啟動就清空（預備環境每天重啟一次，見 ADR-0005）。
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// 認得的遊戲。
const (
	baccarat   gm.GameID = "baccarat"
	slots      gm.GameID = "slots"
	memoryRush gm.GameID = "memory-rush"
)

// 積分調整的規定（ADR-0005 決策 7：由設定給）。v1 寫在這裡，服務與畫面讀同一份。
const (
	adjustThreshold = 1_000
	adjustLimit     = 100_000
	adjustWindow    = 24 * time.Hour
	requestTTL      = time.Hour
)

// Policy 是服務的規定；寫入只在本機與預備環境打開。接上遊戲真帳本的遊戲，示範身分不能動（示範登入人人可用，
// ADR-0006 決策 6 的驗收）：這一款的調整要等正式帳號（部署注入的帳號）。
func Policy(c Config) gm.Policy {
	p := gm.Policy{
		Games:           []gm.GameID{baccarat, slots, memoryRush},
		AdjustThreshold: adjustThreshold, AdjustWindow: adjustWindow, AdjustLimit: adjustLimit, RequestTTL: requestTTL,
		Writes: c.Env.Writes(),
	}
	if c.BaccaratPort != 0 {
		p.NoDemo = []gm.GameID{baccarat}
	}
	return p
}

// App 是組好的 GM 服務。
type App struct {
	cfg    Config
	log    *slog.Logger
	api    *api.API
	chain  *chainWatch
	public *http.Server
	admin  *http.Server
}

// New 組起服務；log 為 nil 用 slog.Default()。page 不是 nil 時，API（/v1/）與健康檢查以外的路徑交給它（頁面與靜態檔）。
func New(cfg Config, log *slog.Logger, clock gm.Clock, page http.Handler) (*App, error) {
	if log == nil {
		log = slog.Default()
	}
	ledgers := map[gm.GameID]gm.Ledger{baccarat: memstore.NewLedger(), slots: memstore.NewLedger(), memoryRush: memstore.NewLedger()}
	games := []api.Game{{ID: baccarat, Name: "百家樂"}, {ID: slots, Name: "老虎機"}, {ID: memoryRush, Name: "搶記憶體"}}
	links, err := Links(cfg, clock.Now)
	if err != nil {
		return nil, fmt.Errorf("接遊戲的帳本：%w", err)
	}
	for i := range games {
		if l, ok := links[games[i].ID]; ok {
			ledgers[games[i].ID], games[i].Connected = l, true
		}
	}
	p := Policy(cfg)
	audit := memstore.NewAudit()
	svc, err := gm.New(p, gm.Deps{Ledgers: ledgers, Audit: audit, Clock: clock})
	if err != nil {
		return nil, fmt.Errorf("組服務：%w", err)
	}
	accounts, err := readAccounts(cfg.Accounts)
	if err != nil {
		return nil, err
	}
	h, err := api.New(api.Config{
		Service: svc, Games: games, Env: cfg.Env, Proxies: cfg.TrustedProxies, Clock: clock, Log: log, Accounts: accounts,
		Limits: api.Limits{Threshold: p.AdjustThreshold, Limit: p.AdjustLimit, Window: p.AdjustWindow, TTL: p.RequestTTL},
	})
	if err != nil {
		return nil, fmt.Errorf("組 API：%w", err)
	}
	metrics := http.NewServeMux()
	metrics.Handle("GET /metrics", promhttp.Handler())
	return &App{
		cfg: cfg, log: log, api: h, chain: &chainWatch{audit: audit, log: log},
		public: server(withPage(h, page), cfg.LedgerTimeout), admin: server(metrics, 0),
	}, nil
}

// withPage 讓 API 與頁面共用公開埠：/v1/ 與健康檢查是 API（停止時就緒檢查轉 503），其他路徑是頁面。
// 頁面在 /gm/，它的主控台腳本打相對路徑 v1/：經 edge 時 /gm 前綴已剝掉，直接連服務（本機）時打到 /gm/v1/，這裡剝掉再交給 API。
func withPage(h, page http.Handler) http.Handler {
	if page == nil {
		return h
	}
	m := http.NewServeMux()
	m.Handle("/v1/", h)
	m.Handle("/gm/v1/", http.StripPrefix("/gm", h))
	m.Handle("/healthz", h)
	m.Handle("/readyz", h)
	m.Handle("/", page)
	return m
}

// server 設好各種等待上限：寫回應的上限要比等遊戲帳本的久，帳本慢的時候才回得出「結果不明」。
func server(h http.Handler, ledger time.Duration) *http.Server {
	return &http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: ledger + 10*time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
	}
}

// Handler 是公開埠的處理者。
func (a *App) Handler() http.Handler { return a.public.Handler }

// Draining 回報是不是已經開始停止（就緒檢查回 503）。
func (a *App) Draining() bool { return a.api.Draining() }

// Serve 在兩個 listener 上服務，直到 ctx 結束：先讓就緒檢查回 503，再等進行中的請求做完（最多停止寬限）。
func (a *App) Serve(ctx context.Context, public, admin net.Listener) error {
	errc := make(chan error, 2)
	go func() { errc <- serve(a.public, public) }()
	go func() { errc <- serve(a.admin, admin) }()
	watch, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go a.chain.run(watch, a.cfg.ChainCheck)
	a.log.InfoContext(ctx, "GM 服務啟動", append(a.cfg.Masked(), "public", public.Addr().String(), "admin", admin.Addr().String())...)
	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	a.api.Drain()
	total, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	err := errors.Join(runErr, shutdown(total, a.public), shutdown(total, a.admin))
	a.log.InfoContext(ctx, "GM 服務停止", "err", err)
	return err
}

func serve(s *http.Server, ln net.Listener) error {
	if err := s.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("服務 %s：%w", ln.Addr(), err)
	}
	return nil
}

func shutdown(ctx context.Context, s *http.Server) error {
	if err := s.Shutdown(ctx); err != nil {
		return errors.Join(fmt.Errorf("停止 HTTP：%w", err), s.Close())
	}
	return nil
}
