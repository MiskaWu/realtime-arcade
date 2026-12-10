package opsmetrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// 端點路徑（SPEC §2）。只掛在統計監聽上。
const (
	DescribePath = "/arcadeops/v1/describe"
	StatsPath    = "/arcadeops/v1/stats"
)

// 統計端點的限制（SPEC §4）。
const (
	maxBodyBytes  = 4 << 10
	maxConcurrent = 2
	busyRetryMS   = 1000
)

const (
	typeProto = "application/x-protobuf"
	typeJSON  = "application/json"
)

// Exclusion 是外殼交給遊戲查詢的排除條件（SPEC §2 backoffice 範圍的第 2 步）。零值不排除任何東西。
type Exclusion struct{ emptyDrill bool }

// EmptyDrill 回報要不要在累加與計算列數上限之前，排除 drill_id 為空的紀錄（補位 bot 與真人）。
// 只作用在帶玩家維度的紀錄；「這個時刻有取樣」的標記不受影響（SPEC §6.4）。
func (e Exclusion) EmptyDrill() bool { return e.emptyDrill }

// Backend 是遊戲交給外殼的統計實作。Query 收到的請求已經過格式解析與範圍檢查，遊戲照 §3、§4 驗欄位、照 ex 排除。
// 回 *Error（狀態碼要是 4xx 或 5xx）時照它的狀態碼與錯誤碼回應；其他錯誤、狀態碼不合理、或回應是 nil，一律回 503。
// 不是 *Error 的錯誤會原樣記進日誌（對外只回固定訊息），所以錯誤字串不要帶金鑰、查詢參數或玩家的資料。
type Backend interface {
	Describe() *pb.DescribeResponse
	Query(ctx context.Context, req *pb.QueryStatsRequest, ex Exclusion) (*pb.QueryStatsResponse, error)
}

// Error 是對外的錯誤（SPEC §7 的表）。
type Error struct {
	Status       int
	Code         pb.ErrorCode
	Message      string
	RetryAfterMS uint32
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message)
}

// Shell 是一個執行個體的統計外殼。同時查詢的名額（每個執行個體 2 個，SPEC §4）在這裡：遊戲建一個，
// 統計監聽與 internal 監聽都掛它的 Routes，兩邊共用名額。
type Shell struct{ h *shell }

// NewShell 建立外殼。logger 是 nil 時不記日誌。日誌不記 Authorization 標頭與金鑰。
func NewShell(b Backend, logger *slog.Logger) *Shell {
	return &Shell{h: newShell(b, logger)}
}

// Routes 是一個監聽的兩條路由，交給 svclink.NewServer。營運金鑰跟著監聽給（SPEC §2）：統計監聽給營運後台那組，
// internal 監聽給 internal 專用的那組，一邊的金鑰在另一邊得 401。keys 是 nil 或空的時候每個請求都是 401。
// 外殼收下監聽的範圍：backoffice 照 SPEC §2 強制；internal 不限；零值與控制範圍兩個端點都 404。
func (s *Shell) Routes(keys *Keys) []svclink.Route {
	h := keyed{s.h, keys}
	return []svclink.Route{svclink.Read(DescribePath, h), svclink.Read(StatsPath, h)}
}

func newShell(b Backend, logger *slog.Logger) *shell {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &shell{b: b, logger: logger, slots: make(chan struct{}, maxConcurrent)}
}

type shell struct {
	b      Backend
	logger *slog.Logger
	slots  chan struct{}
}

// keyed 是掛在一個監聽上的外殼：名額共用，金鑰是這個監聽的。
type keyed struct {
	h    *shell
	keys *Keys
}

func (k keyed) ServeScoped(w http.ResponseWriter, r *http.Request, scope svclink.Scope) {
	k.h.serve(w, r, scope, k.keys)
}

