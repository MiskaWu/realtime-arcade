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
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/keyring"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// memoryLimit 是記憶體儲存的上限（局紀錄加玩家數）。一局連同分錄約 1 KB（實測 10 萬局約 89 MB）；
// 容器上限 128 MB、GOMEMLIMIT 96 MiB（deploy/README.md），還要留給連線與執行環境，
// 所以塞滿時不超過 48 MB，由 TestMemoryStoreFitsTheContainer 釘住。
const memoryLimit = 30_000

// App 是組裝好的伺服器。
type App struct {
	cfg        config.Config
	logger     *slog.Logger
	services   []*settle.Service
	stores     map[string]*settle.Memory // 款式 id → 那一款的儲存（L3 等結算寫進去）；照 id 取，不照款式的排序位置
	hub        *wsconn.Hub
	api        *api.Server
	webRoot    *os.Root
	public     *http.Server
	statsSvc   *opsstats.Service // 統計的查詢：紀錄一直在記，查詢一直在（L3 直接呼叫它對帳）
	statsLink  *svclink.Server   // 統計監聽（platform/svclink＋opsmetrics 外殼）；nil = 沒設定 MR_STATS_PORT 或憑據過期，不開
	gm         *gmapi.Handler    // GM 監聽背後的兩個端點（game-rules §18）；nil = 沒設定 MR_GM_PORT、正式環境或憑據過期，不開
	gmLink     *svclink.Server   // GM 監聽（platform/svclink 的控制範圍）；和 gm 一起有或一起沒有
	linkExpiry error             // 服務連線憑據過期（svclink.ErrExpired）：兩個監聽都不開，Serve 啟動時記一筆 Error；nil = 沒過期或沒設定監聽
	edgeLookup EdgeLookup
	limits     sourceLimits // 公開埠的每來源上限（game-rules §16）
	clk        clock.Clock
	titles     fs.FS                                         // 款式資料；nil 是內建的 titles.FS（測試換成只開預備環境的款式）
	wrapGame   func(title string, g wsconn.Game) wsconn.Game // 只給 L3 用：包住每一款的結算，控制連線與結算的先後；nil 不包
}

