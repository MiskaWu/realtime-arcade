// Package api 是 HTTPS 路由：訪客登入、健康檢查與靜態檔；即時訊息走 /v1/ws（internal/table），演練 bot 走 /v1/ws/drill。
//
// 待遷移：platform/ 還沒有 HTTP 的共用件，編解碼、限流與靜態檔從搶記憶體的 internal/api 複製（遊戲之間不得 import，憲法第 13 條）。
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

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 參數。
const (
	maxBodyBytes    = 4 << 10
	bodyReadTimeout = 5 * time.Second // 讀請求本文的期限（公開埠不設 ReadTimeout，見 decode）
)

// wsURL 是 GuestLoginResponse.ws_url：對服務根解析的相對參照。
// 不以 / 開頭：遊戲掛在網址前綴底下時（edge-caddy 剝掉前綴再轉來），用戶端才會連到前綴底下的 /v1/ws，而不是網站根目錄。
const wsURL = "v1/ws"

// drillWSURL 是演練登入回應的 ws_url：演練桌（platform/opsmetrics/SPEC.md §9「演練與真人不同房」）。
const drillWSURL = "v1/ws/drill"

// Config 是 api 的依賴。
type Config struct {
	Signer  *session.Signer // 簽發者是 baccarat 的登入憑證（platform/session）
	WS      http.Handler    // GET /v1/ws（table.Table）
	Down    <-chan struct{} // 牌桌結束後關閉：/readyz 從此回 503
	Web     fs.FS           // 前端靜態檔；nil 表示不提供。由呼叫端以 os.OpenRoot 開好，名稱含「..」或符號連結指到目錄外都讀不到
	Clock   clock.Clock
	Logger  *slog.Logger
	Guests  *sourcelimit.Rate  // 訪客登入的每來源限流（protocol.md §5.3）
	Conns   *sourcelimit.Conns // /v1/ws 的每來源連線上限（protocol.md §5.3）：升級之前就擋
	Proxies []netip.Addr       // 受信任的反向代理（部署平台的 edge-caddy）；空表示不在代理後面，來源一律是 TCP 對端
	Drill   KeyMatcher         // 演練憑證（opsmetrics.Keys，目前與上一把）；nil 表示不開演練登入（platform/opsmetrics/SPEC.md §3）
	DrillWS http.Handler       // GET /v1/ws/drill（演練桌）；nil 表示沒有演練桌，演練登入也不開
	// DrillFails 是演練登入失敗的每來源上限（NewDrillFails）：每個請求先扣一個、憑證對了才退回。沒開演練登入也要給：
	// 那時每個請求都是失敗，照樣計數。
	DrillFails *sourcelimit.Rate
}

// KeyMatcher 比對請求帶來的憑證（opsmetrics.Keys 的 Match：常數時間、空的一律不符）。定義在使用端，測試可以換成會停住的替身。
type KeyMatcher interface {
	Match(presented string) bool
}

// Server 是 HTTP 處理器。
type Server struct {
	cfg      Config
	draining atomic.Bool
}

// New 建立處理器。沒有演練桌就不開演練登入：簽出去的演練憑證沒有桌可以進。
func New(cfg Config) *Server {
	if cfg.DrillWS == nil {
		cfg.Drill = nil
	}
	return &Server{cfg: cfg}
}

// Drain 讓 /readyz 回 503。
func (s *Server) Drain() { s.draining.Store(true) }

// Handler 回傳路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", s.guestLogin)
	mux.HandleFunc("POST /v1/auth/drill", s.drillLogin)
	// 每來源的連線上限在升級之前就擋（429、503），放行的連線帶著票交給牌桌，握手完成時由牌桌回報（platform/sourcelimit）
	mux.Handle("GET /v1/ws", s.cfg.Conns.Middleware(s.clientIP, s.cfg.WS))
	if s.cfg.DrillWS != nil { // 演練桌：同一份每來源上限，演練 bot 和真人的連線一起算
		mux.Handle("GET /v1/ws/drill", s.cfg.Conns.Middleware(s.clientIP, s.cfg.DrillWS))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ok") })
	mux.HandleFunc("GET /readyz", s.readyz)
	apiNotFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND) })
	mux.Handle("/v1/", apiNotFound)
	mux.Handle("/", staticHandler(s.cfg.Web, apiNotFound))
	return securityHeaders(mux)
}

func (s *Server) guestLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Guests.Allow(s.clientIP(r), s.cfg.Clock.Now()) {
		w.Header().Set("Retry-After", "60")
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_RATE_LIMITED)
		return
	}
	var req pb.GuestLoginRequest
	if !s.decode(w, r, &req) {
		return
	}
	// 取名規則（去控制與格式字元、截到 16 字、空的給 Guest-NNNN）由 platform/session 統一；訪客的玩家編號是 UUID，永遠是真人（internal/drill）。
	s.issue(w, r, ids.UUID(), session.DisplayName(req.GetDisplayName(), ids.Uint64()), wsURL, s.cfg.Clock.Now())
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
