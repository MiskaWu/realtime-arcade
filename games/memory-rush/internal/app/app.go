// Package app 把各模組組裝成一個可執行的伺服器，並負責優雅關機（backend.md §8）。
// games/memory-rush/cmd/server 只讀設定與訊號；L3 測試直接用這個套件在進程內起整個伺服器。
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
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/api"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gmlookup"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// tokenIssuer 是本遊戲 token 的 iss；和別款共用密鑰時靠它分開（protocol.md §4）。
const tokenIssuer = "memoryrush"

// persistDrain 是關機時等落庫佇列排空的上限（backend.md §8 第 3 步）；等房間打完時會從總期限裡先留下這一段。
const persistDrain = 10 * time.Second

// Store 是 app 需要的持久層（Memory 或 Postgres）。
type Store interface {
	api.Store
	store.Saver
	store.OpsReader
	gmlookup.Reader // GM 監聽的局紀錄查詢（只讀）
	Close()
}

// App 是組裝好的伺服器。
type App struct {
	cfg        config.Config
	logger     *slog.Logger
	clock      clock.Clock
	Registry   *prometheus.Registry
	store      Store
	writer     *store.Writer
	Hub        *room.Hub
	rooms      *trackedRooms // 開房時刻（完整界線的水位）
	fencer     fencer        // 完整界線的寫入登記；nil = 記憶體儲存，不提供界線
	fence      *store.Fence
	match      *match.Manager
	api        *api.Server
	webRoot    *os.Root // 前端目錄；nil 表示不提供靜態檔
	public     *http.Server
	admin      *http.Server
	statsSvc   *opsstats.Service // 統計的查詢；nil = 沒設定 MR_STATS_PORT，統計監聽不開
	statsLink  *svclink.Server   // 統計監聽（platform/svclink＋opsmetrics 外殼）；和 statsSvc 一起有或一起沒有
	gm         *gmlookup.Handler // GM 監聽背後的局紀錄查詢（protocol.md §9）；nil = 沒設定 MR_GM_PORT 或不是預備站，不開
	gmLink     *svclink.Server   // GM 監聽（platform/svclink 的控制範圍）；和 gm 一起有或一起沒有
	edgeLookup EdgeLookup

	killRooms             context.CancelFunc // 強制結束所有房間（只在關機逾時或排空完成後）
	stopFence             context.CancelFunc // 停掉續約（落庫排空之後，接著把自己標成下線）
	matchDone, writerDone chan struct{}
	shutdownOnce          sync.Once
	shutdownErr           error
}

// fencer 是有完整界線的持久層（*store.Postgres）：登記、續約、下線，以及被守門擋下的場數。
type fencer interface {
	store.Fencer
	Fenced() int64
}

// Option 調整組裝（測試用）。
type Option func(*App)

// WithStore 指定持久層，忽略 cfg.DatabaseURL。
func WithStore(s Store) Option { return func(a *App) { a.store = s } }

