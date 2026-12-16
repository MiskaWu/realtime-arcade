package app

import "github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"

// ParseGames 給測試驗遊戲清單資料表的規則（S1）。
func ParseGames(b []byte) error {
	_, err := parseGames(b)
	return err
}

// TableGames 是這個環境的遊戲清單（編號、名稱），照表的順序；測試照它比對，不在測試裡另抄一份。
func TableGames(env api.Env) [][2]string {
	list := rows(env)
	out := make([][2]string, len(list))
	for i, g := range list {
		out[i] = [2]string{string(g.ID), g.Name}
	}
	return out
}

// SlotsTitles 是資料表裡老虎機的款式，照表的順序。新款只加資料表一列，GM 的測試跟著涵蓋它。
func SlotsTitles() []string {
	var out []string
	for _, g := range table {
		if g.Link != nil && g.Link.Game == "slots" {
			out = append(out, g.Link.Title)
		}
	}
	return out
}

// Services 是清單上的遊戲服務（每個服務一個埠變數），照第一次出現的順序。
func Services() []string { return services(table) }

// PortVar 給測試對照服務名稱與埠變數的換法（ML4，和 deploy/bundle/per-env.sh 同一組例子）。
var PortVar = portVar
