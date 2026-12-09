package engine

import (
	"fmt"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// canonicalText 是版本雜湊的標準文字（engine.md §3.6）：涵蓋會影響停點、盤面或倍數的欄位，加上格式版本與款式 id。
// 顯示名稱、線注選項、註解與 YAML 排版都不在內。
func canonicalText(f *titleFile, t *sim.Title, mechanics []mech.Compiled, v versionFile, strips []string) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("%s", schemaV1)
	line("id=%s", t.ID)
	line("grid=%dx%d", t.Reels, t.Rows)
	for i, s := range t.Symbols {
		line("symbol=%s,%s,%s", s.Code, s.ID, f.Symbols[i].Kind)
	}
	for i, m := range mechanics {
		line("mechanic=%s;%s", f.Mechanics[i].ID, m.Info().Canonical)
	}
	for i, s := range t.Symbols {
		for count, pay := range t.Pays[i] {
			if pay != 0 {
				line("pay=%s,%d,%d", s.ID, count, pay)
			}
		}
	}
	line("version=%s;rtp=%s", v.ID, v.RTP) // V11 保證已是既約分數
	for i, s := range strips {
		line("strip=%d,%s", i+1, s)
	}
	return b.String()
}
