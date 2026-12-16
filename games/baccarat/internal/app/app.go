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
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/api"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// tokenIssuer 是登入憑證的簽發者（platform/session）：各款遊戲可能共用同一把密鑰，靠它分開，別款簽的憑證在這裡驗不過。
const tokenIssuer = "baccarat"

// guestSources 是訪客登入限流表最多記幾個來源（protocol.md §5.3；量過 1 萬筆約 2 MiB）。
const guestSources = 10_000

// tableID 是一張牌桌的桌號：種類（t1 真人桌、d1 演練桌）加啟動時的隨機碼。局號由桌號加流水號組成：
// 帳本在記憶體裡，重啟後流水號從頭算，局號仍不能和上一次的重複；兩張桌共用帳本，局號也不能互撞。
func tableID(kind string) string { return kind + "-" + ids.UUID()[:8] }

// room 是一張牌桌與它結束的原因。
type room struct {
	name  string // 指標與日誌的 room 標籤：human、drill
	table *table.Table
	err   chan error // 容量 1：牌桌結束的原因
}

// App 是組裝好的伺服器。
type App struct {
	cfg    config.Config
	logger *slog.Logger
	// rooms 是牌桌：真人桌一定有，有演練憑證時另有演練桌（演練與真人不同房，platform/opsmetrics/SPEC.md §9）。
	// 兩張桌共用帳本與統計紀錄，座位各算各的。
	rooms   []*room
	api     *api.Server
	webRoot *os.Root // 前端目錄；nil 表示不提供靜態檔
	public  *http.Server
	admin   *http.Server
	conns   *sourcelimit.Conns // /v1/ws 的每來源連線上限（protocol.md §5.3）
	clock   clock.Clock

	// 營運統計（RULES.md「營運統計」）：statsSvc 是監聽背後的查詢，nil = 沒設定 MR_STATS_PORT，不開；
	// statsLink 是 svclink 監聽，Serve 開始服務前才開（startStats）。
	statsSvc   *opsstats.Service
	statsLink  *svclink.Server
	edgeLookup EdgeLookup

	// GM 監聽（RULES.md「GM 調整」）：gm 是監聽背後的兩個端點，nil = 沒設定 MR_GM_PORT 或正式環境，不開；
	// gmLink 是 svclink 監聽，Serve 開始服務前才開（startGM）。
	gm     *gmapi.Handler
	gmLink *svclink.Server

	stopTables context.CancelFunc
	down       chan struct{} // 任何一張桌結束就關閉（只會是 panic）：/readyz 從此回 503，Serve 跟著關機
	downOnce   sync.Once
}

