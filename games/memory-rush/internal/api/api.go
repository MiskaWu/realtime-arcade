// Package api 是 HTTPS 路由（protocol.md §4）：訪客登入、配對、排行榜、重播、健康檢查與靜態檔。
package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 參數。
const (
	JoinTimeout       = 5 * time.Second // 長輪詢的伺服器端上限
	LeaderboardTTL    = 5 * time.Second
	LeaderboardLimit  = 20
	LeaderboardMax    = 100
	maxBodyBytes      = 4 << 10
	bodyReadTimeout   = 5 * time.Second // 讀請求本文的期限（公開埠不設 ReadTimeout，見 decode）
	busyRetryAfterSec = 2
)

// wsURL 是 JoinMatchResponse.ws_url：對服務根解析的相對參照（protocol.md §4「網址的基準」）。
// 不以 / 開頭：遊戲掛在網址前綴底下時（edge-caddy 剝掉前綴再轉來），用戶端才會連到前綴底下的 /v1/ws，而不是網站根目錄。
const wsURL = "v1/ws"

// Matcher 是配對器（match.Manager）。
type Matcher interface {
	Join(ctx context.Context, p match.Player) (match.Ticket, error)
}

// Store 是 api 用到的持久層方法。
type Store interface {
	CreatePlayer(ctx context.Context, p store.Player) error
	DailyLeaderboard(ctx context.Context, day string, limit int) ([]store.LeaderRow, error)
	GetReplay(ctx context.Context, matchID string) (store.Replay, error)
	Ping(ctx context.Context) error
}

// HashLookup 查某房某 tick 的狀態雜湊（只在測試模式掛上 /debug/hash）。
type HashLookup func(ctx context.Context, roomID string, tick uint32) (uint64, bool)

// Config 是 api 的依賴。
type Config struct {
	Signer     *session.Signer
	Matcher    Matcher
	Store      Store
	WS         http.Handler // GET /v1/ws（room.Hub）
	Hash       HashLookup   // nil 表示不掛 /debug/hash
	Web        fs.FS        // 前端靜態檔；nil 表示不提供。由呼叫端以 os.OpenRoot 開好，名稱含「..」或符號連結指到目錄外都讀不到
	Clock      clock.Clock
	Logger     *slog.Logger
	Guests     *sourcelimit.Rate  // 訪客登入的每來源限流（protocol.md §4）
	Conns      *sourcelimit.Conns // /v1/ws 的每來源連線上限（protocol.md §5）：升級之前就擋
	Proxies    []netip.Addr       // 受信任的反向代理（部署平台的 edge-caddy）；空表示不在代理後面，來源一律是 TCP 對端
	Drill      KeyMatcher         // 演練憑證（MR_DRILL_KEY，opsmetrics.Keys）；nil 或空表示沒開演練登入，一律 404
	DrillFails *sourcelimit.Rate  // 演練登入失敗的每來源上限（protocol.md §4；NewDrillFails）：來源和訪客登入相同；nil 時 New 把演練登入關掉（不給上限就不讓人猜憑證）
}

// KeyMatcher 比對請求帶來的憑證（opsmetrics.Keys 的 Match：常數時間、空的一律不符）。
type KeyMatcher interface {
	Match(presented string) bool
}

// Server 是 HTTP 處理器。
type Server struct {
	cfg      Config
	draining atomic.Bool

	lbMu    sync.Mutex
	lbCache map[string]lbEntry
}

type lbEntry struct {
	at   time.Time
	resp *pb.GetDailyLeaderboardResponse
}

// New 建立處理器。沒給演練登入的失敗上限（DrillFails 為 nil）時把演練登入關掉：
// 不給上限就不讓人猜演練憑證，回應和沒開演練登入一樣（404）。
func New(cfg Config) *Server {
	if cfg.DrillFails == nil {
		cfg.Drill = nil
	}
	return &Server{cfg: cfg, lbCache: map[string]lbEntry{}}
}

// Drain 讓 /readyz 回 503（backend.md §8 第 1 步）。
func (s *Server) Drain() { s.draining.Store(true) }

