// Package mechset 是全部機制的清單：伺服器、bot、數學報告與測試都從這裡建註冊表，新增機制只改這一處（engine.md §5）。
package mechset

import (
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/cascade"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/holdrespin"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/lines"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/ways"
)

// All 是全部機制。
func All() []mech.Mechanic {
	return []mech.Mechanic{lines.New(), ways.New(), holdrespin.New(), cascade.New(), meter.New()}
}
