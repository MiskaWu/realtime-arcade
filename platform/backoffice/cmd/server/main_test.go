package main

import "testing"

// 監聽位址讀 MR_ADDR（部署單元給 0.0.0.0:8080）；沒設時只聽本機，免得本機試跑時對外開埠。
func TestListenAddr(t *testing.T) {
	cases := map[string]string{"0.0.0.0:8080": "0.0.0.0:8080", "": "127.0.0.1:8080"}
	for env, want := range cases {
		got := listenAddr(func(k string) string {
			if k == "MR_ADDR" {
				return env
			}
			return ""
		})
		if got != want {
			t.Errorf("MR_ADDR=%q 時應該聽 %q，得到 %q", env, want, got)
		}
	}
}