// New 組裝伺服器。
func New(ctx context.Context, cfg config.Config, logger *slog.Logger, clk clock.Clock, build string, opts ...Option) (*App, error) {
	// 同一區塊的座位上限（table.md §1、§3）：設定沒給用規格值；上界是全桌座位數（座位數定義在牌桌，設定只檢查正整數）
	perBlock := table.SeatsPerBlock
	if cfg.SeatsPerBlock != 0 {
		perBlock = cfg.SeatsPerBlock
	}
	if perBlock < 1 || perBlock > table.Seats {
		return nil, fmt.Errorf("MR_SEATS_PER_BLOCK 要是 1 到全桌座位數 %d 的整數: %w", table.Seats, config.ErrInvalid)
	}
	a := &App{cfg: cfg, logger: logger, clock: clk, edgeLookup: svclink.EdgeAddr, down: make(chan struct{})}
	for _, o := range opts {
		o(a)
	}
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
	signer, err := session.New(tokenIssuer, cfg.JWTSecret)
	if err != nil {
		return nil, fmt.Errorf("建立登入憑證的簽發器: %w", err)
	}
	// 每來源上限（protocol.md §5.3，#114 P-01）：連線在升級之前就擋，登入限流以同一種來源為鍵（IPv6 一個 /64）、表有上界
	conns, err := sourcelimit.NewConns(sourcelimit.ConnConfig(cfg.Conn))
	if err != nil {
		return nil, fmt.Errorf("建立每來源的連線上限: %w", err)
	}
	guests, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: cfg.GuestPerMin, Per: time.Minute, MaxKeys: guestSources})
	if err != nil {
		return nil, fmt.Errorf("建立訪客登入的限流: %w", err)
	}
	// 演練登入的失敗上限（platform/opsmetrics/SPEC.md §3）：數值是常數，這裡只會因為那幾個常數改成非正數才失敗。
	drillFails, err := api.NewDrillFails()
	if err != nil {
		return nil, fmt.Errorf("演練登入: %w", err)
	}
	a.conns = conns
	registerSourceLimit(reg, conns, guests, drillFails)
	if len(cfg.TrustedProxies) == 0 && !cfg.TestMode {
		// 部署在 edge-caddy 後面卻沒設：全站訪客都算成 edge 一個來源，連線上限會讓全站只剩 PerSource 條連線
		logger.WarnContext(ctx, "沒有設定受信任的代理（MR_TRUSTED_PROXIES）：來源一律是 TCP 對端；在 edge 後面時全站會算成同一個來源")
	}
	led := ledger.NewMemory()
	registerLedger(reg, led)
	// 營運統計：帳本與牌桌各寫自己那一份到同一份統計紀錄（opsstats）。沒設定 MR_STATS_PORT 就不記，不花那 12 MiB。
	// 監聽（svclink＋opsmetrics 外殼：營運金鑰、範圍、同時查詢的名額）在 Serve 開始服務前才開。
	var stats table.Stats
	if cfg.StatsPort != 0 {
		journal := opsstats.NewJournal(build, 0, clk.Now, opsstats.FromPlayerID{})
		led.SetJournal(journal)
		stats = journal
		a.statsSvc = opsstats.NewService(journal, build, clk.Now())
	} else {
		logger.WarnContext(ctx, "沒有設定 MR_STATS_PORT，統計監聽不開")
	}
	// GM 監聽（ADR-0006 決策 2、5、6）：和牌桌同一本帳；上限每個行程一份，設定在讀設定時已驗過天花板。
	switch {
	case cfg.GMPort != 0:
		caps, capsErr := gmapi.NewCaps(cfg.GMCapPerAdjust, cfg.GMCapPerWindow, clk.Now)
		if capsErr != nil {
			return nil, fmt.Errorf("GM 調整的上限: %w", capsErr)
		}
		a.gm = gmapi.New(led, caps, logger.With("link", "gm"))
	case cfg.GMSkipped != "":
		logger.WarnContext(ctx, "給了 MR_GM_PORT 但不開 GM 監聽", "reason", cfg.GMSkipped)
	}
	// 每張桌的指標帶 room 標籤（同名指標不能註冊兩次）；收不收一位玩家看玩家編號：演練 bot 只進演練桌、其他人只進真人桌。
	// 同一區塊的座位上限只給真人桌：演練桌只收演練憑證，演練 bot 都從同一台機器連（table.md §1）。
	open := func(name, kind string, admit func(ledger.PlayerID) bool, perBlock int) *table.Table {
		r := &room{name: name, err: make(chan error, 1), table: table.New(table.Config{
			ID: tableID(kind), Ledger: led, NewSeed: func() fairness.Seed { return ids.Seed32() }, Signer: signer, Clock: clk,
			Metrics: table.NewMetrics(prometheus.WrapRegistererWith(prometheus.Labels{"room": name}, reg)),
			Logger:  logger.With("room", name), ServerBuild: build, Origins: cfg.AllowedOrigins, Stats: stats, Admit: admit,
			SeatsPerBlock: perBlock,
		})}
		a.rooms = append(a.rooms, r)
		return r.table
	}
	humans := open("human", "t1", func(p ledger.PlayerID) bool { return !drill.Of(string(p)).Bot }, perBlock)
	// 演練登入（platform/opsmetrics/SPEC.md §3）：有演練憑證才開，比對方式與營運金鑰相同；開了就有演練桌（§9）。
	var (
		drillKeys *opsmetrics.Keys
		drillWS   http.Handler
	)
	if len(cfg.DrillKeys) > 0 {
		if drillKeys, err = opsmetrics.NewKeys(cfg.DrillKeys...); err != nil {
			return nil, fmt.Errorf("演練憑證: %w", err)
		}
		drillWS = open("drill", "d1", func(p ledger.PlayerID) bool { return drill.Of(string(p)).Bot }, 0)
	}
	a.api = api.New(api.Config{
		Signer: signer, WS: humans, DrillWS: drillWS, Down: a.down, Web: web, Clock: clk, Logger: logger,
		Guests: guests, Conns: conns, Proxies: cfg.TrustedProxies, Drill: drillKeys, DrillFails: drillFails,
	})
	a.public = &http.Server{Handler: a.api.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	a.admin = &http.Server{Handler: adminHandler(reg), ReadHeaderTimeout: 5 * time.Second}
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
		counter("baccarat_ledger_busy_adjust_keys_total", "一小時內的新 GM 鍵到了上限而拒絕的 GM 調整數（GM 收到結果不明，稍後重送）",
			func(s ledger.Stats) int64 { return s.BusyAdjustKeys }),
	)
}

