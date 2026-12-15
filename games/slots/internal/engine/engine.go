// Package engine 把款式資料檔變成可以開獎的模型（docs/spec/engine.md）：讀 YAML、結構驗證 V1–V14、算版本雜湊、核對理論 RTP。
// 這裡不放判獎邏輯，也不依款式分支；款式之間的差異只來自資料與註冊的機制。
package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 結構驗證的哨兵錯誤（engine.md §4）。
var (
	ErrSchema      = errors.New("款式定義不合規")
	ErrSymbol      = errors.New("符號不合規")
	ErrBet         = errors.New("線注不合規")
	ErrPaytable    = errors.New("賠付表不合規")
	ErrMechanic    = errors.New("機制不合規")
	ErrVersion     = errors.New("RTP 版本不合規")
	ErrReels       = errors.New("輪帶不合規")
	ErrRTPMismatch = errors.New("理論 RTP 與宣告值不同")
	ErrStage       = errors.New("部署環境沒有可以開的款式")
)

// 款式開放的部署環境（engine.md §3.2 的 stages；值和部署的 MR_STAGE 相同）。
const (
	StageNext = "next" // 預備環境
	StageProd = "prod" // 正式環境
)

// Registry 是機制的註冊表：id → 機制。在 main 明確建立，不是全域變數。
type Registry struct {
	byID map[string]mech.Mechanic
}

// NewRegistry 註冊機制；id 重複是程式錯誤。
func NewRegistry(ms ...mech.Mechanic) (*Registry, error) {
	r := &Registry{byID: make(map[string]mech.Mechanic, len(ms))}
	for _, m := range ms {
		if _, dup := r.byID[m.ID()]; dup {
			return nil, fmt.Errorf("機制 %q 重複註冊: %w", m.ID(), ErrMechanic)
		}
		r.byID[m.ID()] = m
	}
	return r, nil
}

// Title 是載入完成的一款老虎機。不可修改。
type Title struct {
	Model     *sim.Title // 盤面、符號、賠付表
	LineBets  []int64    // 可選的線注，嚴格遞增
	Mechanics []mech.Compiled
	Versions  []*Version // 照資料檔的順序
	Default   *Version
	Stages    []string // 開放的部署環境（StageNext、StageProd），照資料檔的順序；沒寫是只有 StageNext
}

// OpenIn 回答這一款是否在部署環境 stage 開放。
func (t *Title) OpenIn(stage string) bool { return slices.Contains(t.Stages, stage) }

// Version 是一款的一個 RTP 版本。
type Version struct {
	ID        string
	RTP       *big.Rat // 宣告值；載入時已核對等於理論值（V12）
	Hash      [32]byte // 版本雜湊
	Canonical string   // 版本雜湊的標準文字
	Machine   *sim.Machine
}

// Version 依 id 找版本。
func (t *Title) Version(id string) (*Version, bool) {
	if i := slices.IndexFunc(t.Versions, func(v *Version) bool { return v.ID == id }); i >= 0 {
		return t.Versions[i], true
	}
	return nil, false
}

// AllowsLineBet 回答線注是不是這一款的選項（game-rules §3）。
func (t *Title) AllowsLineBet(bet int64) bool { return slices.Contains(t.LineBets, bet) }

// Catalog 是全部款式。
type Catalog struct {
	titles []*Title
}

// LoadAll 載入 fsys 第一層的每一個目錄；任何一款不通過就整個失敗（engine.md §8）。
func LoadAll(fsys fs.FS, reg *Registry) (*Catalog, error) {
	dirs, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("列出款式: %w: %w", ErrSchema, err)
	}
	c := &Catalog{}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		t, err := Load(fsys, d.Name(), reg)
		if err != nil {
			return nil, err
		}
		c.titles = append(c.titles, t)
	}
	if len(c.titles) == 0 {
		return nil, fmt.Errorf("沒有任何款式: %w", ErrSchema)
	}
	return c, nil
}

// Titles 是全部款式，照 id 排序。
func (c *Catalog) Titles() []*Title { return c.titles }

// OpenIn 是在部署環境 stage 開放的款式（engine.md §3.2）：伺服器只載入它們，其他款式的 Hello 就是款式不存在。
// stage 不認得、或一款都沒開，回 ErrStage：伺服器不帶著空的款式清單啟動。
func (c *Catalog) OpenIn(stage string) (*Catalog, error) {
	if stage != StageNext && stage != StageProd {
		return nil, fmt.Errorf("部署環境 %q 不是 %s 或 %s: %w", stage, StageNext, StageProd, ErrStage)
	}
	out := &Catalog{}
	for _, t := range c.titles {
		if t.OpenIn(stage) {
			out.titles = append(out.titles, t)
		}
	}
	if len(out.titles) == 0 {
		return nil, fmt.Errorf("部署環境 %s 沒有開放任何款式: %w", stage, ErrStage)
	}
	return out, nil
}

// Title 依 id 找款式。
func (c *Catalog) Title(id string) (*Title, bool) {
	if i := slices.IndexFunc(c.titles, func(t *Title) bool { return t.Model.ID == id }); i >= 0 {
		return c.titles[i], true
	}
	return nil, false
}

// Machine 依版本雜湊找那一版；驗算用它取回局紀錄指的資料（game-rules §9）。
func (c *Catalog) Machine(hash [32]byte) (*sim.Machine, bool) {
	for _, t := range c.titles {
		for _, v := range t.Versions {
			if v.Hash == hash {
				return v.Machine, true
			}
		}
	}
	return nil, false
}
