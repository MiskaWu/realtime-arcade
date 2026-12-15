//go:build integration

package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// harness 在 synctest bubble 內起完整伺服器（記憶體網路 + 記憶體儲存），verification.md §L3。
type harness struct {
	t   *testing.T
	app *App
	srv *httptest.Server
	cli *botclient.Client

	shutdownErrOK bool // 測試本身就在驗關機逾時：收尾時不把關機錯誤當失敗
}

func testConfig() config.Config {
	return config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), TestMode: true,
		MatchWait: 3 * time.Second, HelloWait: 5 * time.Second, MaxRooms: 50, ShutdownTimeout: 120 * time.Second,
		GuestPerMin: 10, Conn: looseConn, // 所有用戶端都從同一個位址連（protocol.md §5 每來源上限）
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func clockReal() clock.Clock { return clock.Real{} }

func newHarness(t *testing.T, cfg config.Config) *harness {
	t.Helper()
	a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
	if err != nil {
		t.Fatal(err)
	}
	return startHarness(t, a)
}

// startHarness 啟動背景工作並掛上記憶體網路的測試伺服器；測試結束時優雅關機。
func startHarness(t *testing.T, a *App) *harness {
	t.Helper()
	return startHarnessAt(t, a, "")
}

// startHarnessAt 同 startHarness，但把伺服器掛在網址前綴底下（prefix 例如 "/memory-rush"；空字串 = 根目錄）。
// 前面模擬 edge-caddy 的 handle_path：剝掉前綴再轉給伺服器，前綴以外的路徑一律 404（protocol.md §4「網址的基準」）。
// bot 的 Base 是前綴所在的服務根；h.get 仍從網站根目錄算，用來確認根目錄沒有東西。
func startHarnessAt(t *testing.T, a *App, prefix string) *harness {
	t.Helper()
	a.Start(t.Context())
	var edge http.Handler = a.Handler()
	if prefix != "" {
		mux := http.NewServeMux()
		mux.Handle(prefix+"/", http.StripPrefix(prefix, edge))
		edge = mux
	}
	srv := httptest.NewTestServer(t, edge)
	h := &harness{t: t, app: a, srv: srv, cli: &botclient.Client{Base: srv.URL + prefix, HTTP: srv.Client(), DialHTTP: srv.Client()}}
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil && !h.shutdownErrOK {
			t.Errorf("shutdown: %v", err)
		}
		a.Close()
	})
	return h
}

// seat 是一個登入並配對好的玩家。
type seat struct {
	name   string
	login  *pb.GuestLoginResponse
	join   *pb.JoinMatchResponse
	stats  *botclient.Stats
	err    error
	hashes map[uint32]uint64 // 收到的 Snapshot：tick → state_hash
	wel    *pb.Welcome
}

// joinAll 讓 n 位玩家同時配對（湊滿 4 人時立刻開房）。
func (h *harness) joinAll(names ...string) []*seat {
	h.t.Helper()
	seats := make([]*seat, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		seats[i] = &seat{name: n, hashes: map[uint32]uint64{}}
		wg.Go(func() {
			s := seats[i]
			if s.login, s.err = h.cli.Login(h.t.Context(), n); s.err != nil {
				return
			}
			s.join, s.err = h.cli.Join(h.t.Context(), s.login.GetAccessToken())
		})
	}
	wg.Wait()
	for _, s := range seats {
		if s.err != nil {
			h.t.Fatalf("%s 配對失敗：%v", s.name, s.err)
		}
	}
	return seats
}

// playAll 讓每位玩家以 botai 打完一局（各自的 goroutine），等全部結束。
func (h *harness) playAll(seats []*seat, cfg botai.Config) {
	h.t.Helper()
	var wg sync.WaitGroup
	for i, s := range seats {
		wg.Go(func() {
			s.stats, s.err = h.cli.Play(h.t.Context(), s.join, botclient.Options{
				Bot: cfg, Seed: uint64(i + 1),
				OnMessage: func(m *pb.ServerMessage, _ *botclient.Mirror) {
					switch p := m.GetPayload().(type) {
					case *pb.ServerMessage_Snapshot:
						s.hashes[p.Snapshot.GetTick()] = p.Snapshot.GetStateHash()
					case *pb.ServerMessage_Welcome:
						s.wel = p.Welcome
					}
				},
			})
		})
	}
	wg.Wait()
}

// wsURL 是伺服器給的 ws_url（v1/ws）對 bot 服務根解析的結果，給要自己撥 WebSocket 的測試用。
func (h *harness) wsURL() string {
	h.t.Helper()
	u, err := h.cli.WSURL("v1/ws")
	if err != nil {
		h.t.Fatal(err)
	}
	return u
}

func (h *harness) get(path string) *http.Response {
	h.t.Helper()
	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, h.srv.URL+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}
