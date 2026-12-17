// Package backoffice 是營運後台：免登入、唯讀的公開頁（ADR-0002；統計介面規格 platform/opsmetrics/SPEC.md §11）。
//
// 資料只經各遊戲的 GameStatsService 取得，走 platform/svclink 的雙向憑證（ADR-0006）；
// v1 公開頁只放已開放那款遊戲的演練 bot，逐款開放、預設關閉。
package backoffice

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// StageNext 與 StageProd 是會部署的兩個環境（部署單元的 MR_STAGE）：預備站與正式站。各有一份內嵌的站台設定、跑正式模式；
// 也只有它們能用本次部署的版本當允許的版本。
const (
	StageNext = "next"
	StageProd = "prod"
)

// Config 是一個環境的後台設定（YAML，內嵌在執行檔裡，見 Site）。秘密不放在這裡：
// 營運金鑰從 OpsKeyEnv 指名的環境變數讀，內部連線的憑據從 Link.BundleFile 讀（部署時由 podman secret 掛進來）。
type Config struct {
	Link  LinkConfig   `yaml:"link"`
	Games []GameConfig `yaml:"games"`
}

// LinkConfig 是呼叫遊戲統計監聽的連線（ADR-0006）。身分與位子別名由專案推出：
// 自己是 backoffice.<專案>.internal，那一款是 <遊戲>.<專案>.internal，依序試 <專案>-<遊戲>-a、-b。
type LinkConfig struct {
	Project    string `yaml:"project"`     // 例如 arcade-next
	Port       uint16 `yaml:"port"`        // 遊戲統計監聽的埠
	BundleFile string `yaml:"bundle_file"` // 營運後台的用戶端憑據（PEM），掛進容器的路徑
}

// RateConfig 是公開頁的限流：每個來源每分鐘 PerMinute 個請求、可以一次用掉 Burst 個。
type RateConfig struct {
	PerMinute int
	Burst     int
}

// GameConfig 是一款遊戲：新增一款遊戲＝加一列（ADR-0002 §2）。
type GameConfig struct {
	ID        string       `yaml:"id"`         // 等於 games/<id>
	Name      string       `yaml:"name"`       // 顯示名稱；遊戲的 Describe 有回報時以它為準
	LaunchDay string       `yaml:"launch_day"` // 上線日（台北時間，YYYY-MM-DD；SPEC §11 開放前判斷的起點）
	Public    PublicConfig `yaml:"public"`
	// MemoryStore 標這款的統計只在伺服器記憶體裡（SPEC §4 記憶體儲存的遊戲，裁決 D-2026-12-11-D-02）：
	// 換了開機編號界線從零重記，一次刷新混到兩個開機編號就這次不顯示，頁面寫明「伺服器重啟後從零重算」。
	MemoryStore bool `yaml:"memory_store"`
}

// PublicConfig 是「公開演練列」的開關（SPEC §11）：預設關閉。
type PublicConfig struct {
	Enabled       bool      `yaml:"enabled"`
	OpenedAt      time.Time `yaml:"opened_at"`      // 打開開關的時刻（RFC 3339）；關掉再打開要改成新的時刻
	AllowedBuilds []string  `yaml:"allowed_builds"` // 已通過「演練與真人不同房」測試的部署版本，逐位元組比較
	// AllowDeployedBuild 是「本次部署的版本」（SPEC §11、裁決 D-2026-12-11-D-01、D-2026-12-18-D-01）：允許的版本就是後台自己的
	// 部署單元給的 MR_BUILD_VERSION（ApplyDeployedBuild 填進 AllowedBuilds）。只有 next 與 prod 的設定能寫，不能和手填清單並用。
	AllowDeployedBuild bool `yaml:"allow_deployed_build"`
}