// Handler 回傳路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", s.guestLogin)
	// 不限方法：非 POST 也由 drillLogin 當成失敗、計入上限（限了方法的話，其他方法落到下面 /v1/ 的 404，不計次）。
	mux.HandleFunc("/v1/auth/drill", s.drillLogin)
	mux.HandleFunc("POST /v1/match/join", s.joinMatch)
	mux.HandleFunc("GET /v1/leaderboard/daily", s.leaderboard)
	mux.HandleFunc("GET /v1/replays/{match_id}", s.getReplay)
	if s.cfg.WS != nil {
		mux.Handle("GET /v1/ws", s.cfg.Conns.Middleware(s.clientIP, s.cfg.WS))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeText(w, http.StatusOK, "ok") })
	mux.HandleFunc("GET /readyz", s.readyz)
	if s.cfg.Hash != nil {
		mux.HandleFunc("GET /debug/hash", s.debugHash)
	}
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
	name := session.DisplayName(req.GetDisplayName(), ids.Uint64())
	s.issue(w, r, store.Player{ID: ids.UUID(), Name: name}) // 訪客永遠是真人：沒有演練身分
}

// issue 建立玩家並簽發登入 token；演練身分照 p 簽進去（訪客登入兩欄是空的）。
func (s *Server) issue(w http.ResponseWriter, r *http.Request, p store.Player) {
	if err := s.cfg.Store.CreatePlayer(r.Context(), p); err != nil {
		s.internal(w, r, "建立玩家失敗", err)
		return
	}
	claims := accessClaims{Claims: session.Claims{Kind: session.KindAccess, Sub: p.ID, Name: p.Name}, Drill: p.Drill, Cohort: p.Cohort}
	tok, err := s.cfg.Signer.Sign(&claims, s.cfg.Clock.Now(), session.AccessTTL)
	if err != nil {
		s.internal(w, r, "簽發 access token 失敗", err)
		return
	}
	s.write(w, r, http.StatusOK, &pb.GuestLoginResponse{
		PlayerId: p.ID, DisplayName: p.Name, AccessToken: tok, ExpiresAt: claims.Exp,
	})
}

func (s *Server) joinMatch(w http.ResponseWriter, r *http.Request) {
	claims, ok := s.bearer(w, r)
	if !ok {
		return
	}
	var req pb.JoinMatchRequest
	if !s.decode(w, r, &req) {
		return
	}
	if req.GetProtocolVersion() != replay.ProtocolVersion {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), JoinTimeout)
	defer cancel()
	t, err := s.cfg.Matcher.Join(ctx, match.Player{ID: claims.Sub, Name: claims.Name, Drill: claims.Drill})
	switch {
	case err == nil:
	case errors.Is(err, match.ErrBusy), errors.Is(err, context.DeadlineExceeded):
		w.Header().Set("Retry-After", strconv.Itoa(busyRetryAfterSec))
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_SERVER_BUSY)
		return
	case errors.Is(err, match.ErrShuttingDown):
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN)
		return
	case errors.Is(err, match.ErrSuperseded):
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_REPLACED)
		return
	case r.Context().Err() != nil:
		return // 用戶端已離開
	default:
		s.internal(w, r, "配對失敗", err)
		return
	}
	tok, err := s.cfg.Signer.Sign(&room.TokenClaims{
		Claims: session.Claims{Kind: room.TokenKind, Sub: claims.Sub}, Room: t.RoomID, Match: t.MatchID, Seat: uint32(t.Seat),
	}, s.cfg.Clock.Now(), room.TokenTTL)
	if err != nil {
		s.internal(w, r, "簽發 room token 失敗", err)
		return
	}
	s.write(w, r, http.StatusOK, &pb.JoinMatchResponse{
		RoomId: t.RoomID, MatchId: t.MatchID, Seat: uint32(t.Seat), WsUrl: wsURL, RoomToken: tok,
	})
}

