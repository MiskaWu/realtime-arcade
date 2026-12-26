package app_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// 驗收 g-gm-limit-metrics LM2：管理埠的 /metrics 有五種限流的計數，命名照三款遊戲接 sourcelimit 的慣例；
// 同一個來源登入超過額度被擋一次，gm_login_limited_total 就是 1，其他種還是 0。Go 與程序的基本指標照舊在。
func TestMetricsCountRateLimits(t *testing.T) {
	t.Parallel()
	a := build(t, map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "demo"})
	persona := map[string]string{"persona": "support"}
	for i := range api.SessionsPerMinute {
		if code, _ := send(t, a.Handler(), http.MethodPost, "/v1/demo/sessions", "", persona); code != http.StatusCreated {
			t.Fatalf("第 %d 次示範登入：%d", i+1, code)
		}
	}
	if code, _ := send(t, a.Handler(), http.MethodPost, "/v1/demo/sessions", "", persona); code != http.StatusTooManyRequests {
		t.Fatalf("超過額度的示範登入：%d，要 429", code)
	}

	var lc net.ListenConfig
	pub, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adm, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, pub, adm) }()
	t.Cleanup(func() {
		cancel()
		select {
		case serr := <-done:
			if serr != nil {
				t.Errorf("Serve：%v", serr)
			}
		case <-time.After(5 * time.Second):
			t.Error("停止之後 Serve 沒有返回")
		}
	})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+adm.Addr().String()+"/metrics", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("管理埠的指標：%d、%v", resp.StatusCode, err)
	}
	got := string(body)
	for _, want := range []string{
		"\ngm_login_limited_total 1\n",
		"\ngm_read_limited_total 0\n", "\ngm_write_limited_total 0\n",
		"\ngm_write_global_limited_total 0\n", "\ngm_lookup_limited_total 0\n",
		"\ngm_login_sources 1\n", "\ngm_read_sources 1\n", "\ngm_write_sources 0\n",
		"\ngm_read_dropped_total 0\n", "\ngm_login_dropped_total 0\n", "\ngm_write_dropped_total 0\n",
		"\ngo_goroutines ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("/metrics 少了 %q", strings.TrimSpace(want))
		}
	}
}
