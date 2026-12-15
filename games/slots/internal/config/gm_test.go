package config

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
)

// 驗收 c-slots-gm-link G5（ADR-0006 決策 2、5、6）：GM 監聽走 svclink 的控制範圍。有 MR_GM_PORT、而且 MR_STAGE=next 才開，
// 要配 edge 網段、專案與位子（和統計監聽同一份），憑據固定讀 /run/secrets/svc；MR_STAGE 是 prod 或沒設時不開
// （三道各自擋的其中一道；沒設當正式，和 GM 服務一致，L-810），連其他設定都不看。
// 上限有預設值，設定超過寫死的天花板就不啟動；埠不和公開埠、統計埠相同（比埠號）。
func TestGMConfig(t *testing.T) {
	t.Parallel()
	link := map[string]string{"MR_STAGE": "next", "MR_GM_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24", "MR_PROJECT": "arcade-next", "MR_SLOT": "b"}
	with := func(kv ...string) map[string]string {
		env := maps.Clone(link)
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(env, kv[i])
			} else {
				env[kv[i]] = kv[i+1]
			}
		}
		return env
	}
	stats := []string{"MR_STATS_PORT", "9100", "MR_OPS_KEY", strings.Repeat("o", 32)}
	tests := []struct {
		name                 string
		env                  map[string]string
		port                 uint16
		perAdjust, perWindow int64
		skipped              bool
		err                  error
	}{
		{"都沒給：不開 GM 監聽", map[string]string{}, 0, 0, 0, false, nil},
		{"開，上限用預設", with(), 9200, gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, false, nil},
		{"和統計監聽一起開", with(stats...), 9200, gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, false, nil},
		{"自訂上限", with("MR_GM_CAP_PER_ADJUST", "50000", "MR_GM_CAP_PER_HOUR", "60000"), 9200, 50_000, 60_000, false, nil},
		{"上限剛好是天花板", with("MR_GM_CAP_PER_ADJUST", "1000000", "MR_GM_CAP_PER_HOUR", "10000000"), 9200, 1_000_000, 10_000_000, false, nil},
		// 沒設 MR_STAGE 當成正式環境（和 GM 服務同一個預設）：只有 next 才開
		{"沒設環境不開", with("MR_STAGE", ""), 0, 0, 0, true, nil},
		{"沒設環境不開，連線設定缺也照常啟動", map[string]string{"MR_GM_PORT": "9200"}, 0, 0, 0, true, nil},
		{"沒設環境不開，上限寫錯也照常啟動", with("MR_STAGE", "", "MR_GM_CAP_PER_ADJUST", "x"), 0, 0, 0, true, nil},
		// 正式環境：給了埠也不開，其他 GM 與連線設定都不看（正式範本一個都沒有）
		{"正式環境不開", with("MR_STAGE", "prod"), 0, 0, 0, true, nil},
		{"正式環境不開，連線設定缺也照常啟動", map[string]string{"MR_STAGE": "prod", "MR_GM_PORT": "9200"}, 0, 0, 0, true, nil},
		{"正式環境不開，上限寫錯也照常啟動", with("MR_STAGE", "prod", "MR_GM_CAP_PER_ADJUST", "x"), 0, 0, 0, true, nil},
		{"正式環境不開，埠撞公開埠也照常啟動", with("MR_STAGE", "prod", "MR_GM_PORT", "8080"), 0, 0, 0, true, nil},
		{"環境不認得", with("MR_STAGE", "staging"), 0, 0, 0, false, ErrInvalid},
		{"環境大寫", with("MR_STAGE", "PROD"), 0, 0, 0, false, ErrInvalid},
		{"沒給 GM 埠時環境也要認得", map[string]string{"MR_STAGE": "staging"}, 0, 0, 0, false, ErrInvalid},
		{"缺 edge 網段", with("MR_EDGE_NET", ""), 0, 0, 0, false, ErrInvalid},
		{"缺專案", with("MR_PROJECT", ""), 0, 0, 0, false, ErrMissing},
		{"缺位子", with("MR_SLOT", ""), 0, 0, 0, false, ErrInvalid},
		{"埠是 0", with("MR_GM_PORT", "0"), 0, 0, 0, false, ErrInvalid},
		{"埠超過範圍", with("MR_GM_PORT", "65536"), 0, 0, 0, false, ErrInvalid},
		{"埠不是數字", with("MR_GM_PORT", "gm"), 0, 0, 0, false, ErrInvalid},
		{"和公開埠同一個埠", with("MR_GM_PORT", "8080"), 0, 0, 0, false, ErrInvalid},
		{"寫成前導零撞公開埠", with("MR_GM_PORT", "08080"), 0, 0, 0, false, ErrInvalid},
		{"和統計埠同一個埠", with(append(stats, "MR_GM_PORT", "9100")...), 0, 0, 0, false, ErrInvalid},
		{"寫成前導零撞統計埠", with(append(stats, "MR_GM_PORT", "09100")...), 0, 0, 0, false, ErrInvalid},
		{"單筆上限超過天花板", with("MR_GM_CAP_PER_ADJUST", "1000001"), 0, 0, 0, false, ErrInvalid},
		{"每小時上限超過天花板", with("MR_GM_CAP_PER_HOUR", "10000001"), 0, 0, 0, false, ErrInvalid},
		{"單筆大於每小時", with("MR_GM_CAP_PER_ADJUST", "70000", "MR_GM_CAP_PER_HOUR", "60000"), 0, 0, 0, false, ErrInvalid},
		{"上限是 0", with("MR_GM_CAP_PER_ADJUST", "0"), 0, 0, 0, false, ErrInvalid},
		{"上限是負數", with("MR_GM_CAP_PER_HOUR", "-1"), 0, 0, 0, false, ErrInvalid},
		{"上限不是數字", with("MR_GM_CAP_PER_ADJUST", "十萬"), 0, 0, 0, false, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"MR_JWT_SECRET": strings.Repeat("s", 32)}
			maps.Copy(env, tt.env)
			c, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err != nil {
				return
			}
			if c.GMPort != tt.port || c.GMCapPerAdjust != tt.perAdjust || c.GMCapPerWindow != tt.perWindow || (c.GMSkipped != "") != tt.skipped {
				t.Fatalf("GM 監聽：埠 %d、上限 %d／%d、不開的原因 %q；要埠 %d、上限 %d／%d、%v",
					c.GMPort, c.GMCapPerAdjust, c.GMCapPerWindow, c.GMSkipped, tt.port, tt.perAdjust, tt.perWindow, tt.skipped)
			}
			if tt.port != 0 {
				if c.EdgeNet != netip.MustParsePrefix("172.30.0.0/24") || c.Project != "arcade-next" || c.Slot != "b" || c.SvcBundle != SvcBundleFile {
					t.Fatalf("GM 監聽的連線設定：edge %s、專案 %q、位子 %q、憑據 %q", c.EdgeNet, c.Project, c.Slot, c.SvcBundle)
				}
				if logged := fmt.Sprintln(c.Masked()...); !strings.Contains(logged, fmt.Sprintf("gm_port %d", tt.port)) {
					t.Fatalf("日誌要寫 GM 監聽的埠：%s", logged)
				}
			}
		})
	}
}
