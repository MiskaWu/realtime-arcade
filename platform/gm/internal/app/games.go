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
)

// gamesYAML 是 GM 認得的遊戲（資料表，格式寫在檔頭）。
//
//go:embed games.yaml
var gamesYAML []byte

// table 是載入時驗過的遊戲清單；表錯時 Load 回 tableErr，服務起不來。
var table, tableErr = parseGames(gamesYAML)

// game 是表上的一列：一本帳。
type game struct {
	ID   gm.GameID `yaml:"id"`
	Name string    `yaml:"name"`
	Link *link     `yaml:"link"` // nil：只記在替身
}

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
// 所以只能是小寫英數、字母開頭（連字號進不了環境變數名）。
var serviceName = regexp.MustCompile(`^[a-z][a-z0-9]{0,30}$`)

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
		if g.Link == nil {
			continue
		}
		if !serviceName.MatchString(g.Link.Game) {
			return nil, fmt.Errorf("遊戲 %q 的服務名稱 %q 要是小寫英數、字母開頭：%w", g.ID, g.Link.Game, ErrConfig)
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
	return f.Games, nil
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

// portVar 是服務的埠的環境變數 MR_GM_<大寫>_PORT。
func portVar(service string) string { return "MR_GM_" + strings.ToUpper(service) + "_PORT" }
