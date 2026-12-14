package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

// testSigner 用和正式組裝相同的簽發者（app.tokenIssuer）。
func testSigner(t *testing.T) *session.Signer {
	t.Helper()
	s, err := session.New("memoryrush", testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type fakeMatcher struct {
	ticket match.Ticket
	err    error
	got    []match.Player
}

func (f *fakeMatcher) Join(_ context.Context, p match.Player) (match.Ticket, error) {
	f.got = append(f.got, p)
	return f.ticket, f.err
}

type countingStore struct {
	*store.Memory
	mu      sync.Mutex
	lbCalls int
	pingErr error
}

func (c *countingStore) DailyLeaderboard(ctx context.Context, day string, limit int) ([]store.LeaderRow, error) {
	c.mu.Lock()
	c.lbCalls++
	c.mu.Unlock()
	return c.Memory.DailyLeaderboard(ctx, day, limit)
}

func (c *countingStore) Ping(context.Context) error { return c.pingErr }

type fixture struct {
	srv     *Server
	h       http.Handler
	matcher *fakeMatcher
	store   *countingStore
	signer  *session.Signer
}

func newFixture(t *testing.T, webDir string) *fixture {
	t.Helper()
	f := &fixture{
		matcher: &fakeMatcher{ticket: match.Ticket{RoomID: "room-1", MatchID: "match-1", Seat: 2}},
		store:   &countingStore{Memory: store.NewMemory()},
		signer:  testSigner(t),
	}
	var web fs.FS
	if webDir != "" {
		root, err := os.OpenRoot(webDir) // 與 app.New 相同的開法
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = root.Close() })
		web = root.FS()
	}
	f.srv = New(Config{
		Signer: f.signer, Matcher: f.matcher, Store: f.store, Web: web, Clock: clock.Real{},
		Logger: slog.New(slog.DiscardHandler),
		Guests: testGuests(t, 10), Conns: testConns(t, looseConns),
		Hash: func(_ context.Context, room string, tick uint32) (uint64, bool) {
			return 0xabc, room == "room-1" && tick == 20
		},
	})
	f.h = f.srv.Handler()
	return f
}

func (f *fixture) do(t *testing.T, method, target string, body proto.Message, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := proto.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, rd)
	req.Header.Set("Content-Type", "application/x-protobuf")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func decodeInto(t *testing.T, rec *httptest.ResponseRecorder, m proto.Message) {
	t.Helper()
	if err := proto.Unmarshal(rec.Body.Bytes(), m); err != nil {
		t.Fatalf("解碼回應失敗：%v（status %d）", err, rec.Code)
	}
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code pb.ErrorCode) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("HTTP 狀態應為 %d，實際 %d", status, rec.Code)
	}
	var e pb.Error
	decodeInto(t, rec, &e)
	if e.GetCode() != code || e.GetMessage() != code.String() {
		t.Fatalf("錯誤本文應為 %v（message 只放列舉名稱），實際 %v %q", code, e.GetCode(), e.GetMessage())
	}
}

func (f *fixture) login(t *testing.T, name string) *pb.GuestLoginResponse {
	t.Helper()
	rec := f.do(t, "POST", "/v1/auth/guest", &pb.GuestLoginRequest{DisplayName: name}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("登入失敗：%d", rec.Code)
	}
	var resp pb.GuestLoginResponse
	decodeInto(t, rec, &resp)
	return &resp
}

func TestGuestLoginIssuesAccessToken(t *testing.T) {
	f := newFixture(t, "")
	resp := f.login(t, "  Alice\u0000\u200b  ")
	if resp.GetDisplayName() != "Alice" {
		t.Errorf("名稱應去掉控制與格式字元及前後空白，實際 %q", resp.GetDisplayName())
	}
	var c session.Claims
	err := f.signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c)
	if err != nil || c.Sub != resp.GetPlayerId() || c.Name != "Alice" {
		t.Fatalf("access token 不符：%v %+v", err, c)
	}
	if err := f.signer.Verify(resp.GetAccessToken(), room.TokenKind, time.Now(), &room.TokenClaims{}); err == nil {
		t.Error("access token 不應能當 room token 用")
	}
}

