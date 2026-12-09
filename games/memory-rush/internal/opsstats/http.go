package opsstats

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/keyring"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 端點路徑（SPEC §2）。只掛在統計監聽埠。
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

// Backend 是統計端點背後的服務（*Service 實作）。介面定義在使用端：測試換成會停住的替身，才量得到同時查詢的上限。
type Backend interface {
	Describe() *pb.DescribeResponse
	Query(ctx context.Context, req *pb.QueryStatsRequest) (*pb.QueryStatsResponse, error)
}

// Handler 是統計監聽埠的路由：先驗營運金鑰（在讀本文、占用同時查詢的名額之前），再依路徑分派。
// 日誌不記 Authorization 標頭與金鑰（SPEC §2）。
func Handler(s Backend, keys *keyring.Ring, logger *slog.Logger) http.Handler {
	h := &handler{svc: s, keys: keys, logger: logger, slots: make(chan struct{}, maxConcurrent)}
	return h
}

type handler struct {
	svc    Backend
	keys   *keyring.Ring
	logger *slog.Logger
	slots  chan struct{}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	format := typeProto
	if tok, ok := keyring.Bearer(r.Header.Get("Authorization")); !ok || !h.keys.Match(tok) {
		h.fail(w, format, &Error{Status: http.StatusUnauthorized, Code: pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED, Message: "需要營運金鑰"})
		return
	}
	if r.Method != http.MethodPost || (r.URL.Path != DescribePath && r.URL.Path != StatsPath) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mt != typeProto && mt != typeJSON) {
		h.fail(w, format, invalid("Content-Type 只收 %s 或 %s", typeProto, typeJSON))
		return
	}
	format = mt
	if r.URL.Path == StatsPath {
		select {
		case h.slots <- struct{}{}:
			defer func() { <-h.slots }()
		default:
			h.fail(w, format, &Error{Status: http.StatusServiceUnavailable, Code: pb.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "同時處理的查詢已滿", RetryAfterMS: busyRetryMS})
			return
		}
	}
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
	if r.URL.Path == DescribePath {
		var req pb.DescribeRequest
		if err = decode(format, body, &req); err != nil {
			h.fail(w, format, invalid("本文解不開"))
			return
		}
		h.write(w, r, format, http.StatusOK, h.svc.Describe())
		return
	}
	var req pb.QueryStatsRequest
	if err = decode(format, body, &req); err != nil {
		h.fail(w, format, invalid("本文解不開"))
		return
	}
	res, err := h.svc.Query(r.Context(), &req)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			h.logger.ErrorContext(r.Context(), "統計查詢失敗", "err", err)
			e = &Error{Status: http.StatusServiceUnavailable, Code: pb.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "暫時無法查詢", RetryAfterMS: busyRetryMS}
		}
		h.fail(w, format, e)
		return
	}
	h.write(w, r, format, http.StatusOK, res)
}

func decode(format string, b []byte, m proto.Message) error {
	if format == typeJSON {
		return protojson.Unmarshal(b, m) //nolint:wrapcheck // 呼叫端只看有沒有錯
	}
	return proto.Unmarshal(b, m) //nolint:wrapcheck // 呼叫端只看有沒有錯
}

func (h *handler) fail(w http.ResponseWriter, format string, e *Error) {
	if e.RetryAfterMS > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((e.RetryAfterMS+999)/1000)))
	}
	h.write(w, nil, format, e.Status, &pb.Error{Code: e.Code, Message: e.Message, RetryAfterMs: e.RetryAfterMS})
}

func (h *handler) write(w http.ResponseWriter, r *http.Request, format string, status int, m proto.Message) {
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
