// Package storetest 是 store 的測試工具：記憶體版與 Postgres 版共用的行為契約，以及隔離 schema 的 Postgres。
// 只給測試 import。
package storetest

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// Store 是記憶體版與 Postgres 版共同的行為契約。
type Store interface {
	CreatePlayer(ctx context.Context, p store.Player) error
	SaveMatch(ctx context.Context, rec *store.Match) error
	DailyLeaderboard(ctx context.Context, day string, limit int) ([]store.LeaderRow, error)
	GetReplay(ctx context.Context, matchID string) (store.Replay, error)
	SeatsByPlayers(ctx context.Context, playerIDs []string) ([]store.PlayerSeat, error)
}

// newMatch 組一局：scores[i] 為 0 且 who[i] 為空表示 bot。
func newMatch(end time.Time, who [4]string, scores [4]uint64, withReplay bool) *store.Match {
	m := &store.Match{
		ID: ids.UUID(), RulesVersion: 1, FinalHash: 0xfedcba9876543210,
		StartedAt: end.Add(-90 * time.Second), EndedAt: end,
	}
	m.Seed[0], m.Commit[0] = 1, 2
	for i := range 4 {
		m.Players[i] = store.MatchPlayer{Seat: uint8(i), PlayerID: who[i], Score: scores[i], Chips: scores[i], Wagered: 10, PaidOut: 5}
	}
	if withReplay {
		m.Replay, m.Result = []byte("log-"+m.ID), []byte("result-"+m.ID)
	}
	return m
}

// RunContract 對 open 產生的每個新儲存跑同一組行為斷言。
func RunContract(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	t.Run("排行榜每人取當日最高分並排除 bot 與他日", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		a, b, c := ids.UUID(), ids.UUID(), ids.UUID()
		for _, p := range []store.Player{{ID: a, Name: "Alice"}, {ID: b, Name: "Bob"}, {ID: c, Name: "Carol"}} {
			if err := s.CreatePlayer(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		// 台北 2026-12-05 00:00 = UTC 12-04 16:00。
		day5 := time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)
		save := func(m *store.Match) {
			t.Helper()
			if err := s.SaveMatch(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		save(newMatch(day5.Add(time.Hour), [4]string{a, b, "", ""}, [4]uint64{300, 500, 9999, 9999}, true))
		save(newMatch(day5.Add(2*time.Hour), [4]string{a, "", "", ""}, [4]uint64{700, 0, 0, 0}, true))
		save(newMatch(day5.Add(-time.Second), [4]string{c, "", "", ""}, [4]uint64{99999, 0, 0, 0}, true)) // 台北 12-04 23:59:59
		save(newMatch(day5.Add(3*time.Hour), [4]string{c, "", "", ""}, [4]uint64{500, 0, 0, 0}, false))

		rows, err := s.DailyLeaderboard(ctx, "2026-12-05", 10)
		if err != nil {
			t.Fatal(err)
		}
		wantFirst := store.LeaderRow{PlayerID: a, Name: "Alice", BestScore: 700, MatchesPlayed: 2}
		if len(rows) != 3 || rows[0] != wantFirst {
			t.Fatalf("排行榜不符：%+v", rows)
		}
		// Bob 與 Carol 同分 500：依 player_id 遞增。
		lo, hi := b, c
		if hi < lo {
			lo, hi = hi, lo
		}
		if rows[1].PlayerID != lo || rows[2].PlayerID != hi || rows[1].BestScore != 500 || rows[2].MatchesPlayed != 1 {
			t.Errorf("同分排序或場次不符：%+v", rows[1:])
		}
		if rows, _ := s.DailyLeaderboard(ctx, "2026-12-05", 1); len(rows) != 1 {
			t.Errorf("limit 未生效：%d 列", len(rows))
		}
		if rows, _ := s.DailyLeaderboard(ctx, "2026-12-04", 10); len(rows) != 1 || rows[0].BestScore != 99999 {
			t.Errorf("台北時區的日期切分錯誤：%+v", rows)
		}
	})

	t.Run("重播可讀回；缺重播與不存在的局回 store.ErrNotFound", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		end := time.Date(2026, 12, 5, 4, 0, 0, 0, time.UTC)
		with := newMatch(end, [4]string{}, [4]uint64{}, true)
		without := newMatch(end, [4]string{}, [4]uint64{}, false)
		for _, m := range []*store.Match{with, without} {
			if err := s.SaveMatch(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		r, err := s.GetReplay(ctx, with.ID)
		if err != nil || !bytes.Equal(r.Log, with.Replay) || !bytes.Equal(r.Result, with.Result) {
			t.Fatalf("重播讀回不符：%v %q", err, r.Log)
		}
		for _, id := range []string{without.ID, ids.UUID(), "not-a-uuid"} {
			if _, err := s.GetReplay(ctx, id); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("GetReplay(%q) 應回 store.ErrNotFound，實際 %v", id, err)
			}
		}
	})

	t.Run("同一局寫兩次回 store.ErrDuplicate", func(t *testing.T) {
		s := open(t)
		m := newMatch(time.Date(2026, 12, 5, 4, 0, 0, 0, time.UTC), [4]string{}, [4]uint64{}, true)
		if err := s.SaveMatch(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveMatch(t.Context(), m); !errors.Is(err, store.ErrDuplicate) {
			t.Fatalf("重複寫入應回 store.ErrDuplicate，實際 %v", err)
		}
	})

	t.Run("依玩家列出每局的座位：只列指定的玩家，依局與座位排序", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		a, b, c := ids.UUID(), ids.UUID(), ids.UUID()
		for _, p := range []store.Player{{ID: a, Name: "Alice"}, {ID: b, Name: "Bob"}, {ID: c, Name: "Carol"}} {
			if err := s.CreatePlayer(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		end := time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC)
		m1 := newMatch(end, [4]string{"", a, c, b}, [4]uint64{0, 300, 400, 500}, true)
		m2 := newMatch(end.Add(time.Minute), [4]string{b, "", "", ""}, [4]uint64{700, 0, 0, 0}, false)
		m3 := newMatch(end.Add(2*time.Minute), [4]string{c, "", "", ""}, [4]uint64{900, 0, 0, 0}, true)
		for _, m := range []*store.Match{m1, m2, m3} {
			if err := s.SaveMatch(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := s.SeatsByPlayers(ctx, []string{a, b})
		if err != nil {
			t.Fatal(err)
		}
		want := map[store.PlayerSeat]bool{
			{MatchID: m1.ID, MatchPlayer: m1.Players[1]}: true,
			{MatchID: m1.ID, MatchPlayer: m1.Players[3]}: true,
			{MatchID: m2.ID, MatchPlayer: m2.Players[0]}: true,
		}
		if len(rows) != len(want) {
			t.Fatalf("應有 %d 列，實際 %d：%+v", len(want), len(rows), rows)
		}
		for i, r := range rows {
			if !want[r] {
				t.Errorf("多出或內容不符的列：%+v", r)
			}
			if i > 0 && (rows[i-1].MatchID > r.MatchID || rows[i-1].MatchID == r.MatchID && rows[i-1].Seat >= r.Seat) {
				t.Errorf("沒有依局與座位排序：%+v 在 %+v 之後", r, rows[i-1])
			}
		}
		if rows, err := s.SeatsByPlayers(ctx, nil); err != nil || len(rows) != 0 {
			t.Errorf("沒有玩家時應回空：%v %+v", err, rows)
		}
		if _, err := s.SeatsByPlayers(ctx, []string{"not-a-uuid"}); err == nil {
			t.Error("不合法的玩家 id 應回錯誤，不能當成查無資料")
		}
	})
}
