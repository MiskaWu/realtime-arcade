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

// 信任的代理讀 MR_TRUSTED_PROXIES（部署單元給 edge-caddy 的固定位址）；格式不對就不啟動。
func TestTrustedProxies(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "MR_TRUSTED_PROXIES" {
				return v
			}
			return ""
		}
	}
	got, err := trustedProxies(env("172.30.0.2"))
	if err != nil || len(got) != 1 || got[0].String() != "172.30.0.2" {
		t.Fatalf("MR_TRUSTED_PROXIES=172.30.0.2 應該讀到一個位址，得到 %v %v", got, err)
	}
	if got, err := trustedProxies(env("")); err != nil || len(got) != 0 {
		t.Errorf("沒設時是不在代理後面，得到 %v %v", got, err)
	}
	if _, err := trustedProxies(env("edge-caddy")); err == nil {
		t.Error("寫成名稱應該拒收")
	}
}
