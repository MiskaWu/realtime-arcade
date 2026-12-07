package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// Config 是壓測參數。
type Config struct {
	Base       string        // 公開埠，例如 http://127.0.0.1:8080
	Admin      string        // 管理埠，例如 http://127.0.0.1:9090
	StepRooms  int           // 每一階加幾房
	StepEvery  time.Duration // 每一階的長度（建議 > 一局 93 秒，才量得到整局）
	Warmup     time.Duration // 每一階開始後多久才開始量
	Duration   time.Duration // 總長上限
	MaxTickP99 time.Duration // 超過就停（預設 10 ms）
	Commit     string
	Command    string
	Logger     *slog.Logger
}

// Step 是一階的量測結果。
type Step struct {
	TargetRooms      int     `json:"target_rooms"`
	RoomsActive      float64 `json:"rooms_active"`
	Connections      float64 `json:"connections"`
	TickP50Ms        float64 `json:"tick_p50_ms"`
	TickP99Ms        float64 `json:"tick_p99_ms"`
	LatenessP99Ms    float64 `json:"tick_lateness_p99_ms"`
	PersistP99Ms     float64 `json:"persist_p99_ms"`
	DownBytesPerSec  float64 `json:"downstream_bytes_per_client_per_sec"`
	RSSBytes         float64 `json:"rss_bytes"`
	Goroutines       float64 `json:"goroutines"`
	SessionErrors    int64   `json:"session_errors"`
	LoginRetries     int64   `json:"login_retries"` // 伺服器端暫時錯誤後重試成功或仍失敗的次數；最後仍失敗才算進 session_errors
	FireRejected     int64   `json:"fire_rejected"`
	RoundsCompleted  int64   `json:"rounds_completed"`
	WindowSeconds    float64 `json:"window_seconds"`
	TickSamples      float64 `json:"tick_samples"`
	SlowConsumerKick float64 `json:"slow_consumer_kicks"`
}

// Env 是量測環境（憲法第 8 條）。
type Env struct {
	CPU       string `json:"cpu"`
	Cores     int    `json:"cores"`
	OS        string `json:"os"`
	Go        string `json:"go"`
	Commit    string `json:"commit"`
	Command   string `json:"command"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
	Note      string `json:"note"`
}

// Result 是結果檔的內容。
type Result struct {
	Schema           int              `json:"schema"`
	Env              Env              `json:"env"`
	Params           Config           `json:"params"`
	Steps            []Step           `json:"steps"`
	MaxRoomsOK       float64          `json:"max_rooms_ok"`
	MaxConnectionsOK float64          `json:"max_connections_ok"`
	StopReason       string           `json:"stop_reason"`
	MemPerRoomBytes  float64          `json:"mem_per_room_bytes"`
	ErrorKinds       map[string]int64 `json:"error_kinds,omitempty"` // 整次壓測的錯誤分類（login／join／play: 訊息）
}

// MarshalJSON 只輸出可重現的參數（不含 Logger）。
func (c Config) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, `{"step_rooms":%d,"step_every":%q,"warmup":%q,"duration":%q,"max_tick_p99":%q}`,
		c.StepRooms, c.StepEvery, c.Warmup, c.Duration, c.MaxTickP99), nil
}

// counters 是所有 bot 共用的計數；錯誤另依「哪一步、什麼錯」分類，寫進結果檔，停下來時才查得到原因。
type counters struct {
	errors, rejected, rounds, loginRetries atomic.Int64

	mu    sync.Mutex
	kinds map[string]int64
}

// addrPattern 是錯誤訊息裡的連線位址（IPv4 或方括號的 IPv6，加埠號）。每條連線的來源埠都不同，
// 不拿掉的話同一種錯誤會拆成好幾類。
var addrPattern = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}:\d+|\[[0-9a-fA-F:.]+\]:\d+`)

func (c *counters) fail(stage string, err error) {
	c.errors.Add(1)
	msg := addrPattern.ReplaceAllString(err.Error(), "<位址>")
	if len(msg) > 160 {
		msg = strings.ToValidUTF8(msg[:160], "") // 按位元組截斷可能切開中文字，切壞的尾巴丟掉
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kinds == nil {
		c.kinds = map[string]int64{}
	}
	c.kinds[stage+": "+msg]++
}

func (c *counters) errorKinds() map[string]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int64, len(c.kinds))
	for k, v := range c.kinds {
		out[k] = v
	}
	return out
}

