package config

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	t.Parallel()
	secret := strings.Repeat("s", 32)
	for name, c := range map[string]struct {
		env  map[string]string
		want error
	}{
		"只給密鑰":       {map[string]string{"SLOTS_JWT_SECRET": secret}, nil},
		"沒有密鑰":       {map[string]string{}, ErrMissing},
		"密鑰太短":       {map[string]string{"SLOTS_JWT_SECRET": "short"}, ErrInvalid},
		"開發模式綁本機":    {map[string]string{"SLOTS_DEV": "1"}, nil},
		"開發模式不得對外":   {map[string]string{"SLOTS_DEV": "1", "SLOTS_ADDR": "0.0.0.0:8080"}, ErrInvalid},
		"開發模式不得省略主機": {map[string]string{"SLOTS_DEV": "1", "SLOTS_ADDR": ":8080"}, ErrInvalid},
		"代理是位址":      {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_TRUSTED_PROXIES": "172.30.0.2"}, nil},
		"代理是網段":      {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_TRUSTED_PROXIES": "172.30.0.0/24"}, ErrInvalid},
		"代理是名稱":      {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_TRUSTED_PROXIES": "edge"}, ErrInvalid},
		"代理在公網":      {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_TRUSTED_PROXIES": "8.8.8.8"}, ErrInvalid},
		"登入上限不是數字":   {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_GUEST_PER_MIN": "x"}, ErrInvalid},
		"關機期限是負的":    {map[string]string{"SLOTS_JWT_SECRET": secret, "SLOTS_SHUTDOWN_TIMEOUT_MS": "-1"}, ErrInvalid},
	} {
		got, err := Load(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok })
		if !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
		}
		if err == nil && (got.GuestPerMin != 10 || got.ShutdownTimeout != 20*time.Second) {
			t.Errorf("%s：預設值 %+v", name, got)
		}
		if s := fmt.Sprint(got.Masked()...); strings.Contains(s, secret) || strings.Contains(s, devSecret) {
			t.Errorf("%s：日誌洩漏密鑰", name)
		}
	}
}
