package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 容器的健康檢查（Quadlet 的 HealthCmd）：只有 200 算健康；排空中的 503、連不上、逾時都算不健康。
func TestCheck(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		ok     bool
	}{
		{"就緒", http.StatusOK, true},
		{"排空中", http.StatusServiceUnavailable, false},
		{"路徑不存在", http.StatusNotFound, false},
		{"轉址不算健康", http.StatusFound, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if c.status == http.StatusFound {
					w.Header().Set("Location", "/elsewhere")
				}
				w.WriteHeader(c.status)
			}))
			defer srv.Close()
			err := check(context.Background(), srv.URL+"/readyz", time.Second)
			if (err == nil) != c.ok {
				t.Fatalf("狀態 %d：err = %v，預期健康 = %v", c.status, err, c.ok)
			}
		})
	}
}

func TestCheckUnreachable(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/readyz"
	srv.Close()
	if err := check(context.Background(), url, time.Second); err == nil {
		t.Fatal("伺服器已關閉卻回報健康")
	}
}

func TestCheckTimeout(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	defer close(release)
	if err := check(context.Background(), srv.URL+"/readyz", 50*time.Millisecond); err == nil {
		t.Fatal("超過等待上限卻回報健康")
	}
}