// Run 逐階加房，每階量一次，直到 tick p99 超標、有錯誤或時間到。
func Run(ctx context.Context, cfg Config) (*Result, error) {
	if cfg.MaxTickP99 == 0 {
		cfg.MaxTickP99 = 10 * time.Millisecond
	}
	res := &Result{Schema: 1, Params: cfg, Env: env(cfg)}
	res.Env.StartedAt = time.Now().Format(time.RFC3339) //nolint:forbidigo // 量測工具
	ctx, cancel := context.WithTimeout(ctx, cfg.Duration)
	defer cancel()
	var (
		wg  sync.WaitGroup
		cnt counters
		cli = &botclient.Client{Base: cfg.Base}
	)
	defer func() {
		cancel()
		wg.Wait()
	}()
	fast := botai.Config{MinGap: 4, MaxGap: 4, Bet: 1, Jitter: 24} // 全速：每 4 tick 一發（冷卻上限）
	target, bots := 0, 0
	var lastRSS, lastRooms float64
	for step := 0; ; step++ {
		// 錯誤從這一階開 bot 之前就開始數：登入、配對失敗多半發生在暖身期內，不能落在量測窗外。
		e0, l0 := cnt.errors.Load(), cnt.loginRetries.Load()
		for range cfg.StepRooms * 4 {
			bots++
			n := bots
			wg.Go(func() { botLoop(ctx, cli, fmt.Sprintf("load-%d", n), uint64(n), fast, &cnt) })
		}
		target = (step + 1) * cfg.StepRooms
		if !sleep(ctx, cfg.Warmup) {
			res.StopReason = "duration"
			break
		}
		before, err := scrape(ctx, cfg.Admin)
		if err != nil {
			return res, err
		}
		r0, d0 := cnt.rejected.Load(), cnt.rounds.Load()
		t0 := time.Now() //nolint:forbidigo // 量測工具
		finished := !sleep(ctx, cfg.StepEvery-cfg.Warmup)
		after, err := scrape(context.WithoutCancel(ctx), cfg.Admin)
		if err != nil {
			return res, err
		}
		window := time.Since(t0).Seconds() //nolint:forbidigo // 量測工具
		st := measure(before, after, window)
		st.TargetRooms = target
		st.SessionErrors, st.FireRejected, st.RoundsCompleted = cnt.errors.Load()-e0, cnt.rejected.Load()-r0, cnt.rounds.Load()-d0
		st.LoginRetries = cnt.loginRetries.Load() - l0
		res.Steps = append(res.Steps, st)
		cfg.Logger.InfoContext(ctx, "壓測一階", "rooms", st.RoomsActive, "tick_p99_ms", st.TickP99Ms, "errors", st.SessionErrors, "login_retries", st.LoginRetries)
		if st.RoomsActive > lastRooms && lastRooms > 0 {
			res.MemPerRoomBytes = (st.RSSBytes - lastRSS) / (st.RoomsActive - lastRooms)
		}
		lastRSS, lastRooms = st.RSSBytes, st.RoomsActive
		res.StopReason = judge(st, cfg.MaxTickP99)
		if res.StopReason == "" {
			res.MaxRoomsOK, res.MaxConnectionsOK = st.RoomsActive, st.Connections
			if finished {
				res.StopReason = "duration"
			}
		}
		if res.StopReason != "" {
			break
		}
	}
	res.Env.EndedAt = time.Now().Format(time.RFC3339) //nolint:forbidigo // 量測工具
	res.ErrorKinds = cnt.errorKinds()
	return res, nil
}

// minReached 是一階合格時實際房數佔目標的下限：bot 打完一局要重新配對（最多湊人 3 秒），
// 取樣當下總有幾房在局與局之間，所以不要求剛好等於目標。
const minReached = 0.8

