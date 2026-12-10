package backoffice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

// minKeyBytes 是營運金鑰的最短長度（SPEC §2）。
const minKeyBytes = 32

// RealNow 是這個模組唯一碰真實時間的地方；其他地方一律注入。
func RealNow() time.Time { return time.Now() } //nolint:forbidigo // 唯一的真實時鐘

// Clients 依設定為每款打開公開開關的遊戲建立 HTTP 用戶端；金鑰從環境變數讀。開關關閉的遊戲不連。
func Clients(c *Config, getenv func(string) string) (map[string]statsapi.Client, error) {
	out := map[string]statsapi.Client{}
	for _, g := range c.Games {
		if !g.Public.Enabled {
			continue
		}
		key := getenv(g.KeyEnv)
		if len(key) < minKeyBytes {
			return nil, fmt.Errorf("%w: %s 的營運金鑰（環境變數 %s）沒設或短於 %d 位元組", ErrConfig, g.ID, g.KeyEnv, minKeyBytes)
		}
		out[g.ID] = statsapi.NewHTTPClient(g.StatsURL, key)
	}
	return out, nil
}

// Run 在 listen 上提供 h，並每隔 refresh 刷新一次 srv 的資料，直到 ctx 結束。
// h 通常就是 srv；部署在 edge 後面時是包住 srv 的 EdgeHandler。
func Run(ctx context.Context, log *slog.Logger, listen string, h http.Handler, srv *Server, ref *Refresher, refresh time.Duration, now func() time.Time) error {
	tick := func() {
		rctx, cancel := context.WithTimeout(ctx, refresh)
		defer cancel()
		srv.SetView(ref.Build(rctx, now()))
	}
	go func() {
		tick()
		t := time.NewTicker(refresh)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tick()
			}
		}
	}()
	hs := &http.Server{
		Addr:              listen,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.InfoContext(ctx, "營運後台啟動", "listen", listen)
	select {
	case err := <-errc:
		return fmt.Errorf("監聽 %s: %w", listen, err)
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("關閉: %w", err)
	}
	return nil
}

// Main 是 cmd/backoffice 的進入點：讀設定、建用戶端與狀態檔，然後執行。
// clearGame 不是空字串時，只清除那款遊戲的「界線倒退」標記就結束。
func Main(ctx context.Context, log *slog.Logger, configPath, clearGame string) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	cfg.Defaults()
	tracker, err := OpenTracker(cfg.StateFile)
	if err != nil {
		return err
	}
	if clearGame != "" {
		if err = tracker.Clear(clearGame); err != nil {
			return err
		}
		log.InfoContext(ctx, "已清除界線倒退標記", "game", clearGame)
		return nil
	}
	srv, ref, err := app(cfg, tracker, os.Getenv, log)
	if err != nil {
		return err
	}
	return Run(ctx, log, cfg.Listen, srv, srv, ref, time.Duration(cfg.RefreshSecs)*time.Second, RealNow)
}

// app 依設定組出公開頁與刷新器：用戶端、受信任的代理、限流都從這裡接進去。Main 只負責讀設定與執行，接線由測試守（L-604）。
func app(cfg *Config, tracker *Tracker, getenv func(string) string, log *slog.Logger) (*Server, *Refresher, error) {
	clients, err := Clients(cfg, getenv)
	if err != nil {
		return nil, nil, err
	}
	trusted, err := ParseTrustedProxies(strings.Join(cfg.TrustedProxies, ","))
	if err != nil {
		return nil, nil, err
	}
	srv, err := NewServer(cfg.BasePath, cfg.RateLimit, trusted, RealNow)
	if err != nil {
		return nil, nil, err
	}
	srv.Logger = log
	ref := NewRefresher(cfg.Games, clients, tracker)
	ref.Logger = log
	return srv, ref, nil
}
