// Command stripprefix 是 L4 用的剝前綴代理，模擬部署時 edge-caddy 的 handle_path /<遊戲 id>/*（protocol.md §4「網址的基準」）。
// 前綴底下的請求剝掉前綴後轉給上游，WebSocket 升級照轉；Host 標頭原樣保留（Caddy 的 reverse_proxy 預設也是），伺服器的同源檢查照常運作。
// 前綴以外的路徑一律 404：前端只要有一個請求打回網站根目錄，L4 的前綴測試就會失敗。只給測試用，不進映像。
//
//	stripprefix -listen 127.0.0.1:19080 -upstream http://127.0.0.1:18080 -prefix /memory-rush
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

var errPrefix = errors.New("-prefix 要以 / 開頭、結尾不加 /，例如 /memory-rush")

func main() {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.ErrorContext(ctx, "stripprefix 失敗", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("stripprefix", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:19080", "監聽位址")
	upstream := fs.String("upstream", "http://127.0.0.1:18080", "上游伺服器")
	prefix := fs.String("prefix", "/memory-rush", "網址前綴")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("解析參數: %w", err)
	}
	h, err := newHandler(*upstream, *prefix)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: *listen, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	logger.InfoContext(ctx, "剝前綴代理啟動", "listen", *listen, "upstream", *upstream, "prefix", *prefix)
	if err := srv.ListenAndServe(); err != nil {
		return fmt.Errorf("監聽 %s: %w", *listen, err)
	}
	return nil
}

// newHandler 回傳只接 prefix 底下請求的代理；prefix 本身（結尾沒有 /）由 ServeMux 轉址到 prefix/。
func newHandler(upstream, prefix string) (http.Handler, error) {
	if !strings.HasPrefix(prefix, "/") || strings.HasSuffix(prefix, "/") {
		return nil, errPrefix
	}
	target, err := url.Parse(upstream)
	if err != nil {
		return nil, fmt.Errorf("解析 -upstream: %w", err)
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
	}}
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, proxy))
	return mux, nil
}
