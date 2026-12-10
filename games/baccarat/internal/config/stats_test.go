package config

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// 驗收 S1：統計監聽埠與營運金鑰要一起給；都沒給就沒有統計埠；位址只能綁本機或私有網段、不和公開埠與管理埠共用；
// 金鑰至少 32 位元組，上一把不能單獨給；日誌只寫有幾把金鑰。
func TestStatsConfig(t *testing.T) {
	t.Parallel()
	key, prev := strings.Repeat("k", 32), strings.Repeat("p", 32)
	tests := []struct {
		name string
		env  map[string]string
		keys int
		err  error
	}{
		{"都沒給：沒有統計埠", map[string]string{}, 0, nil},
		{"一把", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091", "MR_OPS_KEY": key}, 1, nil},
		{"輪替時兩把", map[string]string{"MR_STATS_ADDR": "10.0.0.5:9091", "MR_OPS_KEY": key, "MR_OPS_KEY_PREVIOUS": prev}, 2, nil},
		{"只給位址", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091"}, 0, ErrMissing},
		{"只給金鑰", map[string]string{"MR_OPS_KEY": key}, 0, ErrMissing},
		{"只給上一把", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091", "MR_OPS_KEY_PREVIOUS": prev}, 0, ErrMissing},
		{"金鑰太短", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091", "MR_OPS_KEY": key[:31]}, 0, ErrInvalid},
		{"上一把太短", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9091", "MR_OPS_KEY": key, "MR_OPS_KEY_PREVIOUS": "short"}, 0, ErrInvalid},
		{"綁全部介面", map[string]string{"MR_STATS_ADDR": ":9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"綁 0.0.0.0", map[string]string{"MR_STATS_ADDR": "0.0.0.0:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"綁公網", map[string]string{"MR_STATS_ADDR": "203.0.113.5:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		// 主機不是 IP 字面值就不知道會綁到哪裡：「0」由作業系統當成所有介面，名稱由解析決定（lessons L-805）。
		{"主機是數字縮寫 0", map[string]string{"MR_STATS_ADDR": "0:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"主機是網域名稱", map[string]string{"MR_STATS_ADDR": "example.com:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"主機是單段名稱", map[string]string{"MR_STATS_ADDR": "myhost:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"綁 IPv6 全部介面", map[string]string{"MR_STATS_ADDR": "[::]:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"對映的公網位址", map[string]string{"MR_STATS_ADDR": "[::ffff:8.8.8.8]:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"鏈路本地位址", map[string]string{"MR_STATS_ADDR": "[fe80::1%en0]:9091", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"localhost", map[string]string{"MR_STATS_ADDR": "localhost:9091", "MR_OPS_KEY": key}, 1, nil},
		{"IPv6 本機", map[string]string{"MR_STATS_ADDR": "[::1]:9091", "MR_OPS_KEY": key}, 1, nil},
		{"IPv6 私有網段", map[string]string{"MR_STATS_ADDR": "[fd00::5]:9091", "MR_OPS_KEY": key}, 1, nil},
		{"對映的本機位址", map[string]string{"MR_STATS_ADDR": "[::ffff:127.0.0.1]:9091", "MR_OPS_KEY": key}, 1, nil},
		{"和公開埠相同", map[string]string{"MR_STATS_ADDR": "127.0.0.1:8080", "MR_OPS_KEY": key}, 0, ErrInvalid},
		{"和管理埠相同", map[string]string{"MR_STATS_ADDR": "127.0.0.1:9090", "MR_OPS_KEY": key}, 0, ErrInvalid},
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
			if len(c.OpsKeys) != tt.keys || (tt.keys == 0) != (c.StatsAddr == "") {
				t.Fatalf("統計埠 %q、金鑰 %d 把，要 %d 把", c.StatsAddr, len(c.OpsKeys), tt.keys)
			}
			logged := fmt.Sprintln(c.Masked()...)
			if strings.Contains(logged, key) || strings.Contains(logged, prev) || !strings.Contains(logged, fmt.Sprintf("ops_keys %d", tt.keys)) {
				t.Fatalf("日誌只寫有幾把金鑰：%s", logged)
			}
		})
	}
}
