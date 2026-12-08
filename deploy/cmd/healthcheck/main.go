// Command healthcheck 是容器的健康檢查（Quadlet 的 HealthCmd）：對本機的 /readyz 發一次 GET，200 就結束碼 0，其餘 1。
// 執行映像（distroless）沒有 shell、curl、wget，所以用這支小程式；不跟隨轉址，只看第一個回應。
// 用 /readyz 而不是 /healthz：伺服器收到 SIGTERM 後先讓 /readyz 失敗再排空（docs/backend.md §8），
// 換版時新位子要真的能接配對才算健康，舊位子排空時也該被看成不健康。
// 網址寫死成容器內的公開埠 8080，不吃參數或環境變數：每款遊戲從同一份映像各起一個容器，
// 都沿用映像的 MR_ADDR=0.0.0.0:8080（部署時不改這個埠）；健康檢查只該打自己，不需要能被導到別的位址。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"
)

const (
	readyURL = "http://127.0.0.1:8080/readyz"
	timeout  = 3 * time.Second
)

var errNotReady = errors.New("not ready")

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx := context.Background()
	if err := check(ctx, readyURL, timeout); err != nil {
		logger.ErrorContext(ctx, "不健康", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

// check 在 wait 內對 url 發一次 GET；只有 200 回 nil。
func check(ctx context.Context, url string, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("get %s: %w", url, err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s 回 %d: %w", url, res.StatusCode, errNotReady)
	}
	return nil
}
