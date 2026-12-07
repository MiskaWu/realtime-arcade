package config

import (
	"errors"
	"testing"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// 壓測從同一個 IP 開上百個 bot，訪客登入上限要能調高；正式環境沿用預設的每分鐘 10 次（backend.md §3）。
func TestGuestPerMinute(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want int
		err  error
	}{
		{"預設", map[string]string{"MR_TEST_MODE": "1"}, 10, nil},
		{"調高", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "100000"}, 100000, nil},
		{"零不合法", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "0"}, 0, ErrInvalid},
		{"非數字", map[string]string{"MR_TEST_MODE": "1", "MR_GUEST_PER_MIN": "x"}, 0, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(tt.env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.GuestPerMin != tt.want {
				t.Errorf("GuestPerMin = %d，要 %d", c.GuestPerMin, tt.want)
			}
		})
	}
}

const realSecret = "0123456789abcdef0123456789abcdef" // 32 位元組，測試用

// 正式模式（沒有 MR_TEST_MODE）一定要給夠長的密鑰（backend.md §3）。
func TestProductionNeedsSecret(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		err  error
	}{
		{"沒給密鑰", map[string]string{}, ErrMissing},
		{"密鑰太短", map[string]string{"MR_JWT_SECRET": "short"}, ErrInvalid},
		{"夠長", map[string]string{"MR_JWT_SECRET": realSecret}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(lookup(tt.env)); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
		})
	}
}

// 測試模式的公開預設密鑰只能在公開埠綁本機時使用：綁到對外介面時，任何人都能用公開的密鑰簽 token。
// 管理埠（/metrics、pprof）不得綁全部介面或公網位址（backend.md §3、§7）。2026-12-05 安全審查。
func TestBindAddressGuards(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		err  error
	}{
		{"測試模式＋預設密鑰＋本機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "127.0.0.1:8080"}, nil},
		{"測試模式＋預設密鑰＋localhost", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "localhost:8080"}, nil},
		{"測試模式＋預設密鑰＋IPv6 本機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "[::1]:8080"}, nil},
		{"測試模式＋預設密鑰＋全部介面", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "0.0.0.0:8080"}, ErrInvalid},
		{"測試模式＋預設密鑰＋省略主機", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": ":8080"}, ErrInvalid},
		{"測試模式＋預設密鑰＋區網位址", map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "192.168.1.5:8080"}, ErrInvalid},
		{"測試模式＋自己的密鑰＋區網（手機實測）", map[string]string{"MR_TEST_MODE": "1", "MR_JWT_SECRET": realSecret, "MR_ADDR": "0.0.0.0:8080"}, nil},
		{"管理埠綁全部介面", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "0.0.0.0:9090"}, ErrInvalid},
		{"管理埠省略主機", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": ":9090"}, ErrInvalid},
		{"管理埠 IPv6 全部介面", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[::]:9090"}, ErrInvalid},
		{"管理埠公網位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "8.8.8.8:9090"}, ErrInvalid},
		{"管理埠私有位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "10.0.0.5:9090"}, nil},
		{"管理埠 IPv6 私有位址", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "[fdaa::3]:9090"}, nil},
		{"管理埠主機名（部署平台的內網名稱）", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "fly-local-6pn:9090"}, nil},
		{"管理埠格式錯誤", map[string]string{"MR_JWT_SECRET": realSecret, "MR_ADMIN_ADDR": "9090"}, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(lookup(tt.env)); !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
		})
	}
}
