// Package gmapi 是 GM 監聽上的兩個端點：調整玩家積分、查餘額（game-rules §18；ADR-0006 決策 2、5、6、7）。
//
// 監聽本身是 platform/svclink 的控制範圍：握手時只收 gm.<專案>.internal 的用戶端憑證；調整是寫入路由，
// 沒帶冪等鍵或預期的位子、開機編號，svclink 在呼叫這裡之前就擋下。格式照 GM 與遊戲共用的樣例
// （platform/gm/testdata/gamelink_examples.json）：冪等鍵在標頭，本文只有 player、amount、note。
// 老虎機的餘額每（玩家、款式）一份，款式放在路徑裡（/gm/v1/titles/{title}/…；GM 線的約定：每一款在 GM 是一個遊戲項目），
// 本文和百家樂一字不差。不認得的款式回 400 invalid（GM 記成被拒；404 會被當成結果不明一直重送）。
// 回應只有代碼與數字：不帶玩家識別碼、附註或內部錯誤字串。
//
// 待遷移：上限與本文解碼照抄百家樂的 gmapi（不得 import 別款遊戲，憲法第 13 條）；搬進 platform/ 之後兩款改用同一份（L-905）。
package gmapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// 路由樣式與本文上限。{title} 是款式 id（games/slots/titles 底下的目錄名）。
const (
	adjustPattern  = "/gm/v1/titles/{title}/adjust"
	balancePattern = "/gm/v1/titles/{title}/balance"
	MaxBody        = 4 << 10
)

// AdjustPath 是 title 這一款的調整路徑。
func AdjustPath(title string) string { return "/gm/v1/titles/" + url.PathEscape(title) + "/adjust" }

// BalancePath 是 title 這一款的查餘額路徑（不含查詢字串）。
func BalancePath(title string) string { return "/gm/v1/titles/" + url.PathEscape(title) + "/balance" }

// GM 調整的上限（ADR-0006 決策 6）：預設值與寫死的天花板。設定超過天花板就啟動失敗。
// GM 那一側的單筆上限設成不超過這裡的單筆上限：正常的核准撞不到；撞到代表有人繞過 GM。
const (
	DefaultPerAdjust = 100_000
	DefaultPerWindow = 1_000_000
	CeilingPerAdjust = 1_000_000
	CeilingPerWindow = 10_000_000
	// Window 是時段合計的長度：過去一小時內生效的調整。
	Window = time.Hour
	// KeysPerWindow 是一小時內最多記下幾把新的 GM 鍵（生效的與被拒的都算；重送已有的鍵不算）。帳本的 GM 鍵有上界
	// （settle.MaxAdjustKeys，一萬把）而且不釋放：持 GM 憑證的一方就算一直送，也要十小時以上才灌得滿（L-811）。
	// 到了上限回 503 不明、不留紀錄，GM 的意圖紀錄稍後用同一個鍵重送。寫死、不給設定：放寬它就是縮短灌滿的時間。
	KeysPerWindow = 1_000
)

// ErrCaps 是上限的設定不合規定。
var ErrCaps = errors.New("GM 調整的上限設定不合規定")

// Ledger 是端點需要的帳本：GM 調整與讀餘額（settle.Adjuster）。
type Ledger interface {
	Adjust(ctx context.Context, a settle.Adjustment, caps settle.AdjustBudget) (int64, error)
	Balance(ctx context.Context, title, player string) (int64, error)
}

// Caps 是 GM 調整的上限：單筆的絕對值、過去 Window 內生效的絕對值合計，以及過去 Window 內記下的新鍵數（KeysPerWindow）。
// 每個行程一份（每個位子各自的行程），不分款式。帳本在同一筆寫入裡呼叫 TakeKey、Allow 與 Spend（settle.AdjustBudget）；
// 自己另有一把鎖，不靠帳本的鎖。
type Caps struct {
	perAdjust, perWindow int64
	now                  func() time.Time

	mu    sync.Mutex
	spent []spend     // 依時間排序；只留 Window 內的
	sum   int64       // spent 的合計
	keys  []time.Time // 記下新鍵的時間，依時間排序；只留 Window 內的
}

type spend struct {
	at  time.Time
	abs int64
}

var _ settle.AdjustBudget = (*Caps)(nil)