func (s *Server) leaderboard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := s.cfg.Clock.Now()
	day := q.Get("day")
	if day == "" {
		day = store.Day(now)
	} else if _, err := time.Parse(time.DateOnly, day); err != nil {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	limit := LeaderboardLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > LeaderboardMax {
			s.fail(w, r, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
			return
		}
		limit = n
	}
	key := day + "/" + strconv.Itoa(limit)
	s.lbMu.Lock()
	e, ok := s.lbCache[key]
	s.lbMu.Unlock()
	if !ok || now.Sub(e.at) >= LeaderboardTTL {
		rows, err := s.cfg.Store.DailyLeaderboard(r.Context(), day, limit)
		if err != nil {
			s.internal(w, r, "查排行榜失敗", err)
			return
		}
		resp := &pb.GetDailyLeaderboardResponse{Day: day, Entries: make([]*pb.LeaderboardEntry, len(rows))}
		for i, row := range rows {
			resp.Entries[i] = &pb.LeaderboardEntry{
				Rank: uint32(i + 1), PlayerId: row.PlayerID, DisplayName: row.Name, // 最多 100 列
				BestScore: row.BestScore, MatchesPlayed: row.MatchesPlayed,
			}
		}
		e = lbEntry{at: now, resp: resp}
		s.lbMu.Lock()
		if len(s.lbCache) > 256 {
			clear(s.lbCache)
		}
		s.lbCache[key] = e
		s.lbMu.Unlock()
	}
	w.Header().Set("Cache-Control", "public, max-age=5")
	s.write(w, r, http.StatusOK, e.resp)
}

func (s *Server) getReplay(w http.ResponseWriter, r *http.Request) {
	rec, err := s.cfg.Store.GetReplay(r.Context(), r.PathValue("match_id"))
	if errors.Is(err, store.ErrNotFound) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
		return
	}
	if err != nil {
		s.internal(w, r, "讀重播失敗", err)
		return
	}
	resp := &pb.GetReplayResponse{Replay: &pb.ReplayLog{}, Result: &pb.RoundResult{}}
	if err := proto.Unmarshal(rec.Log, resp.GetReplay()); err != nil {
		s.internal(w, r, "解碼重播失敗", err)
		return
	}
	if err := proto.Unmarshal(rec.Result, resp.GetResult()); err != nil {
		s.internal(w, r, "解碼局終結果失敗", err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	s.write(w, r, http.StatusOK, resp)
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() {
		writeText(w, http.StatusServiceUnavailable, "draining")
		return
	}
	if err := s.cfg.Store.Ping(r.Context()); err != nil {
		writeText(w, http.StatusServiceUnavailable, "store unavailable")
		return
	}
	writeText(w, http.StatusOK, "ready")
}

// debugHash 回 16 個十六進位字元；查不到回 404（frontend.md：e2e 比對雜湊用）。
func (s *Server) debugHash(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tick, err := strconv.ParseUint(q.Get("tick"), 10, 32)
	if err != nil {
		writeText(w, http.StatusBadRequest, "bad tick")
		return
	}
	h, ok := s.cfg.Hash(r.Context(), q.Get("room"), uint32(tick))
	if !ok {
		writeText(w, http.StatusNotFound, "not found")
		return
	}
	writeText(w, http.StatusOK, fmt.Sprintf("%016x", h))
}

// bearer 驗 access_token。
func (s *Server) bearer(w http.ResponseWriter, r *http.Request) (accessClaims, bool) {
	var c accessClaims
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
		return c, false
	}
	if err := s.cfg.Signer.Verify(strings.TrimSpace(raw), session.KindAccess, s.cfg.Clock.Now(), &c); err != nil {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
		return c, false
	}
	return c, true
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

// httpStatus 是 protocol.md §6 的對照表。
var httpStatus = map[pb.ErrorCode]int{
	pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED:     http.StatusUnauthorized,
	pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT:    http.StatusBadRequest,
	pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION: http.StatusUpgradeRequired,
	pb.ErrorCode_ERROR_CODE_ROOM_NOT_FOUND:      http.StatusNotFound,
	pb.ErrorCode_ERROR_CODE_ROOM_FULL:           http.StatusConflict,
	pb.ErrorCode_ERROR_CODE_RATE_LIMITED:        http.StatusTooManyRequests,
	pb.ErrorCode_ERROR_CODE_SERVER_BUSY:         http.StatusServiceUnavailable,
	pb.ErrorCode_ERROR_CODE_REPLACED:            http.StatusConflict,
	pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN:       http.StatusServiceUnavailable,
	pb.ErrorCode_ERROR_CODE_NOT_FOUND:           http.StatusNotFound,
	pb.ErrorCode_ERROR_CODE_INTERNAL:            http.StatusInternalServerError,
}

// fail 寫出 Error 本文；message 只放列舉名稱，不含個資、SQL 或堆疊（protocol.md §6）。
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
