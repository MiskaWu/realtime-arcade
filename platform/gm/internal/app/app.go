// Package app 組起 GM 服務：設定、遊戲清單（games.yaml）、帳本（設定了遊戲服務的 GM 監聽就經 svclink 接它的真帳，其他是替身）、稽核紀錄、API，
// 以及公開埠與管理埠兩個 HTTP 伺服器。
//
// 正式帳號的稽核紀錄（申請由它推出來）設了 MR_STATE_DIR 就存在檔案裡，重新部署還在；示範身分的稽核紀錄與所有登入都在記憶體裡，
// 重新啟動就清空（ADR-0005 決策 9）。
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// 積分調整的規定（ADR-0005 決策 7：由設定給）。v1 寫在這裡，服務與畫面讀同一份。
const (
	adjustThreshold = 1_000
	adjustLimit     = 100_000
	adjustWindow    = 24 * time.Hour
	requestTTL      = time.Hour
)

// Policy 是服務的規定；遊戲是遊戲清單（games.yaml）上的每一本帳。寫入每個環境都打開（ADR-0005 決策 5，2026-12-15 改）：
// 正式站只有示範身分、所有遊戲記在後台自己的帳本（Load 擋下正式環境的正式帳號與接遊戲）。接上遊戲真帳本的遊戲，
// 示範身分不能動（示範登入人人可用，ADR-0006 決策 6 的驗收）：這一本帳的調整要等正式帳號（部署注入的帳號）。
func Policy(c Config) gm.Policy {
	p := gm.Policy{
		AdjustThreshold: adjustThreshold, AdjustWindow: adjustWindow, AdjustLimit: adjustLimit, RequestTTL: requestTTL,
		Writes: true,
	}
	for _, g := range c.games() {
		p.Games = append(p.Games, g.ID)
		if c.linked(g) {
			p.NoDemo = append(p.NoDemo, g.ID)
		}
		if !g.has(featurePoints) {
			p.NoPoints = append(p.NoPoints, g.ID)
		}
	}
	return p
}

// App 是組好的 GM 服務。
type App struct {
	cfg    Config
	log    *slog.Logger
	api    *api.API
	audits audits
	public *http.Server
	admin  *http.Server
}

// New 組起服務；log 為 nil 用 slog.Default()。page 不是 nil 時，API（/v1/）與健康檢查以外的路徑交給它（頁面與靜態檔）。
func New(ctx context.Context, cfg Config, log *slog.Logger, clock gm.Clock, page http.Handler) (*App, error) {
	if log == nil {
		log = slog.Default()
	}
	links, err := Links(cfg, clock.Now)
	if err != nil {
		return nil, fmt.Errorf("接遊戲的帳本：%w", err)
	}
	ledgers := map[gm.GameID]gm.Ledger{}
	list := cfg.games()
	games := make([]api.Game, 0, len(list))
	for _, g := range list {
		connected := cfg.linked(g)
		if g.has(featurePoints) {
			l, ok := links.Ledgers[g.ID]
			if !ok {
				l = memstore.NewLedger()
			}
			ledgers[g.ID] = l
		}
		games = append(games, api.Game{
			ID: g.ID, Name: strings.TrimSpace(g.Name), Connected: connected,
			Features: featureNames(g.features()), Note: strings.TrimSpace(g.Note), Targets: g.Targets,
		})
	}
	p := Policy(cfg)
	for i := range games {
		games[i].Demo = !slices.Contains(p.NoDemo, games[i].ID)
	}
	accounts, err := readAccounts(cfg.Accounts)
	if err != nil {
		return nil, err
	}
	logs, err := openAudits(ctx, cfg.StateDir, log)
	if err != nil {
		return nil, err
	}
	svc, err := gm.New(p, gm.Deps{Ledgers: ledgers, Matches: links.Matches, Audit: logs.real, DemoAudit: logs.demo, Clock: clock})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("組服務：%w", err), logs.Close())
	}
	h, err := api.New(api.Config{
		Service: svc, Games: games, Env: cfg.Env, Mode: cfg.Mode, Proxies: cfg.TrustedProxies, Clock: clock, Log: log, Accounts: accounts,
		Limits: api.Limits{Threshold: p.AdjustThreshold, Limit: p.AdjustLimit, Window: p.AdjustWindow, TTL: p.RequestTTL},
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("組 API：%w", err), logs.Close())
	}
	metrics := http.NewServeMux()
	metrics.Handle("GET /metrics", promhttp.HandlerFor(registry(h), promhttp.HandlerOpts{}))
	return &App{
		cfg: cfg, log: log, api: h, audits: logs,
		public: server(withPage(h, page, cfg.Mode.Base()), cfg.LedgerTimeout), admin: server(metrics, 0),
	}, nil
}

// featureNames 是功能的名稱（/v1/info 給畫面）。
func featureNames(fs []feature) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, string(f))
	}
	return out
}

// withPage 讓 API 與頁面共用公開埠：/v1/ 與健康檢查是 API（停止時就緒檢查轉 503），其他路徑是頁面。
// 頁面在這一份的前綴 base（api.Mode.Base：/gm/ 或 /gm-demo/），它的主控台腳本打 <前綴>v1/：經 edge 時前綴已剝掉，
// 直接連服務（本機）時打到 <前綴>v1/，這裡剝掉再交給 API。別一份的前綴不是 API，落到頁面的 404。
func withPage(h, page http.Handler, base string) http.Handler {
	if page == nil {
		return h
	}
	m := http.NewServeMux()
	m.Handle("/v1/", h)
	m.Handle(base+"v1/", http.StripPrefix(strings.TrimSuffix(base, "/"), h))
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
	a.audits.watch(watch, a.cfg.ChainCheck, a.log)
	a.log.InfoContext(ctx, "GM 服務啟動", append(a.cfg.Masked(), "public", public.Addr().String(), "admin", admin.Addr().String())...)
	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	a.api.Drain()
	total, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	stopWatch()
	err := errors.Join(runErr, shutdown(total, a.public), shutdown(total, a.admin), a.audits.Close())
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
