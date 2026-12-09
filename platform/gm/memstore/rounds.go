package memstore

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Rounds 是記憶體版的局紀錄：各款遊戲提供查局的端點之前的替身。Add 照結算的順序加一局（測試與本機示範用）。
type Rounds struct {
	mu     sync.Mutex
	played map[gm.PlayerID][]gm.Round // 照結算的順序
}

var _ gm.Rounds = (*Rounds)(nil)

// NewRounds 建一份空的局紀錄。
func NewRounds() *Rounds { return &Rounds{played: map[gm.PlayerID][]gm.Round{}} }

// Add 加一局。
func (r *Rounds) Add(p gm.PlayerID, rd gm.Round) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.played[p] = append(r.played[p], rd)
}

// Recent 見 gm.Rounds。
func (r *Rounds) Recent(_ context.Context, p gm.PlayerID, limit int) ([]gm.Round, error) {
	if limit < 1 || limit > gm.MaxRounds {
		return nil, fmt.Errorf("最近 %d 局：%w", limit, gm.ErrInvalid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	all := r.played[p]
	out := slices.Clone(all[max(0, len(all)-limit):])
	slices.Reverse(out)
	return out, nil
}