// CheckCaps 檢查上限的設定：兩個數都要是正數、單筆不大於時段合計，而且不超過天花板，否則回 ErrCaps。
// 讀設定時就驗（不合規定不啟動），NewCaps 再驗一次。
func CheckCaps(perAdjust, perWindow int64) error {
	if perAdjust < 1 || perWindow < 1 || perAdjust > CeilingPerAdjust || perWindow > CeilingPerWindow || perAdjust > perWindow {
		return fmt.Errorf("單筆 %d、每小時 %d（要是正數、單筆不大於每小時，天花板 %d、%d）: %w",
			perAdjust, perWindow, CeilingPerAdjust, CeilingPerWindow, ErrCaps)
	}
	return nil
}

// NewCaps 建上限；設定不合規定回 ErrCaps（見 CheckCaps）。now 是時鐘（app 注入）。
func NewCaps(perAdjust, perWindow int64, now func() time.Time) (*Caps, error) {
	if err := CheckCaps(perAdjust, perWindow); err != nil {
		return nil, err
	}
	return &Caps{perAdjust: perAdjust, perWindow: perWindow, now: now}, nil
}

// Allow 見 settle.AdjustBudget。
func (c *Caps) Allow(abs int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire()
	return abs <= c.perAdjust && c.sum+abs <= c.perWindow
}

// Spend 見 settle.AdjustBudget。
func (c *Caps) Spend(abs int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire()
	c.spent = append(c.spent, spend{at: c.now(), abs: abs})
	c.sum += abs
}

// TakeKey 見 settle.AdjustBudget。
func (c *Caps) TakeKey() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire()
	if len(c.keys) >= KeysPerWindow {
		return false
	}
	c.keys = append(c.keys, c.now())
	return true
}

// expire 丟掉 Window 以前的紀錄。兩份紀錄的筆數都不超過 KeysPerWindow：生效的調整一定先拿到新鍵。
func (c *Caps) expire() {
	cut := c.now().Add(-Window)
	i := 0
	for i < len(c.spent) && !c.spent[i].at.After(cut) {
		c.sum -= c.spent[i].abs
		i++
	}
	c.spent = slices.Delete(c.spent, 0, i)
	j := 0
	for j < len(c.keys) && !c.keys[j].After(cut) {
		j++
	}
	c.keys = slices.Delete(c.keys, 0, j)
}

// Handler 是兩個端點。
type Handler struct {
	led    Ledger
	caps   settle.AdjustBudget
	logger *slog.Logger
	mux    *http.ServeMux
}

// New 建端點。caps 一定要給：GM 監聽不能沒有上限。
func New(led Ledger, caps *Caps, logger *slog.Logger) *Handler {
	h := &Handler{led: led, caps: caps, logger: logger, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST "+adjustPattern, h.adjust)
	h.mux.HandleFunc("GET "+balancePattern, h.balance)
	return h
}

// Routes 是掛到 svclink 控制範圍監聽的路由：調整是寫入（冪等鍵與預期的位子、開機編號由 svclink 先驗），查餘額是讀取。
func (h *Handler) Routes() []svclink.Route {
	return []svclink.Route{
		svclink.Write("POST "+adjustPattern, svclink.Plain(http.HandlerFunc(h.adjust))),
		svclink.Read("GET "+balancePattern, svclink.Plain(http.HandlerFunc(h.balance))),
	}
}

// ServeHTTP 不經 svclink 直接打兩個端點（測試照樣例送；L3 直接打它）。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// refusals 是帳本的拒絕對到的狀態碼與代碼（game-rules §18）。不在表裡的錯誤（含 ErrFull、ErrBusy）都是結果不明：503。
var refusals = []struct {
	err    error
	status int
	code   string
}{
	{settle.ErrInsufficient, http.StatusConflict, "insufficient"},
	{settle.ErrKeyConflict, http.StatusConflict, "key_conflict"},
	{settle.ErrNoAccount, http.StatusConflict, "no_account"},
	{settle.ErrCap, http.StatusConflict, "cap"},
	{settle.ErrLimit, http.StatusConflict, "limit"},
	{settle.ErrAdjustInvalid, http.StatusBadRequest, codeInvalid},
}

const (
	codeInvalid     = "invalid"
	codeUnavailable = "unavailable"
)

func classify(err error) (status int, code string) {
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			return r.status, r.code
		}
	}
	return http.StatusServiceUnavailable, codeUnavailable
}

type adjustRequest struct {
	Player string `json:"player"`
	Amount int64  `json:"amount"`
	Note   string `json:"note"`
}

type result struct {
	Result string `json:"result"`
}

