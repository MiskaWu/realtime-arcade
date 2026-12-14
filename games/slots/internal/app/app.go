// Package app 把老虎機的各模組組裝成一個伺服器，並負責優雅關機。
// games/slots/cmd/server 只讀設定與訊號；L3 測試用這個套件在進程內起整個伺服器。
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/api"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/keyring"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// memoryLimit 是記憶體儲存的上限（局紀錄加玩家數）。一局連同分錄約 1 KB（實測 10 萬局約 89 MB）；
// 容器上限 128 MB、GOMEMLIMIT 96 MiB（deploy/README.md），還要留給連線與執行環境，
// 所以塞滿時不超過 48 MB，由 TestMemoryStoreFitsTheContainer 釘住。
const memoryLimit = 30_000

// App 是組裝好的伺服器。
type App struct {
	cfg      config.Config
	logger   *slog.Logger
	services []*settle.Service
	stores   []*settle.Memory
	hub      *wsconn.Hub
	api      *api.Server
	webRoot  *os.Root
	public   *http.Server
	stats    *http.Server // 統計監聽埠；nil = 沒設定營運金鑰，不開
	limits   sourceLimits // 公開埠的每來源上限（game-rules §16）
	clk      clock.Clock
}

// New 載入款式並組裝；款式資料不合規或版本不存在就回錯誤，不會帶著錯的數值啟動。
func New(cfg config.Config, logger *slog.Logger, clk clock.Clock) (*App, error) {
	a := &App{cfg: cfg, logger: logger, clk: clk}
	// 簽發器與每來源上限最先建：密鑰或上限不合格就直接回錯誤，不先載款式、開前端目錄。
	signer, err := newAccess(cfg.JWTSecret)
	if err != nil {
		return nil, err
	}
	if a.limits, err = newSourceLimits(cfg); err != nil {
		return nil, err
	}
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return nil, fmt.Errorf("註冊機制: %w", err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		return nil, fmt.Errorf("載入款式: %w", err)
	}
	games := map[string]wsconn.Game{}
	// 統計紀錄全部款式共用一份：結算在記憶體儲存的同一個操作內寫進去，不跟著儲存修剪與移除（opsstats）。
	build := cmp.Or(cfg.Build, "dev") // 直接組 Config 的測試沒給
	journal := opsstats.NewJournal(build, 0)
	for _, t := range cat.Titles() {
		store := settle.NewMemory(memoryLimit / len(cat.Titles()))
		store.SetJournal(journal)
		svc, err := service(t, cfg.Version, store, clk)
		if err != nil {
			return nil, fmt.Errorf("款式 %s: %w", t.Model.ID, err)
		}
		a.services, a.stores = append(a.services, svc), append(a.stores, store)
		games[t.Model.ID] = svc
	}
	var web fs.FS
	if cfg.WebDir != "" {
		// 以 os.Root 開：「..」與指到目錄外的符號連結都打不開。開不了就啟動失敗，不默默回 404。
		root, err := os.OpenRoot(cfg.WebDir)
		if err != nil {
			return nil, fmt.Errorf("開啟前端目錄: %w", err)
		}
		a.webRoot, web = root, root.FS()
	}
	var drills *keyring.Ring
	if len(cfg.DrillKeys) > 0 {
		drills = keyring.New(cfg.DrillKeys...)
	}
	a.hub = wsconn.New(wsconn.Config{Games: games, Verifier: signer, Clock: clk, Logger: logger, Origins: cfg.AllowedOrigins})
	a.api = api.New(api.Config{
		Signer: signer, WS: a.hub, Web: web, Clock: clk, Logger: logger, Proxies: cfg.TrustedProxies, Drill: drills,
		Guests: a.limits.guests, DrillFails: a.limits.drillFails, Conns: a.limits.conns,
	})
	a.public = &http.Server{Handler: a.api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	if len(cfg.OpsKeys) > 0 {
		svc := opsstats.NewService(journal, build, clk.Now(), variants(cat))
		a.stats = &http.Server{
			Handler: opsstats.Handler(svc, keyring.New(cfg.OpsKeys...), logger), ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second,
		}
	}
	return a, nil
}

// service 建立一款的結算。第一版只開一個 RTP 版本（裁決 D-2026-12-09-C-01）：version 空字串就用款式的預設版本。
func service(t *engine.Title, version string, store settle.Store, clk clock.Clock) (*settle.Service, error) {
	c := settle.Config{Effective: version, LineBets: t.LineBets, Fair: fairness{}, Store: store, Now: clk.Now}
	if version == "" {
		c.Effective = t.Default.ID
	}
	for _, v := range t.Versions {
		c.Versions = append(c.Versions, settle.Version{ID: v.ID, RTP: v.RTP.String(), Combo: settle.Combo{Hash: v.Hash, Rules: sim.RulesVersion}})
		c.Machines = append(c.Machines, v.Machine)
	}
	svc, err := settle.New(c)
	if err != nil {
		return nil, fmt.Errorf("建立結算: %w", err)
	}
	return svc, nil
}

// fairness 把 internal/fair 接成 settle.Fair。
type fairness struct{}

func (fairness) NewSeed() [32]byte { return ids.Seed32() }

func (fairness) Commit(seed, hash [32]byte, rules uint32) [32]byte {
	return fair.Commit(fair.Seed(seed), hash, rules)
}

func (fairness) Source(seed [32]byte, clientSeed string, nonce uint64) (sim.Source, error) {
	key, err := fair.NewKey(fair.Seed(seed), clientSeed)
	if err != nil {
		return nil, fmt.Errorf("金鑰: %w", err)
	}
	s, err := key.Stream(nonce)
	if err != nil {
		return nil, fmt.Errorf("亂數序列: %w", err)
	}
	return s, nil
}

// Handler 是公開埠的路由。
func (a *App) Handler() http.Handler { return a.public.Handler }

// ErrStatsListener 表示統計監聽埠與營運金鑰只設了一邊（有金鑰沒給 listener，或反過來）。
var ErrStatsListener = errors.New("統計監聽埠與營運金鑰要一起設定")

// ErrStatsAddr 表示統計監聽埠實際綁到的位址不是本機或私有網段（例如所有介面）。
var ErrStatsAddr = errors.New("統計監聽埠只能綁本機或私有網段")

// Serve 服務到 ctx 取消（收到訊號），然後優雅關機。stats 是統計監聽埠；沒設定營運金鑰時傳 nil。
// 任一個 listener 結束都開始關機：統計埠掛了就重啟整個行程，不留一個查不到統計的伺服器。
func (a *App) Serve(ctx context.Context, ln, stats net.Listener) error {
	if (stats == nil) != (a.stats == nil) {
		return ErrStatsListener
	}
	if stats != nil {
		if err := checkStatsAddr(stats.Addr()); err != nil {
			return err
		}
	}
	servers := []*http.Server{a.public}
	listeners := []net.Listener{ln}
	if stats != nil {
		servers, listeners = append(servers, a.stats), append(listeners, stats)
	}
	errc := make(chan error, len(servers))
	for i, s := range servers {
		go func() { errc <- fmt.Errorf("serve %s: %w", listeners[i].Addr(), s.Serve(listeners[i])) }()
	}
	attrs := append(a.cfg.Masked(), "listen", ln.Addr().String())
	if stats != nil {
		attrs = append(attrs, "stats_listen", stats.Addr().String())
	}
	a.logger.InfoContext(ctx, "伺服器啟動", attrs...)
	if len(a.cfg.TrustedProxies) == 0 {
		// 部署在 edge-caddy 後面卻沒設：全站訪客都算成 edge 一個來源，連線上限會讓全站只剩 PerSource 條連線
		a.logger.WarnContext(ctx, "沒有設定受信任的代理（MR_TRUSTED_PROXIES）：來源一律是 TCP 對端；在 edge 後面時全站會算成同一個來源")
	}
	tick := a.clk.NewTicker(reportEvery)
	defer tick.Stop()
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go a.limits.watch(watchCtx, a.logger, tick.C)
	var serveErr error
	select {
	case <-ctx.Done():
	case err := <-errc:
		serveErr = err
		a.logger.ErrorContext(ctx, "listener 結束，開始關機", "err", err)
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	err := errors.Join(serveErr, a.Shutdown(stop))
	for _, s := range servers {
		if herr := s.Shutdown(stop); herr != nil {
			err = errors.Join(err, fmt.Errorf("http shutdown: %w", herr), s.Close())
		}
	}
	a.logger.InfoContext(ctx, "關機完成")
	return err
}

// Shutdown 停止收新局、關閉全部連線。一局是原子的，沒有「打到一半」要等。
func (a *App) Shutdown(ctx context.Context) error {
	a.api.Drain()
	for _, s := range a.services {
		s.Close()
	}
	err := a.hub.Shutdown(ctx)
	if a.webRoot != nil {
		_ = a.webRoot.Close() // 唯讀目錄，關閉失敗沒有資料會遺失
	}
	if err != nil {
		return fmt.Errorf("關閉連線: %w", err)
	}
	return nil
}

// variants 是 Describe 的理論 RTP：每一款的每一個版本。RTP 是款式資料的宣告值（載入時已核對等於理論值），
// σ² 從已提交的數學報告讀（依版本雜湊對到版本；對不上就不帶，後台不畫容許帶）。
func variants(cat *engine.Catalog) []opsstats.Variant {
	var out []opsstats.Variant
	for _, t := range cat.Titles() {
		hashes := map[string][32]byte{}
		for _, v := range t.Versions {
			hashes[v.ID] = v.Hash
		}
		vars := opsstats.Variances(titles.Reports, t.Model.ID, hashes)
		for _, v := range t.Versions {
			out = append(out, opsstats.Variant{
				Title: t.Model.ID, Version: v.ID, RTP: v.RTP, Variance: vars[v.ID],
				Report: "games/slots/titles/" + t.Model.ID + "/math-report.md",
			})
		}
	}
	return out
}

// StatsHandler 是統計監聽埠的路由；沒設定營運金鑰時是 nil。
func (a *App) StatsHandler() http.Handler {
	if a.stats == nil {
		return nil
	}
	return a.stats.Handler
}

// checkStatsAddr 驗統計監聽埠實際綁到的位址：設定只收 IP 字面值或 localhost，這裡是雙保險，
// localhost 解析到別處、或日後有別的開埠路徑，都在開始服務之前擋下（game-rules §17）。
func checkStatsAddr(a net.Addr) error {
	tcp, ok := a.(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("%w：%s 不是 TCP 位址", ErrStatsAddr, a)
	}
	ip, ok := netip.AddrFromSlice(tcp.IP)
	if !ok || !config.StatsHostAllowed(ip) {
		return fmt.Errorf("%w：實際綁在 %s", ErrStatsAddr, a)
	}
	return nil
}
