// Package gmlookup 是 GM 監聽背後唯讀的局紀錄查詢（protocol.md §9；驗收 g-mr-gm-lookup ML9–ML14）：
// GM 後台的客服查一位玩家的局紀錄。只有兩條 GET 路由，資料庫只讀；範圍、筆數、同時數與每小時次數的上限由這裡自己擋，
// 不信 GM 已經檢查過（ADR-0006 決策 6）。請求與回應的形狀照 platform/gm/testdata/matchlink_examples.json。
package gmlookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// 路由與上限（protocol.md §9「上限」）。
const (
	ListPath      = "/gm/v1/matches"
	QueryTimeout  = 2 * time.Second // 整個請求共用的期限：借連線、交易與每個陳述式都算在裡面
	MaxConcurrent = 2               // 每個行程同時幾個查詢在跑；多的立刻回 busy，不排隊
	PageSize      = 50              // 清單一頁最多幾局
	RangeDays     = 7               // 清單的日期範圍最多幾天（含頭尾）
	MaxAgeDays    = 90              // 只查得到最近幾天的局（清單的 from、明細的局）
	MaxDetailRows = 500             // 一局的結算加退款最多幾筆；讀出更多是資料異常
	MaxPerHour    = 3600            // 每小時次數的天花板（設定不能超過）
)

// Reader 是查詢背後的儲存（store.Postgres、store.Memory）：只讀。
type Reader interface {
	GMMatches(ctx context.Context, q store.GMPageQuery) ([]store.GMSeat, error)
	GMMatch(ctx context.Context, q store.GMDetailQuery) (store.GMDetail, error)
}

// Config 是查詢的設定。
type Config struct {
	Reader  Reader
	PerHour int              // 每小時最多幾次（每個行程一份），1 到 MaxPerHour
	Now     func() time.Time // 算「今天」（台北）、每小時的次數與日誌的耗時
	Logger  *slog.Logger
}

// Handler 是兩條 GET 路由。Routes 掛到 svclink 的 GM 監聽；ServeHTTP 給 L3 在 synctest 裡直接打（不能開真的監聽）。
type Handler struct {
	reader Reader
	now    func() time.Time
	logger *slog.Logger
	slots  chan struct{} // 同時查詢的名額
	hourly hourly
	mux    *http.ServeMux
}

// ErrConfig 是設定不合規則。
var ErrConfig = errors.New("GM 查詢的設定不合規則")