func TestGuestNameRules(t *testing.T) {
	f := newFixture(t, "")
	cases := []struct{ in, want string }{
		{"記憶體大亨記憶體大亨記憶體大亨記憶體", "記憶體大亨記憶體大亨記憶體大亨記"},
		{"ok", "ok"},
	}
	for _, c := range cases {
		if got := f.login(t, c.in).GetDisplayName(); got != c.want {
			t.Errorf("cleanName(%q) = %q，應為 %q", c.in, got, c.want)
		}
	}
	if got := f.login(t, " \t ").GetDisplayName(); !strings.HasPrefix(got, "Guest-") || len(got) != len("Guest-0000") {
		t.Errorf("空名稱應由伺服器產生 Guest-NNNN，實際 %q", got)
	}
}

func TestGuestLoginRateLimitedPerIP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, "")
		login := func(ip string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/auth/guest", nil)
			req.RemoteAddr = ip + ":5555"
			rec := httptest.NewRecorder()
			f.h.ServeHTTP(rec, req)
			return rec
		}
		for i := range 10 {
			if rec := login("10.0.0.1"); rec.Code != http.StatusOK {
				t.Fatalf("第 %d 次應成功，實際 %d", i+1, rec.Code)
			}
		}
		rec := login("10.0.0.1")
		wantError(t, rec, http.StatusTooManyRequests, pb.ErrorCode_ERROR_CODE_RATE_LIMITED)
		if rec.Header().Get("Retry-After") == "" {
			t.Error("429 應帶 Retry-After")
		}
		if rec := login("10.0.0.2"); rec.Code != http.StatusOK {
			t.Errorf("其他 IP 不受影響，實際 %d", rec.Code)
		}
		time.Sleep(6 * time.Second) // synctest 假時鐘
		if rec := login("10.0.0.1"); rec.Code != http.StatusOK {
			t.Errorf("6 秒後應補回 1 次，實際 %d", rec.Code)
		}
		if rec := login("10.0.0.1"); rec.Code != http.StatusTooManyRequests {
			t.Errorf("只補回 1 次，實際 %d", rec.Code)
		}
	})
}