type applied struct {
	Result  string `json:"result"`
	Balance int64  `json:"balance"`
}

type balance struct {
	Balance int64 `json:"balance"`
}

func (h *Handler) adjust(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(svclink.HeaderIdempotencyKey)
	var req adjustRequest
	if !settle.ValidGMID(key) || decode(http.MaxBytesReader(w, r.Body, MaxBody), &req) != nil {
		reply(w, http.StatusBadRequest, result{codeInvalid}) // 不合規定不留紀錄：同一個鍵之後照常可用
		return
	}
	title := r.PathValue("title")
	if !settle.ValidGMID(title) || !settle.ValidGMID(req.Player) {
		reply(w, http.StatusBadRequest, result{codeInvalid})
		return
	}
	a := settle.Adjustment{Key: key, Title: title, Player: req.Player, Amount: req.Amount, Note: req.Note}
	bal, err := h.led.Adjust(r.Context(), a, h.caps)
	if err == nil {
		h.logger.InfoContext(r.Context(), "GM 調整", "key", a.Key, "title", a.Title, "amount", a.Amount, "result", "applied")
		reply(w, http.StatusOK, applied{"applied", bal})
		return
	}
	status, code := classify(err)
	if status == http.StatusServiceUnavailable {
		h.logger.ErrorContext(r.Context(), "GM 調整：結果不明", "key", a.Key, "err", err)
	} else {
		h.logger.InfoContext(r.Context(), "GM 調整", "key", a.Key, "title", a.Title, "amount", a.Amount, "result", code)
	}
	reply(w, status, result{code})
}

// 本文的格式錯誤。
var (
	errNotObject = errors.New("本文不是 JSON 物件")
	errTrailing  = errors.New("本文後面還有資料")
	errField     = errors.New("本文的欄位名不認得、重複或缺少")
)

// decode 讀剛好一個 JSON 物件到 v（結構指標）：不是物件（含 null）、欄位名不認得、重複或缺少、型別不對、後面還有東西都是錯誤。
func decode(body io.Reader, v any) error {
	raw, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("讀本文: %w", err)
	}
	if t := bytes.TrimLeft(raw, " \t\r\n"); len(t) == 0 || t[0] != '{' {
		return errNotObject
	}
	if err := exactFields(raw, fieldNames(v)); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("解本文: %w", err)
	}
	if err := dec.Decode(&json.RawMessage{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return errTrailing
		}
		return fmt.Errorf("解本文後面的資料: %w", err)
	}
	return nil
}

// exactFields 檢查最外層物件的欄位名剛好是 names：大小寫相同、沒有重複、一個不少。encoding/json 比對欄位不分大小寫、
// 重複的取最後一個：不先擋下，{"amount":1,"amount":-1} 會讓帳本收到和送出端看到的不同的金額。
func exactFields(raw []byte, names []string) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("讀本文的開頭: %w", err)
	}
	seen := make(map[string]bool, len(names))
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return fmt.Errorf("讀欄位名: %w", err)
		}
		name, _ := t.(string)
		if !slices.Contains(names, name) || seen[name] {
			return errField
		}
		seen[name] = true
		if err := dec.Decode(&json.RawMessage{}); err != nil {
			return fmt.Errorf("讀欄位 %q 的值: %w", name, err)
		}
	}
	if len(seen) != len(names) {
		return errField
	}
	return nil
}

// fieldNames 是 v（結構指標）的 JSON 欄位名，從 json 標籤取，不另外維護一份清單。
func fieldNames(v any) []string {
	t := reflect.TypeOf(v).Elem()
	names := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		names = append(names, name)
	}
	return names
}

func (h *Handler) balance(w http.ResponseWriter, r *http.Request) {
	ps := r.URL.Query()["player"]
	if len(ps) != 1 {
		reply(w, http.StatusBadRequest, result{codeInvalid})
		return
	}
	title, player := r.PathValue("title"), ps[0]
	if !settle.ValidGMID(title) || !settle.ValidGMID(player) {
		reply(w, http.StatusBadRequest, result{codeInvalid})
		return
	}
	bal, err := h.led.Balance(r.Context(), title, player)
	if errors.Is(err, settle.ErrAdjustInvalid) { // 款式不存在
		reply(w, http.StatusBadRequest, result{codeInvalid})
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "GM 查餘額失敗", "err", err)
		reply(w, http.StatusServiceUnavailable, result{codeUnavailable})
		return
	}
	reply(w, http.StatusOK, balance{bal})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
