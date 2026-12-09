// Package gmapi 是 GM 埠上給 GM 後台用的兩個端點：調整玩家積分、查餘額。規格：games/baccarat/docs/spec/protocol.md §8。
//
// GM 埠上只有這兩個端點（不和 /metrics、/debug/pprof 同埠），沒給權杖就一個路由都不掛；權杖以 HMAC 後固定時間比較，驗證在讀本文之前。
// 回應只有代碼與數字：不帶玩家識別碼、附註或內部錯誤字串。
package gmapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
)

// 路徑與本文上限。
const (
	AdjustPath  = "/internal/gm/v1/adjust"
	BalancePath = "/internal/gm/v1/balance"
	MaxBody     = 4 << 10
)

// Ledger 是端點需要的帳本：GM 調整與讀餘額。
type Ledger interface {
	Adjust(ctx context.Context, a ledger.Adjustment) (int64, error)
	Balance(ctx context.Context, p ledger.PlayerID) (int64, error)
}

// Config 是端點的設定。
type Config struct {
	Token  []byte // MR_GM_TOKEN；空的就不掛任何路由
	Ledger Ledger
	Logger *slog.Logger
}

// refusals 是帳本的拒絕對到的狀態碼與代碼（protocol.md §8）。不在表裡的錯誤（含 ErrFull）都是結果不明：503。
var refusals = []struct {
	err    error
	status int
	code   string
}{
	{ledger.ErrInsufficient, http.StatusConflict, "insufficient"},
	{ledger.ErrKeyConflict, http.StatusConflict, "key_conflict"},
	{ledger.ErrNoAccount, http.StatusConflict, "no_account"},
	{ledger.ErrLimit, http.StatusConflict, "limit"},
	{ledger.ErrInvalid, http.StatusBadRequest, "invalid"},
}

const codeUnavailable = "unavailable"

func classify(err error) (status int, code string) {
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			return r.status, r.code
		}
	}
	return http.StatusServiceUnavailable, codeUnavailable
}

type handler struct {
	led    Ledger
	logger *slog.Logger
	key    []byte // 每個程序各自的隨機鍵：比較 HMAC 而不是權杖本身，長度不同也花一樣的時間
	want   []byte
}

// Register 把兩個端點掛到 mux。Token 是空的就什麼都不掛：兩個路徑落到 mux 的 404，和不存在的路徑一樣。
func Register(mux *http.ServeMux, c Config) {
	if len(c.Token) == 0 {
		return
	}
	h := &handler{led: c.Ledger, logger: c.Logger, key: make([]byte, sha256.Size)}
	_, _ = rand.Read(h.key) // Go 1.24 起不會回錯誤
	h.want = h.mac(c.Token)
	mux.Handle("POST "+AdjustPath, h.auth(h.adjust))
	mux.Handle("GET "+BalancePath, h.auth(h.balance))
}

func (h *handler) mac(b []byte) []byte {
	m := hmac.New(sha256.New, h.key)
	m.Write(b)
	return m.Sum(nil)
}

// auth 檢查 Authorization: Bearer <權杖>。缺少、格式不對、不符都回同一個 401，不讀本文。
func (h *handler) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || !hmac.Equal(h.mac([]byte(tok)), h.want) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			reply(w, http.StatusUnauthorized, result{"unauthorized"})
			return
		}
		next(w, r)
	})
}

type adjustRequest struct {
	Key    string `json:"key"`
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

func (h *handler) adjust(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > MaxBody {
		reply(w, http.StatusRequestEntityTooLarge, result{"too_large"})
		return
	}
	var req adjustRequest
	if err := decode(http.MaxBytesReader(w, r.Body, MaxBody), &req); err != nil {
		if _, big := errors.AsType[*http.MaxBytesError](err); big {
			reply(w, http.StatusRequestEntityTooLarge, result{"too_large"})
			return
		}
		reply(w, http.StatusBadRequest, result{"invalid"})
		return
	}
	a := ledger.Adjustment{Key: req.Key, Player: ledger.PlayerID(req.Player), Amount: req.Amount, Note: req.Note}
	bal, err := h.led.Adjust(r.Context(), a)
	if err == nil {
		h.logger.InfoContext(r.Context(), "GM 調整", "key", a.Key, "amount", a.Amount, "result", "applied")
		reply(w, http.StatusOK, applied{"applied", bal})
		return
	}
	status, code := classify(err)
	if status == http.StatusServiceUnavailable {
		h.logger.ErrorContext(r.Context(), "GM 調整：結果不明", "key", a.Key, "err", err)
	} else {
		h.logger.InfoContext(r.Context(), "GM 調整", "key", a.Key, "amount", a.Amount, "result", code)
	}
	reply(w, status, result{code})
}

// 本文的格式錯誤。
var (
	errNotObject = errors.New("本文不是 JSON 物件")
	errTrailing  = errors.New("本文後面還有資料")
	errField     = errors.New("本文的欄位名不認得或重複")
)

// decode 讀剛好一個 JSON 物件到 v（結構指標）：不是物件（含 null）、欄位名不認得或重複、型別不對、後面還有東西都是錯誤。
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

// exactFields 檢查最外層物件的每個欄位名都在 names 裡、大小寫相同、沒有重複。encoding/json 比對欄位不分大小寫、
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

func (h *handler) balance(w http.ResponseWriter, r *http.Request) {
	ps := r.URL.Query()["player"]
	if len(ps) != 1 || !ledger.ValidGMID(ps[0]) {
		reply(w, http.StatusBadRequest, result{"invalid"})
		return
	}
	bal, err := h.led.Balance(r.Context(), ledger.PlayerID(ps[0]))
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