func (h *shell) serve(w http.ResponseWriter, r *http.Request, scope svclink.Scope, keys *Keys) {
	if scope != svclink.ScopeBackoffice() && scope != svclink.ScopeInternal() {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	format := typeProto
	if tok, ok := bearer(r.Header.Get("Authorization")); !ok || !keys.Match(tok) {
		h.fail(w, format, &Error{Status: http.StatusUnauthorized, Code: pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, Message: "需要營運金鑰"})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	// 內容格式在讀完本文之後才判斷（SPEC §2 的順序：413 在 400 之前）；格式認得時，413 也用同一種格式回。
	mt, _, mtErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	known := mtErr == nil && (mt == typeProto || mt == typeJSON)
	if known {
		format = mt
	}
	// 先讀完本文（至多 4 KiB）才占同時查詢的名額：慢慢送本文的請求不占名額，卡不住別人。
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			h.fail(w, format, &Error{Status: http.StatusRequestEntityTooLarge, Code: pb.ErrorCode_ERROR_CODE_PAYLOAD_TOO_LARGE, Message: "本文超過 4 KiB"})
			return
		}
		h.fail(w, format, invalid("讀不到本文"))
		return
	}
	if !known {
		h.fail(w, format, invalid("Content-Type 只收 "+typeProto+" 或 "+typeJSON))
		return
	}
	if r.URL.Path == DescribePath {
		if err = decode(format, body, &pb.DescribeRequest{}); err != nil {
			h.fail(w, format, invalid("本文解不開"))
			return
		}
		h.write(w, r, format, http.StatusOK, h.b.Describe())
		return
	}
	var req pb.QueryStatsRequest
	if err = decode(format, body, &req); err != nil {
		h.fail(w, format, invalid("本文解不開"))
		return
	}
	backoffice := scope == svclink.ScopeBackoffice()
	if backoffice {
		if err = CheckScope(scope, &req); err != nil {
			h.fail(w, format, &Error{Status: http.StatusForbidden, Code: pb.ErrorCode_ERROR_CODE_FORBIDDEN, Message: err.Error()})
			return
		}
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		h.fail(w, format, &Error{Status: http.StatusServiceUnavailable, Code: pb.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "同時處理的查詢已滿", RetryAfterMS: busyRetryMS})
		return
	}
	res, err := h.b.Query(r.Context(), &req, Exclusion{emptyDrill: backoffice})
	var e *Error
	switch {
	case err == nil && res == nil:
		h.logger.ErrorContext(r.Context(), "統計查詢沒有回應也沒有錯誤")
		h.fail(w, format, unavailable())
		return
	case errors.As(err, &e) && e != nil && e.Status >= 400 && e.Status <= 599:
		h.fail(w, format, e)
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "統計查詢失敗", "err", err)
		h.fail(w, format, unavailable())
		return
	}
	if backoffice {
		dropEmptyDrill(&req, res)
	}
	h.write(w, r, format, http.StatusOK, res)
}

func unavailable() *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: pb.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "暫時無法查詢", RetryAfterMS: busyRetryMS}
}

func invalid(msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: msg}
}

func decode(format string, b []byte, m proto.Message) error {
	if format == typeJSON {
		return protojson.Unmarshal(b, m) //nolint:wrapcheck // 呼叫端只看有沒有錯
	}
	return proto.Unmarshal(b, m) //nolint:wrapcheck // 呼叫端只看有沒有錯
}

func (h *shell) fail(w http.ResponseWriter, format string, e *Error) {
	if e.RetryAfterMS > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((e.RetryAfterMS+999)/1000)))
	}
	h.write(w, nil, format, e.Status, &pb.Error{Code: e.Code, Message: e.Message, RetryAfterMs: e.RetryAfterMS})
}

func (h *shell) write(w http.ResponseWriter, r *http.Request, format string, status int, m proto.Message) {
	var (
		b   []byte
		err error
	)
	if format == typeJSON {
		b, err = protojson.Marshal(m)
	} else {
		b, err = proto.Marshal(m)
	}
	if err != nil {
		if r != nil {
			h.logger.ErrorContext(r.Context(), "編碼統計回應失敗", "err", err)
		}
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", format)
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
