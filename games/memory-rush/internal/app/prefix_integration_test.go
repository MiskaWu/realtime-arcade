//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
)

// 部署時 edge-caddy 以 handle_path /memory-rush/* 剝掉前綴再轉給伺服器（protocol.md §4「網址的基準」）。
// 前綴以外一律 404：登入、配對、WebSocket 只要有一個打回網站根目錄，這一局就打不完。
func TestFourBotsPlayFullRoundUnderPathPrefix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3")
		if err != nil {
			t.Fatal(err)
		}
		h := startHarnessAt(t, a, "/memory-rush")
		if resp := h.get("/healthz"); resp.StatusCode != http.StatusNotFound {
			t.Fatalf("前綴以外應該 404（模擬的 edge 沒擋住根目錄）：%d", resp.StatusCode)
		}
		if resp := h.get("/memory-rush/healthz"); resp.StatusCode != http.StatusOK {
			t.Fatalf("前綴底下的 /healthz：%d", resp.StatusCode)
		}

		seats := h.joinAll("A", "B", "C", "D")
		for _, s := range seats {
			if u := s.join.GetWsUrl(); strings.HasPrefix(u, "/") {
				t.Fatalf("%s：ws_url %q 以 / 開頭，掛在前綴底下會連到網站根目錄", s.name, u)
			}
		}
		h.playAll(seats, botai.Default)

		var final uint64
		for i, s := range seats {
			if s.err != nil {
				t.Fatalf("%s：%v", s.name, s.err)
			}
			if s.stats.CloseStatus != websocket.StatusNormalClosure || s.stats.Result == nil {
				t.Fatalf("%s 應收到 RoundResult 並以 1000 關線：%d", s.name, s.stats.CloseStatus)
			}
			if s.stats.LastTick != 1800 {
				t.Errorf("%s 最後 tick %d", s.name, s.stats.LastTick)
			}
			if i == 0 {
				final = s.stats.Result.GetFinalStateHash()
			} else if s.stats.Result.GetFinalStateHash() != final {
				t.Errorf("%s 的最終雜湊與其他人不同", s.name)
			}
		}
	})
}
