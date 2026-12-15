package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 驗收 d-backoffice-real BR14：部署後的演練（deploy/smoke/drill.sh）對每一款的 bot 帶同一組參數，
// 含每個 bot 打完一局的期限 --timeout。伺服器一直不回時，每個 bot 到期限就放棄、play 回報逾時，
// 不會一路卡到 workflow 的工作上限。參數照 drill.sh 實際帶的那一組，少收一個就整輪失敗。
func TestPlayTimeout(t *testing.T) {
	// 永遠不回，等 bot 自己放棄。處理者沒讀完本文時 net/http 察覺不到用戶端斷線（r.Context 不會結束），
	// 所以另給一個放行的通道，測試結束時先放行、再關伺服器，Close 才不會等它。
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("MR_DRILL_KEY", "k-drill")
	args := []string{"--base", srv.URL, "--count", "2", "--name", "drill", "--timeout", "200ms", "--drill-id", "ci-1-1", "--cohort", "a"}
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- play(context.Background(), slog.New(slog.DiscardHandler), args) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("伺服器不回時應該到期限就回報逾時，得到 %v", err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("期限 200ms，play 卻花了 %v 才回來", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("期限 200ms，10 秒了 play 還沒回來：--timeout 沒有作用")
	}
}

// --timeout 要是正的期限：0 或負的等於沒有期限，演練會卡到 workflow 的上限，直接拒絕。
func TestPlayTimeoutMustBePositive(t *testing.T) {
	for _, v := range []string{"0s", "-1s"} {
		err := play(context.Background(), slog.New(slog.DiscardHandler), []string{"--base", "http://127.0.0.1:1", "--timeout", v})
		if !errors.Is(err, errUsage) {
			t.Errorf("--timeout %s 應該回用法錯誤，得到 %v", v, err)
		}
	}
}