// New 組裝伺服器；資料庫連不上時回錯誤。
func New(ctx context.Context, cfg config.Config, logger *slog.Logger, clk clock.Clock, build string, opts ...Option) (*App, error) {
	a := &App{cfg: cfg, logger: logger, clock: clk, Registry: prometheus.NewRegistry(), edgeLookup: svclink.EdgeAddr}
	for _, o := range opts {
		o(a)
	}
	a.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	// 每來源上限與簽發器都在開任何東西之前建：設定不合理就啟動失敗，還沒有東西要收。
	conns, guests, err := newSourceLimits(cfg, a.Registry)
	if err != nil {
		return nil, err
	}
	signer, err := session.New(tokenIssuer, cfg.JWTSecret)
	if err != nil {
		return nil, fmt.Errorf("建立 token 簽發器: %w", err)
	}
	// 前端目錄以 os.Root 開：「..」與指到目錄外的符號連結都打不開。開不了就啟動失敗，不默默回 404。
	// 在連資料庫之前開，失敗時沒有東西要收。
	var web fs.FS
	if cfg.WebDir != "" {
		root, err := os.OpenRoot(cfg.WebDir)
		if err != nil {
			return nil, fmt.Errorf("開啟前端目錄: %w", err)
		}
		a.webRoot, web = root, root.FS()
	}
	switch {
	case a.store != nil:
	case cfg.DatabaseURL == "":
		a.store = store.NewMemory()
	default:
		pg, err := store.OpenPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			a.closeWebRoot()
			return nil, fmt.Errorf("open store: %w", err)
		}
		a.store = pg
	}
	// 完整界線（RULES.md）：落庫版在開房與寫場之前先登記；登記不了就不啟動。
	if f, ok := a.store.(fencer); ok {
		if err := f.Register(ctx); err != nil {
			a.Close()
			return nil, fmt.Errorf("完整界線的寫入登記: %w", err)
		}
		a.fencer = f
		a.Registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{
			Name: "mr_ops_fenced_total", Help: "沒過完整界線的寫入守門、統計不讀的場數（RULES.md 完整界線）",
		}, func() float64 { return float64(f.Fenced()) }))
	}
	roomMetrics := room.NewMetrics(a.Registry)
	a.writer = store.NewWriter(a.store, clk, logger, a.Registry)
	a.Hub = room.NewHub(signer, clk, roomMetrics, logger, cfg.AllowedOrigins)
	a.rooms = newTrackedRooms(a.Hub, clk)
	if a.fencer != nil {
		a.fence = store.NewFence(a.fencer, a.opsFloor, clk, logger)
	}
	a.match = match.New(match.Config{
		Wait: cfg.MatchWait, HelloWait: cfg.HelloWait, MaxRooms: cfg.MaxRooms, Clock: clk, Rooms: a.rooms,
		Persister: persister{w: a.writer, logger: logger}, RoomMetrics: roomMetrics, Logger: logger, ServerBuild: build,
		NewID: ids.UUID, NewSeed: func() fairness.Seed { return ids.Seed32() }, NewBotSeed: ids.Uint64,
	}, a.Registry)
	var hash api.HashLookup
	if cfg.TestMode {
		hash = func(ctx context.Context, roomID string, tick uint32) (uint64, bool) {
			r, ok := a.Hub.Get(roomID)
			if !ok {
				return 0, false
			}
			return r.HashAt(ctx, tick)
		}
	}
	// 演練憑證：長度已在設定檢查過，這裡只會因為那條規則改了才失敗。
	drill, keyErr := opsmetrics.NewKeys(cfg.DrillKeys...)
	if keyErr != nil {
		a.Close()
		return nil, fmt.Errorf("演練憑證: %w", keyErr)
	}
	// 演練登入的失敗上限：設定是常數，這裡只會因為那幾個常數改成非正數才失敗。
	drillFails, limitErr := api.NewDrillFails()
	if limitErr != nil {
		a.Close()
		return nil, fmt.Errorf("演練登入: %w", limitErr)
	}
	a.api = api.New(api.Config{
		Signer: signer, Matcher: a.match, Store: a.store, WS: http.HandlerFunc(a.Hub.ServeWS), Hash: hash,
		Web: web, Guests: guests, Conns: conns, Clock: clk, Logger: logger,
		Proxies: cfg.TrustedProxies, Drill: drill, DrillFails: drillFails,
	})
	a.public = &http.Server{Handler: a.api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	a.admin = &http.Server{Handler: a.adminHandler(), ReadHeaderTimeout: 5 * time.Second}
	// 統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）：有 MR_STATS_PORT 才開（預備站接上了的那款），沒有就不開、啟動照常。
	if cfg.StatsPort != 0 {
		if err := a.newStats(cfg, build, clk, logger); err != nil {
			a.Close()
			return nil, err
		}
	} else {
		logger.WarnContext(ctx, "沒有設定 MR_STATS_PORT，統計監聽不開")
	}
	// GM 監聽（protocol.md §9、ADR-0006 決策 5）：有 MR_GM_PORT、而且 MR_STAGE=next 才開（讀設定時已判斷）；給了卻不開時記原因。
	switch {
	case cfg.GMPort != 0:
		if err := a.newGM(cfg, logger.With("link", "gm")); err != nil {
			a.Close()
			return nil, err
		}
	case cfg.GMSkipped != "":
		logger.WarnContext(ctx, "給了 MR_GM_PORT 但不開 GM 監聽", "reason", cfg.GMSkipped)
	}
	return a, nil
}