func TestJoinMatch(t *testing.T) {
	f := newFixture(t, "")
	access := f.login(t, "Bob")
	auth := map[string]string{"Authorization": "Bearer " + access.GetAccessToken()}
	ok := &pb.JoinMatchRequest{ProtocolVersion: replay.ProtocolVersion}

	t.Run("沒有 token 回 401", func(t *testing.T) {
		wantError(t, f.do(t, "POST", "/v1/match/join", ok, nil), http.StatusUnauthorized, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	})
	t.Run("room token 不能當 access token", func(t *testing.T) {
		rt, err := f.signer.Sign(&room.TokenClaims{Claims: session.Claims{Kind: room.TokenKind, Sub: "x"}}, time.Now(), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		wantError(t, f.do(t, "POST", "/v1/match/join", ok, map[string]string{"Authorization": "Bearer " + rt}),
			http.StatusUnauthorized, pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	})
	t.Run("協定版本不符回 426", func(t *testing.T) {
		wantError(t, f.do(t, "POST", "/v1/match/join", &pb.JoinMatchRequest{ProtocolVersion: 99}, auth),
			http.StatusUpgradeRequired, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION)
	})
	t.Run("成功時 room token 帶房間與座位", func(t *testing.T) {
		rec := f.do(t, "POST", "/v1/match/join", ok, auth)
		var resp pb.JoinMatchResponse
		decodeInto(t, rec, &resp)
		// ws_url 是對服務根解析的相對參照（protocol.md §4「網址的基準」）：以 / 開頭會讓掛在前綴底下的用戶端連到網站根目錄。
		if resp.GetRoomId() != "room-1" || resp.GetSeat() != 2 || resp.GetWsUrl() != "v1/ws" {
			t.Fatalf("回應不符：%v", &resp)
		}
		var c room.TokenClaims
		err := f.signer.Verify(resp.GetRoomToken(), room.TokenKind, time.Now(), &c)
		if err != nil || c.Sub != access.GetPlayerId() || c.Room != "room-1" || c.Match != "match-1" || c.Seat != 2 {
			t.Fatalf("room token 不符：%v %+v", err, c)
		}
		if p := f.matcher.got[len(f.matcher.got)-1]; p.ID != access.GetPlayerId() || p.Name != "Bob" {
			t.Errorf("配對者身分應來自 access token：%+v", p)
		}
	})
	errCases := []struct {
		err    error
		status int
		code   pb.ErrorCode
		retry  bool
	}{
		{match.ErrBusy, http.StatusServiceUnavailable, pb.ErrorCode_ERROR_CODE_SERVER_BUSY, true},
		{context.DeadlineExceeded, http.StatusServiceUnavailable, pb.ErrorCode_ERROR_CODE_SERVER_BUSY, true},
		{match.ErrShuttingDown, http.StatusServiceUnavailable, pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN, false},
		{match.ErrSuperseded, http.StatusConflict, pb.ErrorCode_ERROR_CODE_REPLACED, false},
		{errors.New("SELECT secret FROM boom"), http.StatusInternalServerError, pb.ErrorCode_ERROR_CODE_INTERNAL, false},
	}
	for _, c := range errCases {
		t.Run(c.code.String(), func(t *testing.T) {
			f.matcher.err = c.err
			defer func() { f.matcher.err = nil }()
			rec := f.do(t, "POST", "/v1/match/join", ok, auth)
			wantError(t, rec, c.status, c.code)
			if got := rec.Header().Get("Retry-After") != ""; got != c.retry {
				t.Errorf("Retry-After 存在 = %v，應為 %v", got, c.retry)
			}
			if strings.Contains(rec.Body.String(), "SELECT") {
				t.Error("錯誤本文不得帶內部錯誤內容")
			}
		})
	}
}

func TestJSONNegotiation(t *testing.T) {
	f := newFixture(t, "")
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/auth/guest", strings.NewReader(`{"displayName":"Json"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	var resp pb.GuestLoginResponse
	if err := protojson.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.GetDisplayName() != "Json" {
		t.Fatalf("JSON 往返失敗：%v %s", err, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type 應為 application/json，實際 %q", ct)
	}
	bad := f.do(t, "POST", "/v1/auth/guest", nil, nil)
	if bad.Code != http.StatusOK { // 空本文是合法的 protobuf（全預設值）
		t.Errorf("空本文應視為空名稱，實際 %d", bad.Code)
	}
	garbage := httptest.NewRequestWithContext(t.Context(), "POST", "/v1/match/join", strings.NewReader("\xff\xff\xff"))
	garbage.Header.Set("Authorization", "Bearer "+f.login(t, "g").GetAccessToken())
	rec = httptest.NewRecorder()
	f.h.ServeHTTP(rec, garbage)
	wantError(t, rec, http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
}

func TestLeaderboardValidationAndCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, "")
		for _, q := range []string{"?day=2026-13-01", "?day=yesterday", "?limit=0", "?limit=101", "?limit=x"} {
			wantError(t, f.do(t, "GET", "/v1/leaderboard/daily"+q, nil, nil), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		}
		var resp pb.GetDailyLeaderboardResponse
		decodeInto(t, f.do(t, "GET", "/v1/leaderboard/daily", nil, nil), &resp)
		if resp.GetDay() != store.Day(time.Now()) { // synctest 假時鐘
			t.Errorf("預設應為台北時區的今天，實際 %q", resp.GetDay())
		}
		f.do(t, "GET", "/v1/leaderboard/daily", nil, nil)
		if f.store.lbCalls != 1 {
			t.Errorf("5 秒內應走快取，查了 %d 次", f.store.lbCalls)
		}
		time.Sleep(LeaderboardTTL) // synctest 假時鐘
		f.do(t, "GET", "/v1/leaderboard/daily", nil, nil)
		if f.store.lbCalls != 2 {
			t.Errorf("過期後應重查，查了 %d 次", f.store.lbCalls)
		}
	})
}

func TestReplayEndpoint(t *testing.T) {
	f := newFixture(t, "")
	wantError(t, f.do(t, "GET", "/v1/replays/00000000-0000-4000-8000-000000000000", nil, nil), http.StatusNotFound, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
	log, _ := proto.Marshal(&pb.ReplayLog{Header: &pb.ReplayHeader{MatchId: "m"}})
	res, _ := proto.Marshal(&pb.RoundResult{FinalStateHash: 42})
	if err := f.store.SaveMatch(t.Context(), &store.Match{ID: "m", EndedAt: time.Unix(0, 0), Replay: log, Result: res}); err != nil {
		t.Fatal(err)
	}
	var resp pb.GetReplayResponse
	decodeInto(t, f.do(t, "GET", "/v1/replays/m", nil, nil), &resp)
	if resp.GetReplay().GetHeader().GetMatchId() != "m" || resp.GetResult().GetFinalStateHash() != 42 {
		t.Fatalf("重播回應不符：%v", &resp)
	}
}

func TestReadiness(t *testing.T) {
	f := newFixture(t, "")
	if rec := f.do(t, "GET", "/healthz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("healthz %d", rec.Code)
	}
	if rec := f.do(t, "GET", "/readyz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("readyz %d", rec.Code)
	}
	f.store.pingErr = errors.New("db down")
	if rec := f.do(t, "GET", "/readyz", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("資料庫不通時 readyz 應 503，實際 %d", rec.Code)
	}
	f.store.pingErr = nil
	f.srv.Drain()
	if rec := f.do(t, "GET", "/readyz", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("排空時 readyz 應 503，實際 %d", rec.Code)
	}
	if rec := f.do(t, "GET", "/healthz", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("排空時 healthz 仍應 200，實際 %d", rec.Code)
	}
}

func TestDebugHash(t *testing.T) {
	f := newFixture(t, "")
	rec := f.do(t, "GET", "/debug/hash?room=room-1&tick=20", nil, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "0000000000000abc" {
		t.Fatalf("應回 16 個十六進位字元：%d %q", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, "GET", "/debug/hash?room=room-1&tick=21", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("查不到應 404，實際 %d", rec.Code)
	}
}

func TestStaticAndUnknownPaths(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>INDEX"), 0o600))
	must(os.MkdirAll(filepath.Join(dir, "assets"), 0o700))
	must(os.WriteFile(filepath.Join(dir, "assets", "app-abc.js"), []byte("JS"), 0o600))
	// dist 以外的檔案與目錄，經符號連結掛進 dist：一律不能送出（2026-12-05 審查：os.DirFS 會跟著連結走出去）。
	outside := t.TempDir()
	must(os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET"), 0o600))
	must(os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "leak.txt")))
	must(os.Symlink(outside, filepath.Join(dir, "linkdir")))
	f := newFixture(t, dir)
	f.srv.cfg.Hash = nil
	f.h = f.srv.Handler()

	cases := []struct {
		path   string
		status int
		body   string
	}{
		{"/", 200, "INDEX"},
		{"/lobby", 200, "INDEX"},
		{"/assets/app-abc.js", 200, "JS"},
		{"/assets/missing.js", 404, ""},
		{"/assets/", 200, "INDEX"}, // 目錄不列出內容，當前端路由
		{"/metrics", 404, ""},
		{"/debug/hash?room=a&tick=1", 404, ""},
		{"/debug/pprof/", 404, ""},
		// issue #44：整理路徑會拿掉尾端斜線，/debug 與 /debug/ 都變成 /debug，同樣不能退回首頁。
		{"/debug", 404, ""},
		{"/debug/", 404, ""},
		{"/debug/x", 404, ""},
		{"/metrics/", 404, ""},
		{"/debugger", 200, "INDEX"}, // 只擋 /debug 這一段，不擋開頭剛好是 debug 的前端路由
		{"/metricsx", 200, "INDEX"},
		{"/../../etc/passwd", 307, ""},         // ServeMux 先正規化並轉址，不會讀到目錄外
		{"/%2e%2e/%2e%2e/etc/passwd", 400, ""}, // 解碼後含「..」，http.ServeFileFS 直接拒絕
		{"/etc/passwd", 200, "INDEX"},
		{"/leak.txt", 404, ""},
		{"/linkdir/secret.txt", 404, ""},
		{"/v1%2fnope", 404, ""}, // 編碼過的斜線讓 ServeMux 當成單一路段，不能因此退回首頁
	}
	for _, c := range cases {
		rec := f.do(t, "GET", c.path, nil, nil)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.body) {
			t.Errorf("GET %s：%d %q，應為 %d 且含 %q", c.path, rec.Code, rec.Body.String(), c.status, c.body)
		}
		if b := rec.Body.String(); strings.Contains(b, "SECRET") || strings.Contains(b, "app-abc.js") {
			t.Errorf("GET %s 送出了 dist 以外的內容或目錄列表：%q", c.path, b)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s 缺安全標頭", c.path)
		}
	}
	if cc := f.do(t, "GET", "/assets/app-abc.js", nil, nil).Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("帶雜湊的資產應長期快取，實際 %q", cc)
	}
	wantError(t, f.do(t, "GET", "/v1/nope", nil, nil), http.StatusNotFound, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
	// 編碼過斜線的 v1 路徑也照 protocol §6 回 Error 本文，不回純文字（2026-12-05 第二輪審查）。
	wantError(t, f.do(t, "GET", "/v1%2fnope", nil, nil), http.StatusNotFound, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
}
