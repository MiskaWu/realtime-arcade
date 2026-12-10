package gameday

import (
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// catalog 是內建的款式資料：bot 用它檢查計畫檔的款式與線注，事後驗算時依版本雜湊取回那一版（和前端的驗算面板同一份資料）。
type catalog struct {
	cat    *engine.Catalog
	titles map[string]string // bot 名稱 → 款式 id（計畫檔沒寫就是第一款）
}

func newCatalog(p *Plan) (*catalog, error) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return nil, fmt.Errorf("註冊機制: %w", err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		return nil, fmt.Errorf("載入款式: %w", err)
	}
	c := &catalog{cat: cat, titles: map[string]string{}}
	for _, b := range p.Bots {
		id := b.Play.Title
		if id == "" {
			id = cat.Titles()[0].Model.ID // LoadAll 保證至少一款
		}
		t, ok := cat.Title(id)
		if !ok {
			return nil, fmt.Errorf("bot %q 的款式 %q 不存在: %w", b.Name, id, ErrPlan)
		}
		for _, lb := range b.Play.LineBets {
			if !t.AllowsLineBet(lb) {
				return nil, fmt.Errorf("bot %q 的線注 %d 不在 %s 的選項 %v 裡: %w", b.Name, lb, id, t.LineBets, ErrPlan)
			}
		}
		c.titles[b.Name] = id
	}
	return c, nil
}

// machine 依版本雜湊取回那一版的款式資料。
func (c *catalog) machine(hash [32]byte) (*sim.Machine, bool) { return c.cat.Machine(hash) }
