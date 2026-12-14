package config

import (
	"errors"
	"strings"
	"testing"
)

// 驗收 D3：演練憑證讀 MR_DRILL_KEY（輪替時上一把放 MR_DRILL_KEY_PREVIOUS），每把至少 32 位元組；
// 沒給就不開演練登入，和統計監聽無關（SPEC §3）。和營運金鑰（含上一把）、登入密鑰都不得相同，否則不啟動。
func TestDrillConfig(t *testing.T) {
	t.Parallel()
	key, old := strings.Repeat("d", 32), strings.Repeat("e", 40)
	tests := []struct {
		name string
		env  map[string]string
		want int // 收下幾把
		err  error
	}{
		{"沒給：不開演練登入", nil, 0, nil},
		{"一把", map[string]string{"MR_DRILL_KEY": key}, 1, nil},
		{"目前與上一把", map[string]string{"MR_DRILL_KEY": key, "MR_DRILL_KEY_PREVIOUS": old}, 2, nil},
		{"只有上一把", map[string]string{"MR_DRILL_KEY_PREVIOUS": old}, 0, ErrMissing},
		{"太短", map[string]string{"MR_DRILL_KEY": key[:31]}, 0, ErrInvalid},
		{"上一把太短", map[string]string{"MR_DRILL_KEY": key, "MR_DRILL_KEY_PREVIOUS": "x"}, 0, ErrInvalid},
		{"沒有統計監聽也收", map[string]string{"MR_DRILL_KEY": key, "MR_STATS_PORT": ""}, 1, nil},
		// 演練憑證和營運金鑰、登入密鑰互不相同（#195 後續快審）：同一把外洩就兩邊都開了
		{"和營運金鑰相同", map[string]string{"MR_DRILL_KEY": key, "MR_OPS_KEY": key, "MR_STATS_PORT": "9100", "MR_EDGE_NET": "172.30.0.0/24", "MR_PROJECT": "arcade-next", "MR_SLOT": "a"}, 0, ErrInvalid},
		{"上一把和營運金鑰的上一把相同", map[string]string{"MR_DRILL_KEY": key, "MR_DRILL_KEY_PREVIOUS": old, "MR_OPS_KEY": strings.Repeat("k", 32), "MR_OPS_KEY_PREVIOUS": old, "MR_STATS_PORT": "9100", "MR_EDGE_NET": "172.30.0.0/24", "MR_PROJECT": "arcade-next", "MR_SLOT": "a"}, 0, ErrInvalid},
		{"和登入密鑰相同", map[string]string{"MR_DRILL_KEY": realSecret}, 0, ErrInvalid},
		{"上一把和登入密鑰相同", map[string]string{"MR_DRILL_KEY": key, "MR_DRILL_KEY_PREVIOUS": realSecret}, 0, ErrInvalid},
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
				if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), old) || strings.Contains(err.Error(), realSecret) {
					t.Fatal("錯誤訊息不得帶演練憑證")
				}
				return
			}
			if len(c.DrillKeys) != tt.want {
				t.Fatalf("收下 %d 把，要 %d", len(c.DrillKeys), tt.want)
			}
			for _, v := range c.Masked() {
				if s, ok := v.(string); ok && (strings.Contains(s, key) || strings.Contains(s, old)) {
					t.Fatal("日誌欄位不得帶演練憑證")
				}
			}
		})
	}
}
