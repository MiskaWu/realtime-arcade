package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
)

// Memory 是記憶體版的儲存（未設定 MR_DATABASE_URL 時使用），行為與 Postgres 版一致。
type Memory struct {
	mu      sync.Mutex
	players map[string]string // id → name
	matches []Match
	replays map[string]Replay
}

// NewMemory 建立空的記憶體儲存。
func NewMemory() *Memory {
	return &Memory{players: map[string]string{}, replays: map[string]Replay{}}
}

// CreatePlayer 新增玩家。
func (m *Memory) CreatePlayer(_ context.Context, p Player) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.players[p.ID] = p.Name
	return nil
}

// SaveMatch 存一局；同 id 重複寫入回 ErrDuplicate（對應資料庫的主鍵衝突）。
func (m *Memory) SaveMatch(_ context.Context, rec *Match) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.matches {
		if m.matches[i].ID == rec.ID {
			return ErrDuplicate
		}
	}
	cp := *rec
	cp.Replay, cp.Result = nil, nil
	cp.Ops = cloneRecords(&rec.Ops)
	m.matches = append(m.matches, cp)
	if rec.Replay != nil {
		m.replays[rec.ID] = Replay{Log: slices.Clone(rec.Replay), Result: slices.Clone(rec.Result)}
	}
	return nil
}

// DailyLeaderboard 回傳某日（YYYY-MM-DD，台北時區）每位真人的最高分，依分數遞減、player_id 遞增。
func (m *Memory) DailyLeaderboard(_ context.Context, day string, limit int) ([]LeaderRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	best := map[string]*LeaderRow{}
	for i := range m.matches {
		rec := &m.matches[i]
		if Day(rec.EndedAt) != day {
			continue
		}
		for _, p := range rec.Players {
			if p.PlayerID == "" {
				continue
			}
			row, ok := best[p.PlayerID]
			if !ok {
				row = &LeaderRow{PlayerID: p.PlayerID, Name: m.players[p.PlayerID]}
				best[p.PlayerID] = row
			}
			row.BestScore = max(row.BestScore, p.Score)
			row.MatchesPlayed++
		}
	}
	rows := make([]LeaderRow, 0, len(best))
	for _, r := range best {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(a, b LeaderRow) int {
		if c := cmp.Compare(b.BestScore, a.BestScore); c != 0 {
			return c
		}
		return cmp.Compare(a.PlayerID, b.PlayerID)
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

// GetReplay 取重播。
func (m *Memory) GetReplay(_ context.Context, matchID string) (Replay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.replays[matchID]
	if !ok {
		return Replay{}, ErrNotFound
	}
	return r, nil
}

// SeatsByPlayers 列出這些玩家在每一局的座位，依局 id 與座位排序（與 Postgres 版的 uuid 排序一致：小寫十六進位的字串序就是位元組序）。
// 玩家 id 不是 UUID 時回錯誤（Postgres 版會因型別轉換失敗），不當成查無資料。
func (m *Memory) SeatsByPlayers(_ context.Context, playerIDs []string) ([]PlayerSeat, error) {
	want := make(map[string]bool, len(playerIDs))
	for _, id := range playerIDs {
		if _, err := parseUUID(id); err != nil {
			return nil, err
		}
		want[id] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PlayerSeat
	for i := range m.matches {
		for _, p := range m.matches[i].Players {
			if p.PlayerID != "" && want[p.PlayerID] {
				out = append(out, PlayerSeat{MatchID: m.matches[i].ID, MatchPlayer: p})
			}
		}
	}
	slices.SortFunc(out, func(a, b PlayerSeat) int {
		return cmp.Or(cmp.Compare(a.MatchID, b.MatchID), cmp.Compare(a.Seat, b.Seat))
	})
	return out, nil
}

// Ping 永遠成功。
func (m *Memory) Ping(context.Context) error { return nil }

// Close 不做事。
func (m *Memory) Close() {}

// EachOpsMatch 實作 OpsReader（依場次編號排序）。
func (m *Memory) EachOpsMatch(_ context.Context, fromMS, toMS int64, fn func(*OpsMatch) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []OpsMatch
	for i := range m.matches {
		rec := &m.matches[i]
		om := OpsMatch{ID: rec.ID, RulesVersion: rec.RulesVersion, EndedAtMS: rec.EndedAt.UnixMilli(), Records: cloneRecords(&rec.Ops)}
		for s := range rec.Players {
			om.PlayerIDs[s] = rec.Players[s].PlayerID
		}
		if om.touches(fromMS, toMS) {
			out = append(out, om)
		}
	}
	slices.SortFunc(out, func(a, b OpsMatch) int { return cmp.Compare(a.ID, b.ID) })
	for i := range out {
		if err := fn(&out[i]); err != nil {
			return fmt.Errorf("ops match %s: %w", out[i].ID, err)
		}
	}
	return nil
}