// registerSourceLimit 把每來源上限的計數接成指標（protocol.md §5.3）：拒絕依原因、擠掉依範圍分開。
// rejected_total{reason="block_sources"} 變多表示有人灌，或某個區塊（/24、/48）的人多到該調高上限。
// 演練登入的失敗表另外三個：drill_login_limited_total 變多表示有人在猜演練憑證。
func registerSourceLimit(reg prometheus.Registerer, conns *sourcelimit.Conns, guests, drillFails *sourcelimit.Rate) {
	gauge := func(name, help string, get func(sourcelimit.ConnStats) int) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 { return float64(get(conns.Stats())) })
	}
	count := func(name, help string, labels prometheus.Labels, get func(sourcelimit.ConnStats) uint64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help, ConstLabels: labels},
			func() float64 { return float64(get(conns.Stats())) })
	}
	const rejected, evicted = "baccarat_sourcelimit_rejected_total", "baccarat_sourcelimit_evicted_total"
	const rejectedHelp, evictedHelp = "每來源上限拒絕的連線（升級之前或握手完成時）", "還沒完成握手就被擠掉的連線"
	reg.MustRegister(
		gauge("baccarat_sourcelimit_sources", "有完成握手的連線的來源數", func(s sourcelimit.ConnStats) int { return s.Sources }),
		gauge("baccarat_sourcelimit_blocks", "有連線的區塊數", func(s sourcelimit.ConnStats) int { return s.Blocks }),
		gauge("baccarat_sourcelimit_conns", "連線數（含被擠掉或被拒、還沒釋放的）", func(s sourcelimit.ConnStats) int { return s.Conns }),
		gauge("baccarat_sourcelimit_pending", "還沒完成握手的連線數", func(s sourcelimit.ConnStats) int { return s.Pending }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "per_source"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedPerSource }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "block_sources"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedBlockSources }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "sources"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedSources }),
		count(rejected, rejectedHelp, prometheus.Labels{"reason": "conns"}, func(s sourcelimit.ConnStats) uint64 { return s.RejectedConns }),
		count(evicted, evictedHelp, prometheus.Labels{"scope": "block"}, func(s sourcelimit.ConnStats) uint64 { return s.EvictedBlockPending }),
		count(evicted, evictedHelp, prometheus.Labels{"scope": "global"}, func(s sourcelimit.ConnStats) uint64 { return s.EvictedPending }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "baccarat_guest_login_sources", Help: "訪客登入限流表裡的來源數"},
			func() float64 { return float64(guests.Stats().Keys) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "baccarat_guest_login_limited_total", Help: "訪客登入被限流擋下的次數"},
			func() float64 { return float64(guests.Stats().Limited) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "baccarat_guest_login_dropped_total", Help: "限流表滿了、擠掉還沒補滿的來源的次數"},
			func() float64 { return float64(guests.Stats().Dropped) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "baccarat_drill_login_fail_sources", Help: "演練登入失敗表裡的來源數"},
			func() float64 { return float64(drillFails.Stats().Keys) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "baccarat_drill_login_limited_total", Help: "演練登入失敗到上限、被擋下的次數"},
			func() float64 { return float64(drillFails.Stats().Limited) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "baccarat_drill_login_dropped_total", Help: "演練登入失敗表滿了、擠掉還沒補滿的來源的次數"},
			func() float64 { return float64(drillFails.Stats().Dropped) }),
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

// Start 啟動每張牌桌。之後必須呼叫 Shutdown。
func (a *App) Start(ctx context.Context) {
	// 牌桌不跟著 ctx 結束：收到訊號只是開始排空，要先打完這一局。
	tctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	a.stopTables = stop
	for _, r := range a.rooms {
		go func() { r.err <- r.table.Run(tctx) }()
		// 在這裡才等：沒有 Start 的 App（單元測試）不留下等不完的 goroutine。關機時每張桌都會結束，這個也跟著結束。
		go func() {
			<-r.table.Done()
			a.downOnce.Do(func() { close(a.down) })
		}()
	}
}

// StatsBackend 是統計監聽背後的查詢；沒設定 MR_STATS_PORT 時是 nil。L3 在 synctest 裡不能開真的監聽，直接呼叫它。
func (a *App) StatsBackend() opsmetrics.Backend {
	if a.statsSvc == nil {
		return nil
	}
	return a.statsSvc
}

