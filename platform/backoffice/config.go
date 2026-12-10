// Package backoffice 是營運後台：免登入、唯讀的公開頁（ADR-0002；統計介面規格 platform/opsmetrics/SPEC.md §11）。
//
// 資料只經各遊戲的 GameStatsService 取得；v1 公開頁只放已開放那款遊戲的演練 bot，逐款開放、預設關閉。
package backoffice

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config 是後台的設定檔（YAML）。秘密不放在這裡：營運金鑰從 KeyEnv 指名的環境變數讀。
type Config struct {
	Listen         string       `yaml:"listen"`          // 例如 :8090
	BasePath       string       `yaml:"base_path"`       // 對外路徑前綴，例如 /ops/
	StateFile      string       `yaml:"state_file"`      // 記住各款收到過的最大界線與「界線倒退」標記（SPEC §4），重啟後仍在
	RefreshSecs    int          `yaml:"refresh_secs"`    // 刷新快取的間隔；不設是 30 秒（SPEC §4 的建議）
	TrustedProxies []string     `yaml:"trusted_proxies"` // 受信任的反向代理（單一的本機或私有位址）；只有從它們連進來時才採用它們覆寫的 X-Real-IP
	RateLimit      RateConfig   `yaml:"rate_limit"`
	Games          []GameConfig `yaml:"games"`
}

// RateConfig 是公開頁的限流：每個來源每分鐘 PerMinute 個請求、可以一次用掉 Burst 個。
type RateConfig struct {
	PerMinute int `yaml:"per_minute"`
	Burst     int `yaml:"burst"`
}

// GameConfig 是一款遊戲：新增一款遊戲＝加一列（ADR-0002 §2）。
type GameConfig struct {
	ID        string       `yaml:"id"`         // 等於 games/<id>
	Name      string       `yaml:"name"`       // 顯示名稱；遊戲的 Describe 有回報時以它為準
	StatsURL  string       `yaml:"stats_url"`  // 統計監聽埠的內部位址
	KeyEnv    string       `yaml:"key_env"`    // 營運金鑰所在的環境變數名稱
	LaunchDay string       `yaml:"launch_day"` // 上線日（台北時間，YYYY-MM-DD；SPEC §11 開放前判斷的起點）
	Public    PublicConfig `yaml:"public"`
}

// PublicConfig 是「公開演練列」的開關（SPEC §11）：預設關閉。
type PublicConfig struct {
	Enabled       bool      `yaml:"enabled"`
	OpenedAt      time.Time `yaml:"opened_at"`      // 打開開關的時刻（RFC 3339）；關掉再打開要改成新的時刻
	AllowedBuilds []string  `yaml:"allowed_builds"` // 已通過「演練與真人不同房」測試的部署版本，逐位元組比較
}

var (
	gameIDPattern  = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`) // SPEC §3 的格式
	envNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
)

// ErrConfig 是設定檔不合規則。
var ErrConfig = errors.New("設定檔不合規則")

// configProblem 是設定檔裡的一項問題；Validate 把全部問題併在 ErrConfig 底下。
type configProblem string

func (p configProblem) Error() string { return string(p) }

// LoadConfig 讀取並驗證設定檔。
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("讀取設定檔: %w", err)
	}
	return ParseConfig(raw)
}

// ParseConfig 解析並驗證設定檔。
func ParseConfig(raw []byte) (*Config, error) {
	var c Config
	// 不認得的欄位直接拒收：改名或拿掉的欄位（例如舊的 trusted_proxy_hops）留在設定檔裡會被默默忽略。
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate 檢查設定；不合格就拒收，不啟動。
// 「上線日晚於開放時刻」不在這裡拒收：SPEC §11 把它定成那款的顯示狀態「設定錯誤」，其他遊戲照常。
func (c *Config) Validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, configProblem(fmt.Sprintf(format, a...))) }
	if c.Listen == "" {
		bad("listen 不能是空的")
	}
	if len(c.BasePath) < 2 || c.BasePath[0] != '/' || c.BasePath[len(c.BasePath)-1] != '/' {
		bad("base_path %q 要以斜線開頭與結尾，例如 /ops/", c.BasePath)
	}
	if c.StateFile == "" {
		bad("state_file 不能是空的：界線倒退的標記要在重啟後仍在（SPEC §4）")
	}
	if c.RefreshSecs < 0 || c.RateLimit.PerMinute < 0 || c.RateLimit.Burst < 0 {
		bad("refresh_secs、rate_limit 不能是負數")
	}
	if _, err := ParseTrustedProxies(strings.Join(c.TrustedProxies, ",")); err != nil {
		bad("trusted_proxies: %v", err)
	}
	seen := map[string]bool{}
	for i, g := range c.Games {
		if !gameIDPattern.MatchString(g.ID) {
			bad("games[%d].id %q 不合 [a-z0-9-]{1,40}", i, g.ID)
		}
		if seen[g.ID] {
			bad("games[%d].id %q 重複", i, g.ID)
		}
		seen[g.ID] = true
		if g.StatsURL == "" {
			bad("games[%d].stats_url 不能是空的", i)
		}
		if !envNamePattern.MatchString(g.KeyEnv) {
			bad("games[%d].key_env %q 要是環境變數名稱（大寫英數與底線）", i, g.KeyEnv)
		}
		if _, err := dayStart(g.LaunchDay); err != nil {
			bad("games[%d].launch_day: %v", i, err)
		}
		for _, b := range g.Public.AllowedBuilds {
			if !versionPattern.MatchString(b) {
				bad("games[%d].public.allowed_builds 的 %q 不合 SPEC §3 的格式 [A-Za-z0-9._-]{1,64}", i, b)
			}
		}
		if g.Public.Enabled && g.Public.OpenedAt.IsZero() {
			bad("games[%d].public 打開了開關卻沒有 opened_at", i)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrConfig, errors.Join(errs...))
	}
	return nil
}

// Defaults 補上沒設的值。
func (c *Config) Defaults() {
	if c.RefreshSecs == 0 {
		c.RefreshSecs = 30
	}
	if c.RateLimit.PerMinute == 0 {
		c.RateLimit.PerMinute = 60
	}
	if c.RateLimit.Burst == 0 {
		c.RateLimit.Burst = 20
	}
}