func (a *App) adminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(a.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

// Handler 是公開埠的路由。
func (a *App) Handler() http.Handler { return a.public.Handler }

// AdminHandler 是管理埠的路由（/metrics、/debug/pprof）。
func (a *App) AdminHandler() http.Handler { return a.admin.Handler }

// StatsBackend 是統計監聽背後的查詢；沒設定 MR_STATS_PORT 時是 nil。L3 在 synctest 裡不能開真的監聽，直接呼叫它。
func (a *App) StatsBackend() opsmetrics.Backend {
	if a.statsSvc == nil {
		return nil
	}
	return a.statsSvc
}

// newStats 組統計的查詢與監聽；監聽綁在自己在 edge 網段的位址。
func (a *App) newStats(cfg config.Config, build string, clk clock.Clock, logger *slog.Logger) error {
	edge, err := a.edgeLookup(cfg.EdgeNet)
	if err != nil {
		return fmt.Errorf("找 edge 網段裡自己的位址: %w", err)
	}
	svc := opsstats.NewService(a.store, build, clk.Now())
	link, err := newStatsLink(cfg, svc, netip.AddrPortFrom(edge, cfg.StatsPort), clk.Now, logger)
	if err != nil {
		return err
	}
	a.statsSvc, a.statsLink = svc, link
	return nil
}

// ErrBindAddr 表示管理埠實際綁到的位址不是本機或私有網段（例如所有介面）。
var ErrBindAddr = errors.New("管理埠只能綁本機或私有網段")

// checkBound 驗管理埠實際綁到的位址。設定只收 IP 字面值或 localhost，這裡是雙保險：
// localhost 解析到別處、或日後有別的開埠路徑，都在開始服務之前擋下（docs/backend.md §3）。
func checkBound(a net.Addr) error {
	tcp, ok := a.(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("%w：%s 不是 TCP 位址", ErrBindAddr, a)
	}
	ip, ok := netip.AddrFromSlice(tcp.IP)
	if !ok || !config.InternalHost(ip) {
		return fmt.Errorf("%w：實際綁在 %s", ErrBindAddr, a)
	}
	return nil
}

// Start 啟動背景工作（配對、落庫）。之後必須呼叫 Shutdown。
func (a *App) Start(ctx context.Context) {
	// 房間的生命週期只在強制關機時結束；收到訊號只是開始排空。
	roomsCtx, kill := context.WithCancel(context.WithoutCancel(ctx))
	a.killRooms = kill
	a.matchDone, a.writerDone = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(a.matchDone)
		a.match.Run(roomsCtx)
	}()
	go func() {
		defer close(a.writerDone)
		a.writer.Run(roomsCtx)
	}()
	fenceCtx, stopFence := context.WithCancel(context.WithoutCancel(ctx))
	a.stopFence = stopFence
	if a.fence != nil {
		go a.fence.Run(fenceCtx)
	}
}

// opsFloor 是這個行程還在打或還沒寫完的場最早的歸屬時刻，和「現在」較早的一個（毫秒）。
// 先問房間、再問落庫器：房間離開登錄表之前已把結果交給落庫器（trackedRooms.floor）。
func (a *App) opsFloor() int64 {
	f := a.rooms.floor()
	if w, ok := a.writer.Floor(); ok {
		f = min(f, w)
	}
	return f
}

