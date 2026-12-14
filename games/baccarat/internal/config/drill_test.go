package config

import (
	"errors"
	"strings"
	"testing"
)

// 驗收 D3：演練憑證讀 MR_DRILL_KEY（輪替時上一把放 MR_DRILL_KEY_PREVIOUS），每把至少 32 位元組；
// 沒給就不開演練登入，和統計監聽無關（SPEC §3）。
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
				if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), old) {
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
