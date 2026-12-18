// Package api 是 GM 後台的 HTTP API：正式帳號與示範登入、玩家查詢、申請、稽核紀錄，以及積分調整、核准、駁回三道寫入指令。
//
// 規則都在 gm.Service：這一層只做身分（權杖換成 gm.Actor）、限流、讀寫 JSON、把錯誤換成代碼。
// 路由、回應與錯誤代碼見 platform/gm/README.md 的「HTTP API」。
package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Service 是 API 用到的 gm.Service 方法；介面定義在使用端，測試可以換掉其中一個。
type Service interface {
	SignIn(ctx context.Context, a gm.Actor) (time.Time, error)
	Do(ctx context.Context, a gm.Actor, c gm.Command) (gm.Result, error)
	Player(ctx context.Context, a gm.Actor, g gm.GameID, p gm.PlayerID) (gm.PlayerView, error)
	Requests(ctx context.Context, a gm.Actor) ([]gm.Request, error)
	AuditLog(ctx context.Context, a gm.Actor, after uint64, limit int) ([]gm.Record, error)
	Dangling(ctx context.Context, a gm.Actor) ([]gm.DanglingIntent, error)
	TakeOver(ctx context.Context, a gm.Actor, id gm.CommandID) (gm.Result, error)
	CloseOut(ctx context.Context, a gm.Actor, c gm.CloseOut) (gm.Result, error)
	Matches(ctx context.Context, a gm.Actor, q gm.MatchQuery) (gm.MatchPage, error)
	Match(ctx context.Context, a gm.Actor, q gm.MatchQuery) (gm.MatchDetail, error)
}

// Game 是一款遊戲在後台的樣子。
type Game struct {
	ID        gm.GameID
	Name      string
	Connected bool              // 調整直接記進遊戲自己的帳本；false 是記在後台的替身帳本，遊戲裡看不到
	Demo      bool              // 示範身分能動這一款（服務的規定 gm.Policy.NoDemo 沒列它）；畫面靠它標遊戲選單，零值是不能動
	Features  []string          // 這一款有哪些功能：points（餘額與調整）、matches（局紀錄查詢）；畫面照它決定有沒有調整按鈕
	Note      string            // 沒有 points 的一款在調整的位置顯示的說明
	Targets   map[string]string // 局紀錄明細裡目標種類的名稱（代號 → 名稱）；沒列的代號畫面照原樣寫
}

// Limits 是積分調整的規定，給畫面顯示用；數值和 gm.Policy 同一份設定。
type Limits struct {
	Threshold int64
	Limit     int64
	Window    time.Duration
	TTL       time.Duration
}

// Config 是 API 的設定。
type Config struct {
	Service Service
	Games   []Game
	Env     Env
	Mode    Mode // 這一份收哪一種身分（MR_GM_MODE 讀成的值）；零值是兩種並存
	Limits  Limits
	Proxies []netip.Addr // 受信任的反向代理：只有它們帶的 X-Real-IP 算數
	Clock   gm.Clock
	Rand    io.Reader    // nil 用 crypto/rand
	Log     *slog.Logger // nil 用 slog.Default()
	// Accounts 是部署注入的正式帳號（ADR-0005 決策 6）。只在本機與預備環境收；正式環境的登入方式另開 ADR。
	Accounts []Account
}

// ErrConfig 是設定不合規定。
var ErrConfig = errors.New("GM API 的設定不合規定")

// API 是 GM 後台的 HTTP 處理者。
type API struct {
	cfg      Config
	log      *slog.Logger
	mux      *http.ServeMux
	sessions *sessions
	accounts map[gm.OperatorID]Account
	reads    sourceRate // 每個來源的全部請求
	logins   sourceRate // 每個來源的登入（示範與正式帳號共用）
	writes   sourceRate // 每個來源的寫入
	global   *limiter   // 全部來源的寫入
	lookups  *limiter   // 每個帳號查局紀錄（每小時）
	draining atomic.Bool
}