// New 載入款式並組裝；款式資料不合規或版本不存在就回錯誤，不會帶著錯的數值啟動。
func New(cfg config.Config, logger *slog.Logger, clk clock.Clock, opts ...Option) (*App, error) {
	a := &App{cfg: cfg, logger: logger, clk: clk, edgeLookup: svclink.EdgeAddr, stores: map[string]*settle.Memory{}}
	for _, o := range opts {
		o(a)
	}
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
	src := a.titles
	if src == nil {
		src = titles.FS
	}
	cat, err := engine.LoadAll(src, reg)
	if err != nil {
		return nil, fmt.Errorf("載入款式: %w", err)
	}
	// 只載入在這個部署環境開放的款式（engine.md §3.2 的 stages）：其他款式的 Hello 就是款式不存在，也不開結算與統計。
	// 直接組設定的測試沒給環境，當正式環境（同 config.Load 沒設 MR_STAGE）。
	if cat, err = cat.OpenIn(cmp.Or(cfg.Stage, engine.StageProd)); err != nil {
		return nil, fmt.Errorf("款式的開放環境: %w", err)
	}
	games := map[string]wsconn.Game{}
	// 統計紀錄全部款式共用一份：結算在記憶體儲存的同一個操作內寫進去，不跟著儲存修剪與移除（opsstats）。
	build := cmp.Or(cfg.Build, "dev") // 直接組 Config 的測試沒給
	journal := opsstats.NewJournal(build, 0, clk.Now)
	// 統計（platform/opsmetrics/SPEC.md §2、ADR-0006）：查詢一直在；監聽有 MR_STATS_PORT 才開（預備站接上了的那款），沒有就不開、啟動照常。
	// 在建結算與開前端目錄之前組：監聽組不起來就直接回錯誤，沒有東西要收。
	a.statsSvc = opsstats.NewService(journal, build, clk.Now(), variants(cat))
	var edge netip.Addr
	if cfg.StatsPort != 0 || cfg.GMPort != 0 {
		if edge, err = a.edgeLookup(cfg.EdgeNet); err != nil {
			return nil, fmt.Errorf("找 edge 網段裡自己的位址: %w", err)
		}
	}
	if cfg.StatsPort != 0 {
		a.statsLink, err = newStatsLink(cfg, a.statsSvc, netip.AddrPortFrom(edge, cfg.StatsPort), clk.Now, logger)
		if err = a.excuseExpired(err); err != nil {
			return nil, err
		}
	}
	for _, t := range cat.Titles() {
		store := settle.NewMemory(storeLimit(len(cat.Titles())))
		store.SetJournal(journal)
		var svc *settle.Service
		if svc, err = service(t, cfg.Version, store, clk, journal.Stamp, cfg.TestSeed); err != nil {
			return nil, fmt.Errorf("款式 %s: %w", t.Model.ID, err)
		}
		a.services = append(a.services, svc)
		a.stores[t.Model.ID] = store
		games[t.Model.ID] = svc
		if a.wrapGame != nil {
			games[t.Model.ID] = a.wrapGame(t.Model.ID, svc)
		}
	}
	// GM 監聽（game-rules §18；ADR-0006 決策 2、5、6）：和轉輪同一份儲存（a.stores 只有這個環境載入的款式，其他款式 GM 回內容不合規定）；組不起來就直接回錯誤（同統計監聽），在開前端目錄之前。
	if cfg.GMPort != 0 {
		gmLogger := logger.With("link", "gm")
		var h *gmapi.Handler
		if h, err = newGM(cfg, a.stores, clk.Now, gmLogger); err != nil {
			return nil, err
		}
		a.gmLink, err = newGMLink(cfg, h, netip.AddrPortFrom(edge, cfg.GMPort), clk.Now, gmLogger)
		if err = a.excuseExpired(err); err != nil {
			return nil, err
		}
		if a.gmLink != nil {
			a.gm = h
		}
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
	return a, nil
}

// storeLimit 是開了 n 款時每一款的記憶體儲存上限：平分 memoryLimit，合計不超過它（TestMemoryStoreFitsTheContainer 照這個分法量）。
func storeLimit(n int) int { return memoryLimit / n }

// service 建立一款的結算。第一版只開一個 RTP 版本（裁決 D-2026-12-09-C-01）：version 空字串就用款式的預設版本。
// stamp 給局的時刻並占住到寫完（統計紀錄的 Stamp：完整界線停在還沒寫完的局之前）。
// seed 是 L4 用的固定伺服器種子（config.TestSeed，只在測試模式、綁本機時有）；nil = 每一期都是新的亂數。
func service(t *engine.Title, version string, store settle.Store, clk clock.Clock, stamp func() (time.Time, func()), seed *[32]byte) (*settle.Service, error) {
	c := settle.Config{Effective: version, LineBets: t.LineBets, Fair: fairness{seed: seed}, Store: store, Now: clk.Now, Stamp: stamp}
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

// fairness 把 internal/fair 接成 settle.Fair。seed 非 nil 時每一期都用它（L4 的固定種子），否則每一期都是新的亂數。
type fairness struct{ seed *[32]byte }

func (f fairness) NewSeed() [32]byte {
	if f.seed != nil {
		return *f.seed
	}
	return ids.Seed32()
}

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

// Serve 在公開埠上服務，有設定統計監聽時也開它，直到 ctx 取消（收到訊號），然後優雅關機。
// 統計監聽由 svclink 自己服務：開不起來就不啟動，中途停了只記日誌（後台顯示連不上），不拖垮公開埠。
func (a *App) Serve(ctx context.Context, ln net.Listener) error {
	attrs := append(a.cfg.Masked(), "listen", ln.Addr().String())
	if a.statsLink != nil {
		addr, err := a.statsLink.Start() //nolint:contextcheck // svclink 的監聽不收 context：生命週期由下面的 Shutdown 結束
		if err != nil {
			return fmt.Errorf("開統計監聽: %w", err)
		}
		attrs = append(attrs, "stats_listen", addr.String())
	}
	if a.gmLink != nil {
		addr, err := a.gmLink.Start() //nolint:contextcheck // 同統計監聽：生命週期由關機時的 closeGM 結束
		if err != nil {
			err = fmt.Errorf("開 GM 監聽: %w", err)
			if a.statsLink != nil {
				err = errors.Join(err, a.statsLink.Shutdown(context.WithoutCancel(ctx)))
			}
			return err
		}
		attrs = append(attrs, "gm_listen", addr.String())
	}
	errc := make(chan error, 1)
	go func() { errc <- fmt.Errorf("serve %s: %w", ln.Addr(), a.public.Serve(ln)) }()
	a.logger.InfoContext(ctx, "伺服器啟動", attrs...)
	if len(a.cfg.TrustedProxies) == 0 {
		// 部署在 edge-caddy 後面卻沒設：全站訪客都算成 edge 一個來源，連線上限會讓全站只剩 PerSource 條連線
		a.logger.WarnContext(ctx, "沒有設定受信任的代理（MR_TRUSTED_PROXIES）：來源一律是 TCP 對端；在 edge 後面時全站會算成同一個來源")
	}
	if a.linkExpiry != nil { // 只有過期這一種走得到這裡；其他設錯的在 New 就失敗了。後台與 GM 顯示連不上，換憑據重新部署才恢復
		a.logger.ErrorContext(ctx, "服務連線憑據過期：照常收玩家，統計與 GM 監聽不開", "err", a.linkExpiry, "stats_port", a.cfg.StatsPort, "gm_port", a.cfg.GMPort)
	}
	if a.cfg.GMSkipped != "" { // 正式環境給了 MR_GM_PORT：照設計不開（ADR-0006 決策 5），記下來讓部署的人看得到
		a.logger.WarnContext(ctx, "給了 MR_GM_PORT 但不開 GM 監聽", "reason", a.cfg.GMSkipped)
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
	// 先關 GM 監聽：排空期間不再收調整。記憶體儲存在程序結束時就沒了，GM 收到連不上，不會以為這段時間記上了（game-rules §18）。
	gmErr := a.closeGM(stop)
	err := errors.Join(serveErr, gmErr, a.Shutdown(stop))
	if herr := a.public.Shutdown(stop); herr != nil {
		err = errors.Join(err, fmt.Errorf("http shutdown: %w", herr), a.public.Close())
	}
	if a.statsLink != nil {
		if serr := a.statsLink.Shutdown(stop); serr != nil {
			err = errors.Join(err, fmt.Errorf("關統計監聽: %w", serr))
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

// StatsBackend 是統計監聽背後的查詢。L3 不經監聽、直接呼叫它對帳（零值的 Exclusion，不受營運後台範圍的限制）。
func (a *App) StatsBackend() opsmetrics.Backend { return a.statsSvc }

// StatsLinkOpen 回報統計監聽有沒有組起來（有 MR_STATS_PORT、憑據沒過期才有）。
func (a *App) StatsLinkOpen() bool { return a.statsLink != nil }
