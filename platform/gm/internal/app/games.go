package app

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// gamesYAML 是 GM 認得的遊戲（資料表，格式寫在檔頭）。
//
//go:embed games.yaml
var gamesYAML []byte

// table 是載入時驗過的遊戲清單；表錯時 Load 回 tableErr，服務起不來。
var table, tableErr = parseGames(gamesYAML)

// game 是表上的一列：一款遊戲（有積分的是一本帳）。
type game struct {
	ID       gm.GameID `yaml:"id"`
	Name     string    `yaml:"name"`
	Link     *link     `yaml:"link"`     // nil：只記在替身
	Features []feature `yaml:"features"` // 沒寫是 [points]（ADR-0005 決策 11）
	Note     string    `yaml:"note"`     // 這一列的說明：畫面照它講這一款（沒有 points 的列一定要有）
	Envs     []api.Env `yaml:"envs"`     // 只在這幾個環境出現（next、prod）；沒寫是每個環境都有
	// Targets 是局紀錄明細裡目標種類的名稱（代號 → 名稱），給畫面顯示；遊戲回了表上沒有的代號，畫面照原樣寫代號。
	Targets map[string]string `yaml:"targets"`
}

// in 是這一列在不在這個環境的清單上；空的環境是正式（同 api.Env 的零值）。
func (g game) in(env api.Env) bool {
	if env == "" {
		env = api.EnvProd
	}
	return g.Envs == nil || slices.Contains(g.Envs, env)
}

// rows 是這個環境的遊戲清單，照表的順序。示範帳本只在預備站（ADR-0005 決策 5）：預備站的款一款一款接上遊戲之後，
// 示範身分還有一本帳走得完示範流程；正式站每一款本來就記在後台，不需要它。
func rows(env api.Env) []game {
	out := make([]game, 0, len(table))
	for _, g := range table {
		if g.in(env) {
			out = append(out, g)
		}
	}
	return out
}

// games 是這一份服務的遊戲清單（驗收 g-gm-split-modes SM3、SM4），服務的規定、帳本與畫面都照它：
//   - 兩種並存：照環境（rows）。
//   - 只示範：正式站那一份，預備站也一樣（ADR-0007 第 4 題：正式站上的形狀才是預備站驗過的那一個）。
//     每一款記在後台自己的帳本、示範身分都能動，示範帳本那一列只在兩種身分混在一起時用得到。
//   - 只正式：只有接上的列（遊戲服務設了 GM 監聽的埠），沒有替身、沒有示範帳本。
func (c Config) games() []game {
	switch c.Mode {
	case api.ModeDemo:
		return rows(api.EnvProd)
	case api.ModeOfficial:
		var out []game
		for _, g := range rows(c.Env) {
			if c.linked(g) {
				out = append(out, g)
			}
		}
		return out
	case api.ModeBoth:
		return rows(c.Env)
	}
	return nil // 走不到：Load 只放行上面三種，api.New 也擋不認得的模式
}

// linked 是這一列接上了遊戲：有 link、那個遊戲服務設了 GM 監聽的埠。
func (c Config) linked(g game) bool { return g.Link != nil && c.Ports[g.Link.Game] != 0 }

// feature 是一款遊戲在後台有哪些功能（ADR-0005 決策 11）。畫面與 API 照這一欄走，不寫「如果是某款遊戲」的分支。
type feature string

const (
	featurePoints  feature = "points"  // 跨局的積分：餘額與調整
	featureMatches feature = "matches" // 局紀錄查詢（要有 link：接上遊戲的 GM 監聽才查得到）
)

// features 是這一列的功能；沒寫是 [points]。
func (g game) features() []feature {
	if g.Features == nil {
		return []feature{featurePoints}
	}
	return g.Features
}

func (g game) has(f feature) bool { return slices.Contains(g.features(), f) }

// maxNote 是說明的上限（位元組）：畫面一兩行。
const maxNote = 300