var (
	gameIDPattern  = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`) // SPEC §3 的格式
	// deployedPattern 是部署的映像標籤格式（deploy/bundle/build.sh 打包時也查）；dev、unknown 這類遊戲沒拿到版本時的值都不合。
	deployedPattern = regexp.MustCompile(`^sha-[0-9a-f]{7}$`)
	// placeholderBuilds 是遊戲沒拿到部署版本時回的值：放進清單就等於沒有清單（SPEC §11）。
	placeholderBuilds = []string{"dev", "unknown"}
)

// ErrConfig 是設定不合規則。
var ErrConfig = errors.New("設定不合規則")

// configProblem 是設定裡的一項問題；Validate 把全部問題併在 ErrConfig 底下。
type configProblem string

func (p configProblem) Error() string { return string(p) }

//go:embed sites/*.yaml
var sites embed.FS

// SiteStages 回傳有內嵌站台設定的環境（依名稱排序）。
func SiteStages() []string {
	entries, _ := sites.ReadDir("sites") // 內嵌的目錄一定在，讀不到只會是空清單
	var out []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".yaml"); ok {
			out = append(out, name)
		}
	}
	return out
}

// Site 讀環境 stage 的內嵌設定（sites/<stage>.yaml）並驗證。沒有那個環境的設定回 ErrConfig。
func Site(stage string) (*Config, error) {
	if !slices.Contains(SiteStages(), stage) {
		return nil, fmt.Errorf("%w: 環境 %q 沒有站台設定（有的是 %v）", ErrConfig, stage, SiteStages())
	}
	raw, err := sites.ReadFile(path.Join("sites", stage+".yaml"))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	return ParseConfig(raw, stage)
}

// ParseConfig 解析並驗證環境 stage 的設定。
func ParseConfig(raw []byte, stage string) (*Config, error) {
	var c Config
	// 不認得的欄位直接拒收：改名或拿掉的欄位（例如舊的 stats_url）留在設定裡會被默默忽略。
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	if err := c.Validate(stage); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate 檢查設定；不合格就拒收，不啟動。
// 「上線日晚於開放時刻」不在這裡拒收：SPEC §11 把它定成那款的顯示狀態「設定錯誤」，其他遊戲照常。
func (c *Config) Validate(stage string) error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, configProblem(fmt.Sprintf(format, a...))) }
	if _, err := svclink.ParseIdentity(selfIdentity(c.Link.Project)); err != nil {
		bad("link.project %q 要是小寫英數與連字號（推出的身分 %s 不合規則）", c.Link.Project, selfIdentity(c.Link.Project))
	}
	if c.Link.Port == 0 {
		bad("link.port 不能是 0")
	}
	if !path.IsAbs(c.Link.BundleFile) {
		bad("link.bundle_file %q 要是容器裡的絕對路徑", c.Link.BundleFile)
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
		if _, err := dayStart(g.LaunchDay); err != nil {
			bad("games[%d].launch_day: %v", i, err)
		}
		for _, b := range g.Public.AllowedBuilds {
			if !versionPattern.MatchString(b) || slices.Contains(placeholderBuilds, b) {
				bad("games[%d].public.allowed_builds 的 %q 不合 SPEC §3 的格式 [A-Za-z0-9._-]{1,64}，或是遊戲沒拿到版本時的 dev、unknown", i, b)
			}
		}
		if g.Public.AllowDeployedBuild {
			if stage != StageNext && stage != StageProd {
				bad("games[%d].public.allow_deployed_build 只有會部署的環境（%s、%s）能寫，這是 %q", i, StageNext, StageProd, stage)
			}
			if len(g.Public.AllowedBuilds) > 0 {
				bad("games[%d].public 的 allow_deployed_build 與 allowed_builds 只能擇一", i)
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

// ApplyDeployedBuild 把本次部署的版本（部署單元給的 MR_BUILD_VERSION）填成寫了 allow_deployed_build 的遊戲唯一允許的版本。
// 沒有任何一款這樣寫時不看 version；有的話 version 要合部署的映像標籤格式（sha- 加 7 位小寫十六進位），否則不啟動。
func (c *Config) ApplyDeployedBuild(version string) error {
	uses := slices.ContainsFunc(c.Games, func(g GameConfig) bool { return g.Public.AllowDeployedBuild })
	if !uses {
		return nil
	}
	if !deployedPattern.MatchString(version) {
		return fmt.Errorf("%w: MR_BUILD_VERSION %q 不是部署的映像標籤（sha- 加 7 位小寫十六進位）", ErrConfig, version)
	}
	for i := range c.Games {
		if c.Games[i].Public.AllowDeployedBuild {
			c.Games[i].Public.AllowedBuilds = []string{version}
		}
	}
	return nil
}

// OpsKeyEnv 是一款遊戲的營運金鑰所在的環境變數：MR_OPS_KEY_ 加上代號轉大寫、連字號換底線（例如 MR_OPS_KEY_MEMORY_RUSH）。
func OpsKeyEnv(gameID string) string {
	return "MR_OPS_KEY_" + strings.ToUpper(strings.ReplaceAll(gameID, "-", "_"))
}

func selfIdentity(project string) string { return "backoffice." + project + ".internal" }