// judge 判斷一階是否合格；合格回空字串，否則回停止原因。
// 沒有 tick 樣本、房間沒開到目標都不算合格：否則壓測端自己出問題時，結果檔會寫成「零錯誤、低負載合格」。
func judge(st Step, maxP99 time.Duration) string {
	switch {
	case st.SessionErrors > 0:
		return "errors"
	case st.TickSamples <= 0:
		return "no_samples"
	case st.RoomsActive < minReached*float64(st.TargetRooms):
		return "target_not_reached"
	case st.TickP99Ms > float64(maxP99)/float64(time.Millisecond):
		return "tick_p99"
	}
	return ""
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// 登入的重試參數（protocol.md §6）：伺服器忙（503）時最多嘗試幾次；伺服器內部錯誤（500）重試前、
// 以及 503 沒帶 Retry-After 時要等多久。
const (
	maxLoginAttempts = 4
	loginBackoff     = 500 * time.Millisecond
)

// login 以訪客登入，錯誤照 protocol.md §6 處理並計數重試（規則在 loginRetry）。
// 開發機的資料庫在定期檢查點可能卡住數秒（WSL 虛擬磁碟同步），一卡就讓同一刻湧入的登入全部逾時（lessons L-015）。
func login(ctx context.Context, cli *botclient.Client, name string, backoff time.Duration, cnt *counters) (*pb.GuestLoginResponse, error) {
	for attempt := 1; ; attempt++ {
		resp, err := cli.Login(ctx, name)
		wait, retry := loginRetry(err, attempt, backoff)
		if !retry {
			return resp, err //nolint:wrapcheck // 原樣回報，結果檔依錯誤字串分類
		}
		cnt.loginRetries.Add(1)
		if !sleep(ctx, wait) {
			return nil, ctx.Err() //nolint:wrapcheck // 壓測結束
		}
	}
}

// loginRetry 是第 attempt 次登入失敗後要不要再試、等多久（protocol.md §6）：500 只重試一次；
// 503 照 Retry-After 等完再試，最多試 maxLoginAttempts 次；其餘一律不重試。限流（429）在協定裡是「退避後重試」，
// 壓測刻意不重試、照樣算錯誤：同一個來源打到上限代表壓測設定錯了，不是伺服器容量（L-006）。
func loginRetry(err error, attempt int, backoff time.Duration) (time.Duration, bool) {
	var apiErr *botclient.APIError
	if err == nil || !errors.As(err, &apiErr) {
		return 0, false
	}
	switch apiErr.Status {
	case http.StatusInternalServerError:
		return backoff, attempt == 1
	case http.StatusServiceUnavailable:
		if apiErr.RetryAfter > 0 {
			return apiErr.RetryAfter, attempt < maxLoginAttempts
		}
		return backoff, attempt < maxLoginAttempts
	}
	return 0, false
}

// botLoop 登入一次，之後一局接一局打，直到 ctx 結束。
func botLoop(ctx context.Context, cli *botclient.Client, name string, seed uint64, cfg botai.Config, cnt *counters) {
	auth, err := login(ctx, cli, name, loginBackoff, cnt)
	if err != nil {
		if ctx.Err() == nil {
			cnt.fail("login", err)
		}
		return
	}
	for ctx.Err() == nil {
		join, err := cli.Join(ctx, auth.GetAccessToken())
		if err != nil {
			if ctx.Err() == nil {
				cnt.fail("join", err)
				sleep(ctx, time.Second)
			}
			continue
		}
		st, err := cli.Play(ctx, join, botclient.Options{Bot: cfg, Seed: seed})
		if st != nil {
			for _, n := range st.Rejected {
				cnt.rejected.Add(int64(n))
			}
		}
		switch {
		case err == nil:
			cnt.rounds.Add(1)
		case ctx.Err() == nil && !errors.Is(err, context.Canceled):
			cnt.fail("play", err)
		}
	}
}

func scrape(ctx context.Context, admin string) (Scrape, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, admin+"/metrics", nil)
	if err != nil {
		return nil, fmt.Errorf("scrape: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("scrape: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	return ParseText(resp.Body)
}

func ms(v float64) float64 {
	if math.IsNaN(v) {
		return -1
	}
	return math.Round(v*1e6) / 1e3
}

func measure(before, after Scrape, window float64) Step {
	rooms := after.Get("mr_rooms_active")
	bytes := (after.Sum(`mr_frame_bytes_sum{type="frame"}`) + after.Sum(`mr_frame_bytes_sum{type="snapshot"}`)) -
		(before.Sum(`mr_frame_bytes_sum{type="frame"}`) + before.Sum(`mr_frame_bytes_sum{type="snapshot"}`))
	st := Step{
		RoomsActive: rooms, Connections: after.Get("mr_ws_connections"),
		TickP50Ms:     ms(Quantile(0.50, before, after, "mr_tick_duration_seconds", "")),
		TickP99Ms:     ms(Quantile(0.99, before, after, "mr_tick_duration_seconds", "")),
		LatenessP99Ms: ms(Quantile(0.99, before, after, "mr_tick_lateness_seconds", "")),
		PersistP99Ms:  ms(Quantile(0.99, before, after, "mr_persist_duration_seconds", "")),
		RSSBytes:      after.Get("process_resident_memory_bytes"),
		Goroutines:    after.Get("go_goroutines"),
		WindowSeconds: math.Round(window*10) / 10,
		TickSamples:   after.Get("mr_tick_duration_seconds_count") - before.Get("mr_tick_duration_seconds_count"),
		SlowConsumerKick: after.Get("mr_ws_slow_consumer_total") - before.Get("mr_ws_slow_consumer_total") +
			after.Get("mr_ws_write_timeout_total") - before.Get("mr_ws_write_timeout_total"),
	}
	if rooms > 0 && window > 0 {
		// 廣播只編碼一次、房內每人各收一份：每位用戶端的下行 ≈ 每房的編碼量 ÷ 時間。
		st.DownBytesPerSec = math.Round(bytes / rooms / window)
	}
	return st
}

func env(cfg Config) Env {
	e := Env{
		Cores: runtime.NumCPU(), Go: runtime.Version(), Commit: cfg.Commit, Command: cfg.Command,
		OS:   runtime.GOOS + "/" + runtime.GOARCH,
		Note: "bot 與伺服器在同一台機器上（bot 的 CPU 也算在內，數字偏保守）",
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		e.OS += " " + strings.TrimSpace(string(b))
	}
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		defer func() { _ = f.Close() }()
		b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
		for line := range strings.SplitSeq(string(b), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
				e.CPU = strings.TrimSpace(v)
				break
			}
		}
	}
	return e
}