// link 是這本帳在哪個遊戲服務的 GM 監聽上。Title 空的是那個服務唯一的一本帳（路徑根 /gm/v1）。
type link struct {
	Game  string `yaml:"game"`
	Title string `yaml:"title"`
}

// base 是這本帳在 GM 監聽上的路徑根。parseGames 驗過款式，這裡不會失敗。
func (l link) base() gamelink.Base {
	if l.Title == "" {
		return gamelink.Root
	}
	b, _ := gamelink.Title(l.Title)
	return b
}

// serviceName 是遊戲服務的名稱：組出環境變數 MR_GM_<大寫>_PORT、位子別名 <專案>-<服務>-a 與身分 <服務>.<專案>.internal，
// 所以格式和 svclink 身分的一段相同：小寫英數與連字號、英數開頭結尾，最多 40 字（ADR-0005 決策 11）。
// 底線不收：環境變數把連字號換成底線，收了底線兩個名稱會換成同一個變數。
var serviceName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$`)

// parseGames 讀遊戲清單並驗：至少一列；編號合 gm.ValidID、不重複；名稱不空、不重複；服務名稱與款式合格式；
// 同一個服務要嘛只有一列沒寫款式、要嘛每一列各寫一款；不認得的欄位與多份文件都拒絕。
func parseGames(b []byte) ([]game, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var f struct {
		Games []game `yaml:"games"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("遊戲清單：%w：%w", ErrConfig, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("遊戲清單只能有一份文件：%w", ErrConfig)
	}
	if len(f.Games) == 0 {
		return nil, fmt.Errorf("遊戲清單沒有遊戲：%w", ErrConfig)
	}
	ids, names := map[gm.GameID]bool{}, map[string]bool{}
	books := map[string][]string{} // 服務 → 各列的款式（沒寫是空字串）
	for _, g := range f.Games {
		name := strings.TrimSpace(g.Name)
		switch {
		case !gm.ValidID(string(g.ID)):
			return nil, fmt.Errorf("遊戲編號 %q 不合格式：%w", g.ID, ErrConfig)
		case ids[g.ID]:
			return nil, fmt.Errorf("遊戲編號 %q 重複：%w", g.ID, ErrConfig)
		case name == "":
			return nil, fmt.Errorf("遊戲 %q 沒有名稱：%w", g.ID, ErrConfig)
		case names[name]:
			return nil, fmt.Errorf("遊戲名稱 %q 重複：%w", name, ErrConfig)
		}
		ids[g.ID], names[name] = true, true
		if err := checkFeatures(g); err != nil {
			return nil, err
		}
		if err := checkEnvs(g); err != nil {
			return nil, err
		}
		if err := checkTargets(g); err != nil {
			return nil, err
		}
		if g.Link == nil {
			continue
		}
		if !serviceName.MatchString(g.Link.Game) {
			return nil, fmt.Errorf("遊戲 %q 的服務名稱 %q 要是小寫英數與連字號、英數開頭結尾、最多 40 字：%w", g.ID, g.Link.Game, ErrConfig)
		}
		if g.Link.Title != "" {
			if _, err := gamelink.Title(g.Link.Title); err != nil {
				return nil, fmt.Errorf("遊戲 %q：%w：%w", g.ID, ErrConfig, err)
			}
		}
		books[g.Link.Game] = append(books[g.Link.Game], g.Link.Title)
	}
	for svc, titles := range books {
		if len(titles) == 1 {
			continue
		}
		if slices.Contains(titles, "") || len(titles) != len(unique(titles)) {
			return nil, fmt.Errorf("服務 %q 有 %d 列：每一列都要寫款式、款式不能重複：%w", svc, len(titles), ErrConfig)
		}
	}
	for _, env := range []api.Env{api.EnvNext, api.EnvProd} {
		if !slices.ContainsFunc(f.Games, func(g game) bool { return g.in(env) }) {
			return nil, fmt.Errorf("遊戲清單在 %s 沒有遊戲：%w", env, ErrConfig)
		}
	}
	return f.Games, nil
}

