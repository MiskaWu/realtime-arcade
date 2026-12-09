// Package api 是 HTTPS 路由：訪客登入、健康檢查與靜態檔；即時訊息走 /v1/ws（internal/table）。
//
// 待遷移：platform/ 還沒有 HTTP 的共用件，編解碼、限流與靜態檔從搶記憶體的 internal/api 複製（遊戲之間不得 import，憲法第 13 條）。
package api

import (
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/token"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// 參數。
const (
	MaxNameRunes    = 16
	maxBodyBytes    = 4 << 10
	bodyReadTimeout = 5 * time.Second // 讀請求本文的期限（公開埠不設 ReadTimeout，見 decode）
)

// wsURL 是 GuestLoginResponse.ws_url：對服務根解析的相對參照。
// 不以 / 開頭：遊戲掛在網址前綴底下時（edge-caddy 剝掉前綴再轉來），用戶端才會連到前綴底下的 /v1/ws，而不是網站根目錄。
const wsURL = "v1/ws"

// Config 是 api 的依賴。
type Config struct {
	Signer   *token.Signer
	WS       http.Handler    // GET /v1/ws（table.Table）
	Down     <-chan struct{} // 牌桌結束後關閉：/readyz 從此回 503
	Web      fs.FS           // 前端靜態檔；nil 表示不提供。由呼叫端以 os.OpenRoot 開好，名稱含「..」或符號連結指到目錄外都讀不到
	Clock    clock.Clock
	Logger   *slog.Logger
	GuestCap int          // 每 IP 每分鐘的訪客登入次數
	Proxies  []netip.Addr // 受信任的反向代理（部署平台的 edge-caddy）；空表示不在代理後面，來源一律是 TCP 對端
}

// Server 是 HTTP 處理器。
type Server struct {
	cfg      Config
	guests   *limiter
	draining atomic.Bool
}

// New 建立處理器。
func New(cfg Config) *Server {
	return &Server{cfg: cfg, guests: newLimiter(cfg.GuestCap, time.Minute)}
}

// Drain 讓 /readyz 回 503。
func (s *Server) Drain() { s.draining.Store(true) }

// Handler 回傳路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", s.guestLogin)
	mux.Handle("GET /v1/ws", s.cfg.WS)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ok") })
	mux.HandleFunc("GET /readyz", s.readyz)
	apiNotFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND) })
	mux.Handle("/v1/", apiNotFound)
	mux.Handle("/", staticHandler(s.cfg.Web, apiNotFound))
	return securityHeaders(mux)
}

func (s *Server) guestLogin(w http.ResponseWriter, r *http.Request) {
	if !s.guests.allow(s.clientIP(r), s.cfg.Clock.Now()) {
		w.Header().Set("Retry-After", "60")
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_RATE_LIMITED)
		return
	}
	var req pb.GuestLoginRequest
	if !s.decode(w, r, &req) {
		return
	}
	name := cleanName(req.GetDisplayName())
	if name == "" {
		name = fmt.Sprintf("Guest-%04d", ids.Uint64()%10000)
	}
	// 積分在連上牌桌時才發（table.join）：只登入不進桌的不佔帳本。
	id, now := ids.UUID(), s.cfg.Clock.Now()
	tok, err := s.cfg.Signer.Sign(token.Claims{Sub: id, Name: name}, now, token.AccessTTL)
	if err != nil {
		s.internal(w, r, "簽發 access token 失敗", err)
		return
	}
	s.write(w, r, http.StatusOK, &pb.GuestLoginResponse{
		PlayerId: id, DisplayName: name, AccessToken: tok, ExpiresAt: now.Add(token.AccessTTL).Unix(),
		WsUrl: wsURL, Balance: ledger.NewPlayerGrant,
	})
}

// cleanName 去掉控制字元與前後空白，截到 16 個字元（proto 註解：伺服器會過濾）。
func cleanName(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxNameRunes {
		s = strings.TrimSpace(string([]rune(s)[:MaxNameRunes]))
	}
	return s
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if s.draining.Load() {
		writeText(w, http.StatusServiceUnavailable, "draining")
		return
	}
	select {
	case <-s.cfg.Down:
		writeText(w, http.StatusServiceUnavailable, "table down")
	default:
		writeText(w, http.StatusOK, "ready")
	}
}

// --- 編解碼與錯誤 ---

func wantsJSON(h string) bool { return strings.Contains(h, "application/json") }

func (s *Server) decode(w http.ResponseWriter, r *http.Request, m proto.Message) bool {
	// 公開埠不設 http.Server.ReadTimeout（會連升級後的 WebSocket 一起切掉），慢慢送本文的連線在這裡斷。
	// 不支援的 ResponseWriter（單元測試的 recorder）回錯誤，照常讀。
	_ = http.NewResponseController(w).SetReadDeadline(s.cfg.Clock.Now().Add(bodyReadTimeout))
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		if wantsJSON(r.Header.Get("Content-Type")) {
			err = protojson.Unmarshal(b, m)
		} else {
			err = proto.Unmarshal(b, m)
		}
	}
	if err != nil {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		return false
	}
	return true
}

func (s *Server) write(w http.ResponseWriter, r *http.Request, status int, m proto.Message) {
	var (
		b   []byte
		err error
	)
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

// httpStatus 是 HTTPS 會用到的錯誤碼；其餘只出現在 WebSocket。
var httpStatus = map[pb.ErrorCode]int{
	pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT: http.StatusBadRequest,
	pb.ErrorCode_ERROR_CODE_RATE_LIMITED:     http.StatusTooManyRequests,
	pb.ErrorCode_ERROR_CODE_NOT_FOUND:        http.StatusNotFound,
	pb.ErrorCode_ERROR_CODE_INTERNAL:         http.StatusInternalServerError,
}

// fail 寫出 Error 本文；message 只放列舉名稱，不含個資或堆疊。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, code pb.ErrorCode) {
	status, ok := httpStatus[code]
	if !ok {
		status = http.StatusInternalServerError
	}
	s.write(w, r, status, &pb.Error{Code: code, Message: code.String()})
}

func (s *Server) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	s.cfg.Logger.ErrorContext(r.Context(), what, "path", r.URL.Path, "err", err)
	s.fail(w, r, pb.ErrorCode_ERROR_CODE_INTERNAL)
}

func writeText(w http.ResponseWriter, status int, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, s)
}