// New 檢查設定、建好路由。
func New(cfg Config) (*API, error) {
	if err := check(cfg); err != nil {
		return nil, err
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Reader
	}
	cfg.Games = slices.Clone(cfg.Games)
	for i := range cfg.Games {
		if cfg.Games[i].Features == nil { // 沒寫是只有積分（和遊戲清單的預設相同）
			cfg.Games[i].Features = []string{"points"}
		}
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	reads, rerr := newSourceRate(ReadsPerMinute, time.Minute)
	logins, lerr := newSourceRate(SessionsPerMinute, time.Minute)
	writes, werr := newSourceRate(WritesPerMinute, time.Minute)
	if err := errors.Join(rerr, lerr, werr); err != nil {
		return nil, err
	}
	a := &API{
		cfg: cfg, log: log, sessions: newSessions(), accounts: make(map[gm.OperatorID]Account, len(cfg.Accounts)),
		reads: reads, logins: logins, writes: writes,
		global: newLimiter(WritesGlobalPerMinute, time.Minute), lookups: newLimiter(LookupsPerHour, time.Hour),
	}
	for _, acc := range cfg.Accounts {
		acc.Roles = slices.Clone(acc.Roles)
		a.accounts[acc.ID] = acc
	}
	a.mux = a.routes()
	return a, nil
}

func check(cfg Config) error {
	if cfg.Service == nil || cfg.Clock == nil {
		return fmt.Errorf("沒有服務或時鐘：%w", ErrConfig)
	}
	if _, err := ParseEnv(string(cfg.Env)); err != nil || cfg.Env == "" {
		return fmt.Errorf("環境 %q：%w", cfg.Env, ErrConfig)
	}
	if !cfg.Mode.known() {
		return fmt.Errorf("模式 %q：%w", cfg.Mode, ErrConfig)
	}
	if !cfg.Mode.Official() && len(cfg.Accounts) > 0 {
		return fmt.Errorf("只示範的一份不收正式帳號：%w", ErrConfig)
	}
	seen := map[gm.GameID]bool{}
	for _, g := range cfg.Games {
		if !gm.ValidID(string(g.ID)) || g.Name == "" || seen[g.ID] {
			return fmt.Errorf("遊戲 %q：%w", g.ID, ErrConfig)
		}
		seen[g.ID] = true
	}
	return checkAccounts(cfg.Env, cfg.Accounts)
}

func (a *API) routes() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", a.healthz)
	m.HandleFunc("GET /readyz", a.readyz)
	m.HandleFunc("GET /v1/info", a.open(a.info))
	// 這一份不收的那一種登入不註冊，落到最後一條回 404（驗收 g-gm-split-modes SM3、SM4）。
	if a.cfg.Mode.Demo() {
		m.HandleFunc("GET /v1/demo/personas", a.open(a.personas))
		m.HandleFunc("POST /v1/demo/sessions", a.open(a.login))
	}
	if a.cfg.Mode.Official() {
		m.HandleFunc("POST /v1/sessions", a.open(a.signIn))
	}
	m.HandleFunc("GET /v1/me", a.authed(a.me))
	m.HandleFunc("DELETE /v1/session", a.authed(a.logout))
	m.HandleFunc("GET /v1/players/{game}/{player}", a.authed(a.player))
	m.HandleFunc("GET /v1/requests", a.authed(a.requests))
	m.HandleFunc("GET /v1/audit", a.authed(a.audit))
	m.HandleFunc("GET /v1/audit/dangling", a.authed(a.dangling))
	m.HandleFunc("POST /v1/matches", a.looker(a.matches))
	m.HandleFunc("POST /v1/match", a.looker(a.match))
	m.HandleFunc("POST /v1/adjust", a.writer(a.adjust))
	m.HandleFunc("POST /v1/approve", a.writer(a.approve))
	m.HandleFunc("POST /v1/reject", a.writer(a.reject))
	m.HandleFunc("POST /v1/takeover", a.writer(a.takeOver))
	m.HandleFunc("POST /v1/closeout", a.writer(a.closeOut))
	m.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "not_found") })
	return m
}

// ServeHTTP 加上安全標頭再交給路由。回應只有 JSON：不讓瀏覽器猜型別、不能被嵌進框架、不帶來源網址。
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	a.mux.ServeHTTP(w, r)
}

// Drain 讓就緒檢查回 503：收到停止訊號後呼叫，代理就不再送新的請求進來。
func (a *API) Drain() { a.draining.Store(true) }

// Draining 回報 Drain 之後的狀態。
func (a *API) Draining() bool { return a.draining.Load() }

func (a *API) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) readyz(w http.ResponseWriter, _ *http.Request) {
	if a.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// caller 是請求的來源與（登入後的）身分。
type caller struct {
	ip    netip.Addr
	token string
	sess  session
}

type handler func(w http.ResponseWriter, r *http.Request, c caller)

// open 是不用登入的路由：只算每個來源的請求數。
func (a *API) open(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := caller{ip: clientIP(r.Context(), a.log, r, a.cfg.Proxies)}
		if a.limitedSource(w, a.reads, c.ip) {
			return
		}
		h(w, r, c)
	}
}

// authed 要有效的權杖：沒有、錯的、過期的、登出的一律 401，不分原因。
func (a *API) authed(h handler) http.HandlerFunc {
	return a.open(func(w http.ResponseWriter, r *http.Request, c caller) {
		tok, ok := bearer(r)
		if ok {
			c.sess, ok = a.sessions.lookup(tok, a.cfg.Clock.Now())
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		c.token = tok
		h(w, r, c)
	})
}

// writer 是寫入指令：登入之後才算寫入的額度，沒登入的請求用不掉別人的全體額度。
func (a *API) writer(h handler) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, c caller) {
		if a.limitedSource(w, a.writes, c.ip) || a.limited(w, a.global, "") {
			return
		}
		h(w, r, c)
	})
}

// looker 是查局紀錄：登入之後算這個帳號每小時的額度（LookupsPerHour）。原因放本文、不放網址，所以是 POST。
func (a *API) looker(h handler) http.HandlerFunc {
	return a.authed(func(w http.ResponseWriter, r *http.Request, c caller) {
		if a.limited(w, a.lookups, string(c.sess.actor.ID)+"/"+strconv.FormatBool(c.sess.actor.Demo)) {
			return
		}
		h(w, r, c)
	})
}

// limitedSource 和 limited 在額度用完時回 429 並帶 Retry-After（補回一次額度要的秒數）；前者以來源為鍵，後者以帳號或全體為鍵。
func (a *API) limitedSource(w http.ResponseWriter, s sourceRate, ip netip.Addr) bool {
	if s.rate.Allow(ip, a.cfg.Clock.Now()) {
		return false
	}
	tooMany(w, s.refill)
	return true
}

func (a *API) limited(w http.ResponseWriter, l *limiter, key string) bool {
	if l.allow(key, a.cfg.Clock.Now()) {
		return false
	}
	tooMany(w, l.refill())
	return true
}

func tooMany(w http.ResponseWriter, refill time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int((refill+time.Second-1)/time.Second)))
	fail(w, http.StatusTooManyRequests, "rate_limited")
}