// Serve 在公開埠與管理埠上服務，有設定統計監聽與 GM 監聽時也開它們，直到 ctx 取消（收到訊號）後依 backend.md §8 優雅關機。
// 公開埠或管理埠結束都開始關機。兩個內部監聽由 svclink 自己服務：開不起來就不啟動，中途停了只記日誌（後台顯示連不上）。
// 關機時 GM 監聽最先關（排空房間之前），統計監聽在最後一步和公開埠、管理埠一起關。
func (a *App) Serve(ctx context.Context, public, admin net.Listener) error {
	if err := checkBound(admin.Addr()); err != nil {
		return err
	}
	attrs := append(a.cfg.Masked(), "public", public.Addr().String(), "admin", admin.Addr().String())
	if a.statsLink != nil {
		addr, err := a.statsLink.Start() //nolint:contextcheck // svclink 的監聽不收 context：生命週期由下面的 Shutdown 結束
		if err != nil {
			a.Close() // 和 New 失敗時一樣收掉連線池與前端目錄：呼叫端拿到錯誤就結束，不會再呼叫 Shutdown
			return fmt.Errorf("開統計監聽: %w", err)
		}
		attrs = append(attrs, "stats", addr.String())
	}
	if a.gmLink != nil {
		addr, err := a.gmLink.Start() //nolint:contextcheck // 同統計監聽：生命週期由關機時的 closeGM 結束
		if err != nil {
			err = fmt.Errorf("開 GM 監聽: %w", err)
			if a.statsLink != nil {
				err = errors.Join(err, a.statsLink.Shutdown(context.WithoutCancel(ctx)))
			}
			a.Close()
			return err
		}
		attrs = append(attrs, "gm", addr.String())
	}
	a.Start(ctx)
	errc := make(chan error, 2)
	go func() { errc <- serve(a.public, public) }()
	go func() { errc <- serve(a.admin, admin) }()
	a.logger.InfoContext(ctx, "伺服器啟動", attrs...)

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errc:
		a.logger.ErrorContext(ctx, "listener 結束，開始關機", "err", serveErr)
	}
	// 第 1–4 步共用一個總期限（backend.md §8 第 5 步）。
	total, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	// GM 監聽最先關（protocol.md §9）：只讀、沒有寫到一半的東西，不必陪房間排空。
	gmErr := a.closeGM(total)
	err := errors.Join(gmErr, a.Shutdown(total))
	// 4. 關 HTTP 與連線池；期限到了就強制關。
	err = errors.Join(serveErr, err, closeHTTP(total, a.public), closeHTTP(total, a.admin))
	if a.statsLink != nil {
		if serr := a.statsLink.Shutdown(total); serr != nil {
			err = errors.Join(err, fmt.Errorf("關統計監聽: %w", serr))
		}
	}
	a.Close()
	a.logger.InfoContext(ctx, "關機完成")
	return err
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

// Shutdown 執行 backend.md §8 的第 1–3 步：停止配對、等房間打完（逾時強制關）、排空落庫佇列。
// 公開埠在這段期間保持開著，讓斷線玩家能重連回進行中的房間。重複呼叫回傳第一次的結果。
// 全部步驟共用 MR_SHUTDOWN_TIMEOUT 這一個總期限（ctx 若有更早的期限就用 ctx 的）。
func (a *App) Shutdown(ctx context.Context) error {
	a.shutdownOnce.Do(func() { a.shutdownErr = a.shutdown(ctx) })
	return a.shutdownErr
}