// checkEnvs 驗一列的環境：只收 next、prod，不重複；寫了就不能是空的（每個環境都有就不寫）。
func checkEnvs(g game) error {
	if g.Envs == nil {
		return nil
	}
	if len(g.Envs) == 0 {
		return fmt.Errorf("遊戲 %q 的環境是空的（每個環境都有就不要寫 envs）：%w", g.ID, ErrConfig)
	}
	seen := map[api.Env]bool{}
	for _, e := range g.Envs {
		if (e != api.EnvNext && e != api.EnvProd) || seen[e] {
			return fmt.Errorf("遊戲 %q 的環境 %v：只收 next、prod，不重複：%w", g.ID, g.Envs, ErrConfig)
		}
		seen[e] = true
	}
	return nil
}

// checkFeatures 驗一列的功能與說明：功能只收 points、matches，不重複、不空；matches 要有 link；沒有 points 的列要有說明。
func checkFeatures(g game) error {
	fs := g.features()
	seen := map[feature]bool{}
	for _, f := range fs {
		if (f != featurePoints && f != featureMatches) || seen[f] {
			return fmt.Errorf("遊戲 %q 的功能 %v：只收 points、matches，不重複：%w", g.ID, fs, ErrConfig)
		}
		seen[f] = true
	}
	note := strings.TrimSpace(g.Note)
	switch {
	case len(fs) == 0:
		return fmt.Errorf("遊戲 %q 的功能是空的：%w", g.ID, ErrConfig)
	case seen[featureMatches] && g.Link == nil:
		return fmt.Errorf("遊戲 %q 查局紀錄要有 link：%w", g.ID, ErrConfig)
	case !seen[featurePoints] && note == "":
		return fmt.Errorf("遊戲 %q 沒有積分，要寫說明（畫面在調整的位置顯示）：%w", g.ID, ErrConfig)
	case len(g.Note) > maxNote:
		return fmt.Errorf("遊戲 %q 的說明超過 %d 位元組：%w", g.ID, maxNote, ErrConfig)
	}
	return nil
}

// targetCode 是目標種類的代號：小寫英數與連字號，最多 64 字（和局紀錄轉接器收的長度相同）。
var targetCode = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// maxTargetName 是目標名稱的上限（位元組）：表格的一格。
const maxTargetName = 60

// checkTargets 驗一列的目標名稱：只有能查局紀錄的列可以寫；代號合格式，名稱不空、不太長。
func checkTargets(g game) error {
	if g.Targets != nil && !g.has(featureMatches) {
		return fmt.Errorf("遊戲 %q 不能查局紀錄，不用寫目標名稱：%w", g.ID, ErrConfig)
	}
	for code, name := range g.Targets {
		if !targetCode.MatchString(code) || strings.TrimSpace(name) == "" || len(name) > maxTargetName {
			return fmt.Errorf("遊戲 %q 的目標 %q 名稱 %q：代號要是小寫英數與連字號、名稱不空且不超過 %d 位元組：%w", g.ID, code, name, maxTargetName, ErrConfig)
		}
	}
	return nil
}

func unique(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return slices.Compact(c)
}

// services 是表上的遊戲服務，照第一次出現的順序。
func services(t []game) []string {
	var out []string
	for _, g := range t {
		if g.Link != nil && !slices.Contains(out, g.Link.Game) {
			out = append(out, g.Link.Game)
		}
	}
	return out
}

// portVar 是服務的埠的環境變數 MR_GM_<大寫、連字號換底線>_PORT，和 deploy/bundle/per-env.sh 的換法相同
// （例子在 platform/gm/testdata/port_vars.tsv，兩邊的測試都讀）。
func portVar(service string) string {
	return "MR_GM_" + strings.ReplaceAll(strings.ToUpper(service), "-", "_") + "_PORT"
}
