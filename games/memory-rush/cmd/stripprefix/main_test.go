package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 代理要和 edge-caddy 的 handle_path 一樣：前綴底下剝掉前綴、Host 原樣轉給上游；前綴以外 404，不轉給上游。
func TestNewHandler(t *testing.T) {
	type seen struct{ path, host string }
	got := make(chan seen, 4)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- seen{r.URL.Path, r.Host}
		_, _ = io.WriteString(w, "ok")
	}))
	defer up.Close()
	h, err := newHandler(up.URL, "/memory-rush")
	if err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(h)
	defer edge.Close()
	client := edge.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	for _, tc := range []struct {
		path     string
		status   int
		upstream string // 上游看到的路徑；空字串 = 不該轉給上游
		location string // 轉址的目標；空字串 = 不檢查
	}{
		{"/memory-rush/", http.StatusOK, "/", ""},
		{"/memory-rush/v1/auth/guest", http.StatusOK, "/v1/auth/guest", ""},
		{"/memory-rush/assets/index.js", http.StatusOK, "/assets/index.js", ""},
		{"/memory-rush", http.StatusTemporaryRedirect, "", "/memory-rush/"},
		{"/v1/auth/guest", http.StatusNotFound, "", ""},
		{"/", http.StatusNotFound, "", ""},
		{"/memory-rushx/v1/ws", http.StatusNotFound, "", ""},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, edge.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "game.example"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s：狀態 %d，應為 %d", tc.path, resp.StatusCode, tc.status)
		}
		if loc := resp.Header.Get("Location"); tc.location != "" && loc != tc.location {
			t.Errorf("%s：轉到 %q，應為 %q", tc.path, loc, tc.location)
		}
		select {
		case s := <-got:
			if tc.upstream == "" || s.path != tc.upstream || s.host != "game.example" {
				t.Errorf("%s：上游看到 %+v，應為路徑 %q、Host game.example", tc.path, s, tc.upstream)
			}
		default:
			if tc.upstream != "" {
				t.Errorf("%s：沒有轉給上游", tc.path)
			}
		}
	}
}

func TestNewHandlerRejectsBadPrefix(t *testing.T) {
	for _, p := range []string{"", "memory-rush", "/memory-rush/"} {
		if _, err := newHandler("http://127.0.0.1:1", p); err == nil {
			t.Errorf("prefix %q 應被拒絕", p)
		}
	}
}
