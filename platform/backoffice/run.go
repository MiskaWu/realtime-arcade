package backoffice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// RealNow 是這個模組唯一碰真實時間的地方；其他地方一律注入。
func RealNow() time.Time { return time.Now() } //nolint:forbidigo // 唯一的真實時鐘

// LinkEnv 是建用戶端要的外部東西：讀憑據檔、讀營運金鑰、時鐘（驗憑證有效期），以及把位子別名解析成位址（零值查 DNS）。
type LinkEnv struct {
	ReadFile func(name string) ([]byte, error)
	Getenv   func(key string) string
	Now      func() time.Time
	Resolve  func(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error)
}

// Clients 依設定為每款打開公開開關的遊戲建立經 svclink 的用戶端（ADR-0006）。開關關閉的遊戲不連；
// 一款都沒打開時不讀憑據。憑據的身分不是 backoffice.<專案>.internal、營運金鑰沒設或太短時回錯誤，不啟動。
// 另外回傳憑據的到期時刻（svclink.Bundle.Expiry），給健康回應帶出去（Server.SetLinkNotAfter）；沒讀憑據時是零值。
func Clients(c *Config, env LinkEnv) (map[string]statsapi.Client, time.Time, error) {
	out := map[string]statsapi.Client{}
	var bundle *svclink.Bundle
	for _, g := range c.Games {
		if !g.Public.Enabled {
			continue
		}
		if bundle == nil {
			pem, err := env.ReadFile(c.Link.BundleFile)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("讀內部連線的憑據 %s: %w", c.Link.BundleFile, err)
			}
			bundle, err = svclink.LoadBundle(pem, svclink.Identity(selfIdentity(c.Link.Project)), svclink.RoleClient, env.Now())
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("載入內部連線的憑據: %w", err)
			}
		}
		key := env.Getenv(OpsKeyEnv(g.ID))
		if len(key) < opsmetrics.MinKeyBytes {
			return nil, time.Time{}, fmt.Errorf("%w: %s 的營運金鑰（環境變數 %s）沒設或短於 %d 位元組", ErrConfig, g.ID, OpsKeyEnv(g.ID), opsmetrics.MinKeyBytes)
		}
		link, err := svclink.NewClient(svclink.ClientConfig{
			Bundle:           bundle,
			Server:           svclink.Identity(g.ID + "." + c.Link.Project + ".internal"),
			Hosts:            []string{c.Link.Project + "-" + g.ID + "-a", c.Link.Project + "-" + g.ID + "-b"},
			Port:             c.Link.Port,
			Resolve:          env.Resolve,
			MaxResponseBytes: statsapi.MaxResponseBytes,
			Now:              env.Now,
		})
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("%s 的內部連線: %w", g.ID, err)
		}
		out[g.ID] = statsapi.NewLinkClient(link, key)
	}
	if bundle == nil {
		return out, time.Time{}, nil
	}
	return out, bundle.Expiry(), nil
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
