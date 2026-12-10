package statsfake

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

const maxBody = 4 << 10 // 請求本文上限 4 KiB（SPEC §4）

// errUnsupportedType 是本文的內容格式不是 protobuf 或 JSON。
var errUnsupportedType = errors.New("不收的內容格式")

// Handler 把替身掛成統計監聽埠的 HTTP 端點（SPEC §2），給後台的 HTTP 用戶端測試與本機展示用。
// 金鑰比較照 SPEC §2：先做成固定長度的 HMAC 再以固定時間比較，驗證在解析本文之前。
func Handler(f *Fake, key string) http.Handler {
	mac := func(s string) []byte {
		h := hmac.New(sha256.New, []byte("statsfake"))
		h.Write([]byte(s))
		return h.Sum(nil)
	}
	want := mac(key)
	mux := http.NewServeMux()
	serve := func(newReq func() proto.Message, call func(context.Context, proto.Message) (proto.Message, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctype := r.Header.Get("Content-Type")
			asJSON := strings.HasPrefix(ctype, "application/json")
			writeErr := func(status int, code opsv1.ErrorCode, msg string) {
				writeMsg(w, asJSON, status, &opsv1.Error{Code: code, Message: msg})
			}
			got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !hmac.Equal(mac(got), want) {
				writeErr(http.StatusUnauthorized, opsv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, "營運金鑰不正確")
				return
			}
			if r.Method != http.MethodPost {
				writeErr(http.StatusBadRequest, opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "只收 POST")
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			if err != nil || len(raw) > maxBody {
				writeErr(http.StatusRequestEntityTooLarge, opsv1.ErrorCode_ERROR_CODE_PAYLOAD_TOO_LARGE, "本文過大")
				return
			}
			in := newReq()
			switch {
			case asJSON:
				err = protojson.Unmarshal(raw, in)
			case strings.HasPrefix(ctype, "application/x-protobuf"):
				err = proto.Unmarshal(raw, in)
			default:
				err = errUnsupportedType
			}
			if err != nil {
				writeErr(http.StatusBadRequest, opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "本文解不開")
				return
			}
			out, err := call(r.Context(), in)
			if err != nil {
				var se *statsapi.Error
				if errors.As(err, &se) {
					writeErr(se.HTTPStatus, se.Code, se.Message)
					return
				}
				writeErr(http.StatusServiceUnavailable, opsv1.ErrorCode_ERROR_CODE_UNAVAILABLE, "暫時無法回答")
				return
			}
			writeMsg(w, asJSON, http.StatusOK, out)
		}
	}
	mux.Handle("/arcadeops/v1/describe", serve(func() proto.Message { return &opsv1.DescribeRequest{} },
		func(ctx context.Context, m proto.Message) (proto.Message, error) {
			return f.Describe(ctx, m.(*opsv1.DescribeRequest))
		}))
	mux.Handle("/arcadeops/v1/stats", serve(func() proto.Message { return &opsv1.QueryStatsRequest{} },
		func(ctx context.Context, m proto.Message) (proto.Message, error) {
			return f.QueryStats(ctx, m.(*opsv1.QueryStatsRequest))
		}))
	return mux
}

func writeMsg(w http.ResponseWriter, asJSON bool, status int, m proto.Message) {
	var raw []byte
	var err error
	if asJSON {
		w.Header().Set("Content-Type", "application/json")
		raw, err = protojson.Marshal(m)
	} else {
		w.Header().Set("Content-Type", "application/x-protobuf")
		raw, err = proto.Marshal(m)
	}
	if err != nil {
		http.Error(w, "編碼失敗", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
