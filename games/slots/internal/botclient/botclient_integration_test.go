//go:build integration

package botclient_test

import (
	"context"
	"errors"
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

// 驗收 c-slots-drill-bot DB3：伺服器每條連線每秒收 10 則、最多連發 20 則，一局是轉與確認兩則。轉超過連發量的局數也不會被以太頻繁關線。
func TestBotPacesLongRuns(t *testing.T) {
	const rounds = 24
	r, err := (&botclient.Client{Base: serve(t)}).Play(t.Context(), botclient.Options{Title: "neon-orchard", Rounds: rounds, LineBet: 1, ClientSeed: "bot-pace"})
	if err != nil || r.Rounds != rounds {
		t.Fatalf("轉 %d 局：%+v, %v", rounds, r, err)
	}
}

// 驗收 c-slots-drill-bot DB2：一次登入可以依序玩好幾款，每一款各有自己的帳戶（開戶 5,000 分）；款式沒開放時回 ErrTitleClosed，分得出來。
func TestBotPlaysTitlesWithOneLogin(t *testing.T) {
	c := &botclient.Client{Base: serve(t)}
	tok, err := c.Login(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"neon-orchard", "neon-hive"} {
		r, err := c.Play(t.Context(), botclient.Options{Title: title, Rounds: 2, LineBet: 1, ClientSeed: "bot-tour", Token: tok})
		if err != nil || r.Rounds != 2 || r.Balance != 5000-r.Wagered+r.Won {
			t.Errorf("%s：%+v, %v", title, r, err)
		}
	}
	if _, err := c.Play(t.Context(), botclient.Options{Title: "no-such-title", Rounds: 1, LineBet: 1, ClientSeed: "bot-tour", Token: tok}); !errors.Is(err, botclient.ErrTitleClosed) {
		t.Errorf("沒開放的款式要回 ErrTitleClosed，得 %v", err)
	}
}
