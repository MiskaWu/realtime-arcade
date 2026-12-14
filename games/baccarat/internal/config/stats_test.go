package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

// 驗收 B1：營運統計的監聽走 svclink（platform/opsmetrics/SPEC.md §2、ADR-0006）。有 MR_STATS_PORT 才開，
// 要配營運金鑰、edge 網段、專案與位子，憑據固定讀 /run/secrets/svc；都沒給就不開（正式站照常啟動）。
// 金鑰至少 32 位元組、上一把不能單獨給；edge 網段要是 IPv4 /24 或更窄；專案要能組成服務身分；位子是 a 或 b；
// 埠不和公開埠、管理埠相同；日誌只寫有幾把金鑰。
func TestStatsConfig(t *testing.T) {
	t.Parallel()
	key, prev := strings.Repeat("k", 32), strings.Repeat("p", 32)
	link := map[string]string{"MR_STATS_PORT": "9100", "MR_OPS_KEY": key, "MR_EDGE_NET": "172.30.0.0/24", "MR_PROJECT": "arcade-next", "MR_SLOT": "a"}
	with := func(kv ...string) map[string]string {
		env := map[string]string{}
		for k, v := range link {
			env[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(env, kv[i])
			} else {
				env[kv[i]] = kv[i+1]
			}
		}
		return env
	}
	tests := []struct {
		name string
		env  map[string]string
		keys int
		err  error
	}{
		{"都沒給：不開統計監聽", map[string]string{}, 0, nil},
		{"一把", with(), 1, nil},
		{"輪替時兩把", with("MR_OPS_KEY_PREVIOUS", prev), 2, nil},
		{"位子 b", with("MR_SLOT", "b"), 1, nil},
		{"舊的 MR_STATS_ADDR 不再開統計", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091"}, 0, nil},
		{"只給埠", with("MR_OPS_KEY", ""), 0, ErrMissing},
		{"只給金鑰", map[string]string{"MR_OPS_KEY": key}, 0, ErrMissing},
		{"只給上一把", with("MR_OPS_KEY", "", "MR_OPS_KEY_PREVIOUS", prev), 0, ErrMissing},
		{"金鑰太短", with("MR_OPS_KEY", key[:31]), 0, ErrInvalid},
		{"上一把太短", with("MR_OPS_KEY_PREVIOUS", "short"), 0, ErrInvalid},
		{"缺 edge 網段", with("MR_EDGE_NET", ""), 0, ErrInvalid},
		{"缺專案", with("MR_PROJECT", ""), 0, ErrMissing},
		{"缺位子", with("MR_SLOT", ""), 0, ErrInvalid},
		{"edge 網段比 /24 寬", with("MR_EDGE_NET", "172.30.0.0/16"), 0, ErrInvalid},
		{"edge 網段是 IPv6", with("MR_EDGE_NET", "fd00::/120"), 0, ErrInvalid},
		{"edge 網段不是網段的開頭", with("MR_EDGE_NET", "172.30.0.5/24"), 0, ErrInvalid},
		{"edge 網段寫成單一位址", with("MR_EDGE_NET", "172.30.0.5"), 0, ErrInvalid},
		{"專案名稱有大寫與底線", with("MR_PROJECT", "Arcade_Next"), 0, ErrInvalid},
		{"專案名稱有點", with("MR_PROJECT", "arcade.next"), 0, ErrInvalid},
		{"專案名稱超過 40 字", with("MR_PROJECT", strings.Repeat("a", 41)), 0, ErrInvalid},
		{"位子是 c", with("MR_SLOT", "c"), 0, ErrInvalid},
		{"位子有大寫", with("MR_SLOT", "A"), 0, ErrInvalid},
		{"埠是 0", with("MR_STATS_PORT", "0"), 0, ErrInvalid},
		{"埠超過範圍", with("MR_STATS_PORT", "65536"), 0, ErrInvalid},
		{"埠不是數字", with("MR_STATS_PORT", "stats"), 0, ErrInvalid},
		{"和公開埠同一個埠", with("MR_STATS_PORT", "8080"), 0, ErrInvalid},
		{"和管理埠同一個埠", with("MR_STATS_PORT", "9090"), 0, ErrInvalid},
		// 撞號比的是埠號，不是字串（#195 快審）：前導零、服務名稱寫法都要認得出來
		{"統計埠寫成前導零撞公開埠", with("MR_STATS_PORT", "08080"), 0, ErrInvalid},
		{"管理埠寫成前導零撞統計埠", with("MR_ADMIN_ADDR", "127.0.0.1:09100"), 0, ErrInvalid},
		{"公開埠寫服務名稱撞統計埠", with("MR_ADDR", ":http", "MR_STATS_PORT", "80"), 0, ErrInvalid},
		{"公開埠寫服務名稱、不同埠", with("MR_ADDR", ":http"), 1, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"MR_JWT_SECRET": realSecret}
			for k, v := range tt.env {
				env[k] = v
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if len(c.OpsKeys) != tt.keys || (c.StatsPort != 0) != (tt.keys > 0) {
				t.Fatalf("統計監聽的埠 %d、金鑰 %d 把，要 %d 把", c.StatsPort, len(c.OpsKeys), tt.keys)
			}
			if tt.keys > 0 {
				if c.StatsPort != 9100 || c.EdgeNet != netip.MustParsePrefix("172.30.0.0/24") || c.Project != "arcade-next" ||
					c.Slot != tt.env["MR_SLOT"] || c.SvcBundle != SvcBundleFile || SvcBundleFile != "/run/secrets/svc" {
					t.Fatalf("統計監聽的設定：埠 %d、edge %s、專案 %q、位子 %q、憑據 %q", c.StatsPort, c.EdgeNet, c.Project, c.Slot, c.SvcBundle)
				}
			}
			logged := fmt.Sprintln(c.Masked()...)
			if strings.Contains(logged, key) || strings.Contains(logged, prev) || !strings.Contains(logged, fmt.Sprintf("ops_keys %d", tt.keys)) {
				t.Fatalf("日誌只寫有幾把金鑰：%s", logged)
			}
		})
	}
}

// 驗收 B2：部署版本讀 MR_BUILD_VERSION（統計的 build_version 維度、Describe、Welcome.server_build 共用）。
// 格式是 1 到 64 個英數與 ._-，不合就不啟動；沒給時是空的，由進入點退回 git 版本。
func TestBuildVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, value, want string
		err               error
	}{
		{"沒給", "", "", nil},
		{"預備站的映像標籤", "sha-1a2b3c4", "sha-1a2b3c4", nil},
		{"語意版本", "v1.0.1", "v1.0.1", nil},
		{"64 字", strings.Repeat("v", 64), strings.Repeat("v", 64), nil},
		{"65 字", strings.Repeat("v", 65), "", ErrInvalid},
		{"有空白", "v 1", "", ErrInvalid},
		{"有斜線", "release/1", "", ErrInvalid},
		{"有中文", "版本1", "", ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"MR_JWT_SECRET": realSecret}
			if tt.value != "" {
				env["MR_BUILD_VERSION"] = tt.value
			}
			c, err := Load(lookup(env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.BuildVersion != tt.want {
				t.Fatalf("部署版本 %q，要 %q", c.BuildVersion, tt.want)
			}
		})
	}
}