// New 檢查設定並組好處理程式。
func New(cfg Config) (*Handler, error) {
	if cfg.Reader == nil || cfg.Now == nil || cfg.PerHour < 1 || cfg.PerHour > MaxPerHour {
		return nil, fmt.Errorf("%w：要有儲存、時鐘，每小時上限 1 到 %d（得 %d）", ErrConfig, MaxPerHour, cfg.PerHour)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	h := &Handler{reader: cfg.Reader, now: cfg.Now, logger: cfg.Logger, slots: make(chan struct{}, MaxConcurrent), hourly: hourly{limit: cfg.PerHour}}
	h.mux = http.NewServeMux()
	for _, r := range h.patterns() {
		h.mux.HandleFunc(r.pattern, r.fn)
	}
	return h, nil
}

type pattern struct {
	pattern string
	fn      http.HandlerFunc
}

func (h *Handler) patterns() []pattern {
	return []pattern{
		{"GET " + ListPath, h.list},
		{"GET " + ListPath + "/{match}", h.detail},
	}
}

// Routes 是掛在 GM 監聽（svclink 的控制範圍）上的讀取路由。
func (h *Handler) Routes() []svclink.Route {
	out := make([]svclink.Route, 0, 2)
	for _, p := range h.patterns() {
		out = append(out, svclink.Read(p.pattern, svclink.Plain(p.fn)))
	}
	return out
}

// ServeHTTP 用和 GM 監聽同樣的路由表服務（L3 直接打）。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// 失敗的回應（protocol.md §9 的表）。
const (
	resultInvalid     = "invalid"
	resultNotFound    = "not_found"
	resultBusy        = "busy"
	resultUnavailable = "unavailable"
)

var errorStatus = map[string]int{
	resultInvalid:     http.StatusBadRequest,
	resultNotFound:    http.StatusNotFound,
	resultBusy:        http.StatusServiceUnavailable,
	resultUnavailable: http.StatusServiceUnavailable,
}

// uuidPattern 是玩家編號與局號：小寫的 UUID。「.」「..」與編碼過的點、斜線都不合（#316 資安審查）。
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// cursorPattern 是清單的游標：結束時刻的毫秒（最多 16 位數字）、一個點、局號。
var cursorPattern = regexp.MustCompile(`^([0-9]{1,16})\.([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// params 解析查詢字串：每個參數只能出現一次、不能有 allowed 以外的；required 一定要有。
func params(r *http.Request, required string, allowed ...string) (map[string]string, bool) {
	vals, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, false
	}
	out := make(map[string]string, len(vals))
	for k, v := range vals {
		if len(v) != 1 || (k != required && !slices.Contains(allowed, k)) {
			return nil, false
		}
		out[k] = v[0]
	}
	if !uuidPattern.MatchString(out[required]) {
		return nil, false
	}
	return out, true
}

// day 解析台北日期（YYYY-MM-DD），只收寫法正好是這個格式的。
func day(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(time.DateOnly, s, store.Taipei)
	return t, err == nil && t.Format(time.DateOnly) == s
}

// pageQuery 把清單的參數換成查詢；範圍超出上限不自動縮小，回 false（400）。
func (h *Handler) pageQuery(r *http.Request) (store.GMPageQuery, bool) {
	p, ok := params(r, "player", "from", "to", "before")
	if !ok {
		return store.GMPageQuery{}, false
	}
	today, _ := day(store.Day(h.now()))
	from, to := today.AddDate(0, 0, -(RangeDays-1)), today
	fs, hasFrom := p["from"]
	ts, hasTo := p["to"]
	switch {
	case hasFrom != hasTo:
		return store.GMPageQuery{}, false
	case hasFrom:
		var okF, okT bool
		if from, okF = day(fs); !okF {
			return store.GMPageQuery{}, false
		}
		if to, okT = day(ts); !okT {
			return store.GMPageQuery{}, false
		}
	}
	if from.After(to) || to.After(today) || from.Before(today.AddDate(0, 0, -MaxAgeDays)) || to.After(from.AddDate(0, 0, RangeDays-1)) {
		return store.GMPageQuery{}, false
	}
	q := store.GMPageQuery{PlayerID: p["player"], FromDay: from.Format(time.DateOnly), ToDay: to.Format(time.DateOnly), Limit: PageSize + 1}
	if c, has := p["before"]; has {
		m := cursorPattern.FindStringSubmatch(c)
		if m == nil {
			return store.GMPageQuery{}, false
		}
		ms, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			return store.GMPageQuery{}, false
		}
		q.Before = &store.GMCursor{EndedAtMS: ms, MatchID: m[2]}
	}
	return q, true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q, ok := h.pageQuery(r)
	if !ok {
		fail(w, resultInvalid)
		return
	}
	attrs := []any{"route", "matches", "player", q.PlayerID, "from", q.FromDay, "to", q.ToDay}
	if q.Before != nil {
		attrs = append(attrs, "before", fmt.Sprintf("%d.%s", q.Before.EndedAtMS, q.Before.MatchID))
	}
	h.run(w, r, attrs, func(ctx context.Context) (any, int, error) {
		rows, err := h.reader.GMMatches(ctx, q)
		if err != nil {
			return nil, 0, fmt.Errorf("查清單: %w", err)
		}
		return pageReply(rows), min(len(rows), PageSize), nil
	})
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("match")
	p, ok := params(r, "player")
	if !ok || !uuidPattern.MatchString(id) {
		fail(w, resultInvalid)
		return
	}
	today, _ := day(store.Day(h.now()))
	q := store.GMDetailQuery{MatchID: id, PlayerID: p["player"], SinceDay: today.AddDate(0, 0, -MaxAgeDays).Format(time.DateOnly), MaxRows: MaxDetailRows + 1}
	h.run(w, r, []any{"route", "match", "player", q.PlayerID, "match", q.MatchID}, func(ctx context.Context) (any, int, error) {
		d, err := h.reader.GMMatch(ctx, q)
		if err != nil {
			return nil, 0, fmt.Errorf("查明細: %w", err)
		}
		if n := len(d.Settlements) + len(d.Refunds); n > MaxDetailRows {
			return nil, 0, fmt.Errorf("讀出超過 %d 筆: %w", MaxDetailRows, errTooMany)
		}
		return detailReply(d), len(d.Settlements) + len(d.Refunds), nil
	})
}

// errTooMany 是明細讀出超過上限（資料異常）。
var errTooMany = errors.New("明細的筆數超過上限")

// run 佔一個同時查詢的名額、算一次每小時的次數，在共用的期限裡查，回應並記一筆日誌。
func (h *Handler) run(w http.ResponseWriter, r *http.Request, attrs []any, query func(context.Context) (any, int, error)) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		h.logger.WarnContext(r.Context(), "GM 查詢：同時數到頂", attrs...)
		fail(w, resultBusy)
		return
	}
	if !h.hourly.take(h.now()) {
		h.logger.WarnContext(r.Context(), "GM 查詢：每小時次數到頂", attrs...)
		fail(w, resultBusy)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), QueryTimeout)
	defer cancel()
	start := h.now()
	reply, rows, err := query(ctx)
	attrs = append(attrs, "duration_ms", h.now().Sub(start).Milliseconds())
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.logger.InfoContext(r.Context(), "GM 查詢：查無", attrs...)
		fail(w, resultNotFound)
	case errors.Is(err, errTooMany):
		h.logger.ErrorContext(r.Context(), "GM 查詢：資料異常", append(attrs, "err", err)...)
		fail(w, resultUnavailable)
	case err != nil:
		h.logger.WarnContext(r.Context(), "GM 查詢：資料庫出錯或逾時", append(attrs, "err", err)...)
		fail(w, resultUnavailable)
	default:
		h.logger.InfoContext(r.Context(), "GM 查詢", append(attrs, "rows", rows)...)
		write(w, http.StatusOK, reply)
	}
}

// hourly 是滑動一小時的次數（記憶體、每個行程一份）。
type hourly struct {
	mu    sync.Mutex
	limit int
	times []time.Time
}

// take 算一次；一小時內（含剛好一小時前那一刻）已經 limit 次就回 false。
func (h *hourly) take(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	cut := now.Add(-time.Hour)
	i := 0
	for i < len(h.times) && h.times[i].Before(cut) {
		i++
	}
	h.times = h.times[i:]
	if len(h.times) >= h.limit {
		return false
	}
	h.times = append(h.times, now)
	return true
}

// 回應的形狀（protocol.md §9 的表、platform/gm/testdata/matchlink_examples.json）。

type matchRow struct {
	Match        string `json:"match"`
	EndedAt      string `json:"ended_at"`
	RulesVersion int    `json:"rules_version"`
	Seat         uint8  `json:"seat"`
	Score        uint64 `json:"score"`
	Chips        uint64 `json:"chips"`
	Wagered      uint64 `json:"wagered"`
	PaidOut      uint64 `json:"paid_out"`
}

type page struct {
	Matches []matchRow `json:"matches"`
	Next    string     `json:"next,omitempty"`
}

type settlementRow struct {
	Seq    uint32 `json:"seq"`
	AtMS   int64  `json:"at_ms"`
	Bet    uint64 `json:"bet"`
	Payout uint64 `json:"payout"`
	Target string `json:"target"`
	Build  string `json:"build"`
}

type refundRow struct {
	Seq    uint32 `json:"seq"`
	AtMS   int64  `json:"at_ms"`
	Amount uint64 `json:"amount"`
	Build  string `json:"build"`
}

type detailBody struct {
	matchRow
	Settlements []settlementRow `json:"settlements"`
	Refunds     []refundRow     `json:"refunds"`
}

// endedAt 是 RFC 3339 的 UTC、毫秒（例如 2026-12-16T03:12:45.123Z）。
func endedAt(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z") }

func row(s store.GMSeat) matchRow {
	return matchRow{
		Match: s.MatchID, EndedAt: endedAt(s.EndedAtMS), RulesVersion: s.RulesVersion, Seat: s.Seat,
		Score: s.Score, Chips: s.Chips, Wagered: s.Wagered, PaidOut: s.PaidOut,
	}
}

// pageReply 回最多 PageSize 局；讀到第 PageSize+1 局表示還有更舊的，next 是第 PageSize 局的游標。
func pageReply(rows []store.GMSeat) page {
	p := page{Matches: make([]matchRow, 0, min(len(rows), PageSize))}
	for _, s := range rows[:min(len(rows), PageSize)] {
		p.Matches = append(p.Matches, row(s))
	}
	if len(rows) > PageSize {
		last := rows[PageSize-1]
		p.Next = strconv.FormatInt(last.EndedAtMS, 10) + "." + last.MatchID
	}
	return p
}

func detailReply(d store.GMDetail) detailBody {
	b := detailBody{matchRow: row(d.GMSeat), Settlements: make([]settlementRow, 0, len(d.Settlements)), Refunds: make([]refundRow, 0, len(d.Refunds))}
	for _, s := range d.Settlements {
		b.Settlements = append(b.Settlements, settlementRow{Seq: s.Seq, AtMS: s.AtMS, Bet: s.Bet, Payout: s.Payout, Target: s.Target, Build: s.Build})
	}
	for _, r := range d.Refunds {
		b.Refunds = append(b.Refunds, refundRow{Seq: r.Seq, AtMS: r.AtMS, Amount: r.Amount, Build: r.Build})
	}
	return b
}

func fail(w http.ResponseWriter, result string) {
	write(w, errorStatus[result], map[string]string{"result": result})
}

func write(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil { // 回應都是固定的型別，不會失敗；萬一失敗也不回半截
		status, body = http.StatusServiceUnavailable, []byte(`{"result":"`+resultUnavailable+`"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
