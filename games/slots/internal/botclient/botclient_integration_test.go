//go:build integration

package botclient_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
)

// serve 起完整的伺服器，掛在 /slots/ 前綴底下（和部署時剝掉前綴的反向代理相同），回傳服務根。
func serve(t *testing.T) string {
	t.Helper()
	a, err := app.New(config.Config{
		JWTSecret: []byte("bot-integration-secret-0123456789abcdef"), GuestPerMin: 1000, ShutdownTimeout: 5 * time.Second,
		Conn: config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}, // 所有 bot 都從同一個位址連
	}, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/slots/", http.StripPrefix("/slots", a.Handler()))
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		srv.Close()
	})
	return srv.URL + "/slots"
}

// bot 照部署後檢查的用法（play --base <網址>）打三局：每局的餘額由 bot 自己記的帳核對。
func TestBotPlays(t *testing.T) {
	base := serve(t)
	for _, b := range []string{base, base + "/"} { // 網址有沒有結尾斜線都要能用
		r, err := (&botclient.Client{Base: b}).Play(t.Context(), botclient.Options{Title: "neon-orchard", Rounds: 3, LineBet: 2, ClientSeed: "bot-test"})
		if err != nil {
			t.Fatal(err)
		}
		if r.Rounds != 3 || r.Balance != 5000-3*20+r.Won {
			t.Fatalf("%s：%+v", b, r)
		}
	}
}

func TestBotRejectsABadLineBet(t *testing.T) {
	if _, err := (&botclient.Client{Base: serve(t)}).Play(t.Context(), botclient.Options{Title: "neon-orchard", Rounds: 1, LineBet: 3, ClientSeed: "bot-test"}); err == nil {
		t.Fatal("線注 3 不在選項裡，要失敗")
	}
}
