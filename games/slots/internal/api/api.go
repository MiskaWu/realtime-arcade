// Package api 是老虎機的 HTTPS 路由：訪客登入、健康檢查、WebSocket 的入口與前端靜態檔。
// 待遷移：登入、限流與來源位址從 games/memory-rush/internal/api 複製，platform/session 與 platform/runtime 交付後改用它們。
package api

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

const (
	maxBodyBytes    = 4 << 10
	bodyReadTimeout = 5 * time.Second // 公開埠不設 http.Server.ReadTimeout（會連升級後的 WebSocket 一起切掉）
)

// Signer 簽發訪客憑證。
type Signer interface {
	Sign(player string, now time.Time) (token string, exp time.Time, err error)
}

// Config 是 api 的依賴。
type Config struct {
	Signer      Signer
	WS          http.Handler // GET /v1/ws
	Web         fs.FS        // 前端靜態檔；nil 表示不提供。由呼叫端以 os.OpenRoot 開好
	Clock       clock.Clock
	Logger      *slog.Logger
	GuestPerMin int          // 每個來源位址每分鐘的訪客登入次數
	Proxies     []netip.Addr // 受信任的反向代理；空表示不在代理後面，來源一律是 TCP 對端
	Drill       KeyMatcher   // 演練憑證（keyring.Ring）；nil、nil 的 Ring 或空的 Ring = 演練登入關閉
}

// KeyMatcher 比對請求帶來的演練憑證（keyring.Ring 的 Match：常數時間、空的與 nil 的一律不符）。
type KeyMatcher interface {
	Match(presented string) bool
}

// Server 是 HTTP 處理器。
type Server struct {
	cfg        Config
	guests     *limiter
	drillFails *limiter // 演練登入的失敗次數（每個來源位址）
	draining   atomic.Bool
}

// New 建立處理器。
func New(cfg Config) *Server {
	return &Server{cfg: cfg, guests: newLimiter(cfg.GuestPerMin, time.Minute), drillFails: newLimiter(drillFailsPerMin, time.Minute)}
}

// Drain 讓 /readyz 回 503。
func (s *Server) Drain() { s.draining.Store(true) }

// Handler 回傳路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", s.guestLogin)
	mux.HandleFunc("POST /v1/auth/drill", s.drillLogin)
	mux.Handle("GET /v1/ws", s.cfg.WS)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if s.draining.Load() {
			writeText(w, http.StatusServiceUnavailable, "draining")
			return
		}
		writeText(w, http.StatusOK, "ready")
	})
	notFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, http.StatusNotFound, pb.ApiErrorCode_API_ERROR_CODE_NOT_FOUND)
	})
	mux.Handle("/v1/", notFound)
	mux.Handle("/", staticHandler(s.cfg.Web, notFound))
	return securityHeaders(mux)
}

func (s *Server) guestLogin(w http.ResponseWriter, r *http.Request) {
	if !s.guests.allow(s.clientIP(r), s.cfg.Clock.Now()) {
		w.Header().Set("Retry-After", "60")
		s.fail(w, r, http.StatusTooManyRequests, pb.ApiErrorCode_API_ERROR_CODE_RATE_LIMITED)
		return
	}
	// 不支援期限的 ResponseWriter（單元測試的 recorder）回錯誤，照常讀。
	_ = http.NewResponseController(w).SetReadDeadline(s.cfg.Clock.Now().Add(bodyReadTimeout))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	var req pb.GuestLoginRequest
	if err == nil {
		if wantsJSON(r.Header.Get("Content-Type")) {
			err = protojson.Unmarshal(body, &req)
		} else {
			err = proto.Unmarshal(body, &req)
		}
	}
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, pb.ApiErrorCode_API_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	player := ids.UUID()
	tok, exp, err := s.cfg.Signer.Sign(player, s.cfg.Clock.Now())
	if err != nil {
		s.cfg.Logger.ErrorContext(r.Context(), "簽發憑證失敗", "err", err)
		s.fail(w, r, http.StatusInternalServerError, pb.ApiErrorCode_API_ERROR_CODE_INTERNAL)
		return
	}
	s.write(w, r, http.StatusOK, &pb.GuestLoginResponse{PlayerId: player, AccessToken: tok, ExpiresAt: exp.Unix()})
}

func wantsJSON(h string) bool { return strings.Contains(h, "application/json") }

func (s *Server) write(w http.ResponseWriter, r *http.Request, status int, m proto.Message) {
	var (
		b   []byte
		err error
	)
	w.Header().Set("Cache-Control", "no-store")
	if wantsJSON(r.Header.Get("Accept")) {
		w.Header().Set("Content-Type", "application/json")
		b, err = protojson.Marshal(m)
	} else {
		w.Header().Set("Content-Type", "application/x-protobuf")
		b, err = proto.Marshal(m)
	}
	if err != nil {
		s.cfg.Logger.ErrorContext(r.Context(), "編碼回應失敗", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// fail 寫出 ApiError 本文；message 只放列舉名稱。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, status int, code pb.ApiErrorCode) {
	s.write(w, r, status, &pb.ApiError{Code: code, Message: code.String()})
}

func writeText(w http.ResponseWriter, status int, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, s)
}