// Listeners 是 Serve 要服務的埠：公開埠與管理埠。統計與 GM 的監聽由 svclink 自己開（綁在 edge 網段裡自己的位址）。
type Listeners struct {
	Public, Admin net.Listener
}

// ErrBindAddr 表示管理埠實際綁到的位址不是本機或私有網段（例如所有介面）。
var ErrBindAddr = errors.New("管理埠只能綁本機或私有網段")

// Serve 在各個 listener 上服務，直到 ctx 取消（收到訊號）或牌桌出錯，然後優雅關機。
// 有設定統計、GM 時先開它們的監聽：開不起來就不開始服務（不帶著打不通的監聽跑）；中途停了只記日誌，對方顯示連不上。
func (a *App) Serve(ctx context.Context, l Listeners) error {
	if err := checkBound(l.Admin.Addr()); err != nil {
		return err
	}
	attrs := append(a.cfg.Masked(), "public", l.Public.Addr().String(), "admin", l.Admin.Addr().String())
	stats, err := a.startStats() //nolint:contextcheck // svclink 的監聽不收 context：生命週期由關機時的 closeStats 結束
	if err != nil {
		return err
	}
	if stats != "" {
		attrs = append(attrs, "stats", stats)
	}
	gm, err := a.startGM() //nolint:contextcheck // 同統計監聽：生命週期由關機時的 closeGM 結束
	if err != nil {
		return errors.Join(err, a.closeStats(context.WithoutCancel(ctx)))
	}
	if gm != "" {
		attrs = append(attrs, "gm", gm)
	}
	a.Start(ctx)
	errc := make(chan error, 2)
	go func() { errc <- serve(a.public, l.Public) }()
	go func() { errc <- serve(a.admin, l.Admin) }()
	a.logger.InfoContext(ctx, "伺服器啟動", attrs...)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	case <-a.down: // 牌桌只會因為 panic 提早結束：任何一張桌結束，整個程序跟著結束，由平台重啟
	}
	total, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	// 先關 GM 監聽：排空期間不再收調整。記憶體帳本在程序結束時就沒了，GM 收到連不上，不會以為這段時間記上了。
	gmErr := a.closeGM(total)
	err = errors.Join(runErr, gmErr, a.Shutdown(total), closeHTTP(total, a.public), closeHTTP(total, a.admin), a.closeStats(total))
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
	for _, r := range a.rooms { // 每張桌同時開始排空，共用同一個期限
		r.table.Drain()
	}
	var err error
	for _, r := range a.rooms {
		select {
		case <-r.table.Drained():
		case <-r.table.Done():
		case <-ctx.Done():
			err = errors.Join(err, fmt.Errorf("%s 桌沒在期限內打完: %w", r.name, ctx.Err()))
		}
	}
	a.stopTables()
	for _, r := range a.rooms {
		<-r.table.Done()
	}
	// 牌桌停了，各連線還在送最後一局的結果與關線；不等就返回，程序結束時那些結果跟著消失（lessons L-804）。
	for _, r := range a.rooms {
		select {
		case <-r.table.Idle():
		case <-ctx.Done():
			err = errors.Join(err, fmt.Errorf("%s 桌的連線沒在期限內送完: %w", r.name, ctx.Err()))
		}
	}
	for _, r := range a.rooms {
		err = errors.Join(err, <-r.err)
	}
	return err
}

// checkBound 驗管理埠實際綁到的位址。設定只收 IP 字面值或 localhost，這裡是第二道：
// localhost 解析到別處、或日後有別的開埠路徑，都在開始服務之前擋下（lessons L-805）。
func checkBound(addr net.Addr) error {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("%w：%s 不是 TCP 位址", ErrBindAddr, addr)
	}
	ip, ok := netip.AddrFromSlice(tcp.IP)
	if !ok || !config.InternalHost(ip) {
		return fmt.Errorf("%w：實際綁在 %s", ErrBindAddr, addr)
	}
	return nil
}

// closeStats 關統計監聽（沒開就什麼都不做）。
func (a *App) closeStats(ctx context.Context) error {
	if a.statsLink == nil {
		return nil
	}
	if err := a.statsLink.Shutdown(ctx); err != nil {
		return fmt.Errorf("關統計監聽: %w", err)
	}
	return nil
}

func closeHTTP(ctx context.Context, s *http.Server) error {
	if s == nil {
		return nil
	}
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