func (a *App) shutdown(ctx context.Context) error {
	total, cancel := context.WithTimeout(ctx, a.cfg.ShutdownTimeout)
	defer cancel()
	a.api.Drain()
	a.match.Drain()
	var errs []error
	// 配對確認不再開房之後才開始等房間，新房間的登錄不會和等待競爭。
	select {
	case <-a.match.Drained():
	case <-total.Done():
		errs = append(errs, fmt.Errorf("match drain: %w", total.Err()))
	}
	a.logger.InfoContext(ctx, "開始排空", "rooms", a.Hub.Count())

	// 2. 等房間打完；總期限裡先留下排空落庫的時間。
	end, _ := total.Deadline()
	rooms, cancelRooms := context.WithDeadline(total, end.Add(-persistDrain))
	defer cancelRooms()
	if err := a.Hub.Wait(rooms); err != nil {
		a.logger.ErrorContext(ctx, "關機期限內房間未打完，強制關閉", "rooms", a.Hub.Count())
		a.killRooms() // 房間對剩餘連線送 SHUTTING_DOWN 並以 1001 關線
		errs = append(errs, fmt.Errorf("rooms: %w", err))
		if werr := a.Hub.Wait(total); werr != nil {
			errs = append(errs, fmt.Errorf("rooms after kill: %w", werr))
		}
	}

	// 3. 排空落庫佇列：最多 persistDrain，也不超過總期限。
	a.writer.Close()
	drain, cancelDrain := context.WithTimeout(total, persistDrain)
	defer cancelDrain()
	if err := a.writer.Wait(drain); err != nil {
		a.logger.ErrorContext(ctx, "落庫佇列未在期限內排空", "unpersisted", a.writer.Pending())
		errs = append(errs, err)
	}
	// 落庫排空之後把自己標成下線：界線不必等租約過期（沒寫完的場本來就不會再寫）。
	if a.stopFence != nil {
		a.stopFence()
	}
	if a.fencer != nil {
		if err := a.fencer.Retire(context.WithoutCancel(ctx)); err != nil {
			a.logger.WarnContext(ctx, "寫入登記標成下線失敗，界線等租約過期", "err", err)
		}
	}
	a.killRooms()
	select {
	case <-a.matchDone:
	case <-total.Done():
		errs = append(errs, fmt.Errorf("match manager: %w", total.Err()))
	}
	return errors.Join(errs...)
}

// Close 關閉連線池與前端目錄；在 HTTP 伺服器關閉之後呼叫。
func (a *App) Close() {
	a.store.Close()
	a.closeWebRoot()
}

func (a *App) closeWebRoot() {
	if a.webRoot != nil {
		_ = a.webRoot.Close() // 唯讀目錄，關閉失敗沒有資料會遺失
	}
}

// persister 把房間的局終結果轉成 store.Match 交給落庫器（room 不 import store）。
type persister struct {
	w      *store.Writer
	logger *slog.Logger
}

// Enqueue 由房間在 actor 裡呼叫，沒有請求範圍的 ctx；編碼失敗的日誌用背景 ctx。
func (p persister) Enqueue(o *room.Outcome) bool {
	return p.w.Enqueue(p.record(context.Background(), o))
}

func (p persister) SaveNow(ctx context.Context, o *room.Outcome) error {
	if err := p.w.SaveNow(ctx, p.record(ctx, o)); err != nil {
		return fmt.Errorf("persist outcome: %w", err)
	}
	return nil
}

func (p persister) record(ctx context.Context, o *room.Outcome) *store.Match {
	rec := &store.Match{
		ID: o.MatchID, RulesVersion: rules.RulesVersion, Seed: o.Seed, Commit: o.Commit, FinalHash: o.FinalHash,
		StartedAt: o.StartedAt, EndedAt: o.EndedAt, Ops: o.Ops,
	}
	for i, r := range o.Results {
		rec.Players[i] = store.MatchPlayer{
			Seat: r.Seat, PlayerID: o.Seats[r.Seat].PlayerID, Score: r.Score, Chips: r.Chips, Wagered: r.Wagered, PaidOut: r.PaidOut,
		}
	}
	if o.Replay != nil {
		log, err1 := proto.Marshal(o.Replay)
		res, err2 := proto.Marshal(o.Result)
		if err := errors.Join(err1, err2); err != nil {
			p.logger.ErrorContext(ctx, "編碼重播失敗，只存結果", "match_id", o.MatchID, "err", err)
		} else {
			rec.Replay, rec.Result = log, res
		}
	}
	return rec
}
