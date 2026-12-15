// Package storetest 是 store 的測試工具：記憶體版與 Postgres 版共用的行為契約，以及隔離 schema 的 Postgres。
// 只給測試 import。
package storetest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// Store 是記憶體版與 Postgres 版共同的行為契約。
type Store interface {
	CreatePlayer(ctx context.Context, p store.Player) error
	SaveMatch(ctx context.Context, rec *store.Match) error
	DailyLeaderboard(ctx context.Context, day string, limit int) ([]store.LeaderRow, error)
	GetReplay(ctx context.Context, matchID string) (store.Replay, error)
	SeatsByPlayers(ctx context.Context, playerIDs []string) ([]store.PlayerSeat, error)
	EachOpsMatch(ctx context.Context, fromMS, toMS int64, fn func(*store.OpsMatch) error) (int64, error)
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

// opsMatch 組一場帶營運紀錄的局：座位 1 是真人，其餘是 bot；三種紀錄各有幾筆，時刻落在開局到結束之間。
func opsMatch(end time.Time, human string) *store.Match {
	m := newMatch(end, [4]string{"", human, "", ""}, [4]uint64{0, 100, 0, 0}, false)
	start := m.StartedAt.UnixMilli()
	m.Ops = opsrec.Records{
		Settlements: []opsrec.Settlement{
			{Seat: 1, ClientSeq: 1, AtMS: start + 1000, Bet: 3, Payout: 30, Target: "ssd", Build: "b1"},
			{Seat: 0, ClientSeq: 4, AtMS: start + 1050, Bet: 2, Payout: 0, Target: "memory-card", Build: "b1"},
		},
		Refunds: []opsrec.Refund{{Seat: 1, ClientSeq: 2, AtMS: start + 90_000, Amount: 5, Build: "b1"}},
		Ledger: []opsrec.LedgerEntry{
			{Seat: 1, ClientSeq: 1, AtMS: start + 500, Kind: opsrec.EntryWager, Amount: 3, Build: "b1"},
			{Seat: 1, ClientSeq: 2, AtMS: start + 600, Kind: opsrec.EntryWager, Amount: 5, Build: "b1"},
			{Seat: 0, ClientSeq: 4, AtMS: start + 700, Kind: opsrec.EntryWager, Amount: 2, Build: "b1"},
			{Seat: 1, ClientSeq: 1, AtMS: start + 1000, Kind: opsrec.EntryPayout, Amount: 30, Build: "b1"},
			{Seat: 0, ClientSeq: 4, AtMS: start + 1050, Kind: opsrec.EntryLose, Amount: 2, Build: "b1"},
			{Seat: 1, ClientSeq: 2, AtMS: start + 90_000, Kind: opsrec.EntryRefund, Amount: 5, Build: "b1"},
		},
	}
	return m
}

// RunOpsContract 是營運紀錄的契約：跟著局在同一次寫入落庫，依範圍讀回整場（store.OpsReader）。
func RunOpsContract(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	t.Run("營運紀錄跟著局寫入，讀回整場；只讀碰到範圍的場", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		human := ids.UUID()
		if err := s.CreatePlayer(ctx, store.Player{ID: human, Name: "Alice"}); err != nil {
			t.Fatal(err)
		}
		end := time.Date(2026, 12, 10, 4, 1, 30, 0, time.UTC)
		m1 := opsMatch(end, human)
		m2 := opsMatch(end.Add(10*time.Minute), human)
		for _, m := range []*store.Match{m1, m2} {
			if err := s.SaveMatch(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		// 範圍只蓋到 m1 的第一筆分錄那一刻：m1 整場（包括範圍外的紀錄）都要讀回來，m2 不碰到範圍。
		first := m1.Ops.Ledger[0].AtMS
		got, err := collectOps(ctx, s, first, first+1)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != m1.ID {
			t.Fatalf("應只讀回 m1，實際 %d 場：%+v", len(got), got)
		}
		g := got[0]
		if g.RulesVersion != 1 || g.EndedAtMS != end.UnixMilli() || g.PlayerIDs != [4]string{"", human, "", ""} {
			t.Errorf("場的欄位不符：%+v", g)
		}
		if !equalOps(g.Records, m1.Ops) {
			t.Errorf("營運紀錄讀回來不一樣：\n得 %+v\n應 %+v", g.Records, m1.Ops)
		}
		// 結束時刻落在範圍內也算碰到。
		got, err = collectOps(ctx, s, end.Add(10*time.Minute).UnixMilli(), end.Add(11*time.Minute).UnixMilli())
		if err != nil || len(got) != 1 || got[0].ID != m2.ID {
			t.Errorf("結束時刻在範圍內的場應讀回：%v %+v", err, got)
		}
		got, err = collectOps(ctx, s, end.Add(time.Hour).UnixMilli(), end.Add(2*time.Hour).UnixMilli())
		if err != nil || len(got) != 0 {
			t.Errorf("範圍內沒有紀錄時應回空：%v %+v", err, got)
		}
		// 一場裡只要有一筆紀錄落在範圍內（即使在場的起訖之外，例如繞過寫入路徑寫入的重複），整場都要讀回（裁決 M-01 第 6 點 (a)）。
		m3 := opsMatch(end.Add(time.Hour), human)
		late := end.Add(3 * time.Hour).UnixMilli()
		m3.Ops.Settlements = append(m3.Ops.Settlements, opsrec.Settlement{Seat: 2, ClientSeq: 9, AtMS: late, Bet: 1, Target: "ssd", Build: "b2"})
		if err = s.SaveMatch(ctx, m3); err != nil {
			t.Fatal(err)
		}
		got, err = collectOps(ctx, s, late, late+60_000)
		if err != nil || len(got) != 1 || got[0].ID != m3.ID || len(got[0].Settlements) != 3 {
			t.Errorf("只有場外那一筆落在範圍內時，整場也要讀回：%v %+v", err, got)
		}
	})

	// 憲法第 3 條「每局只結算一次」的落庫那一側：落庫器重試（提交成功但回應逾時）或任何路徑把同一局再寫一次，
	// 即使第二次的內容不同，也只回 ErrDuplicate、什麼都不留下：分錄、結算、退款、座位、排行榜、重播都和第一次一樣。
	t.Run("同一局再寫一次（內容不同也一樣）只留第一次", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		human := ids.UUID()
		if err := s.CreatePlayer(ctx, store.Player{ID: human, Name: "Alice"}); err != nil {
			t.Fatal(err)
		}
		end := time.Date(2026, 12, 11, 4, 1, 30, 0, time.UTC)
		first := opsMatch(end, human)
		first.Replay, first.Result = []byte("log-first"), []byte("result-first")
		if err := s.SaveMatch(ctx, first); err != nil {
			t.Fatal(err)
		}
		retry := opsMatch(end, human)
		retry.ID = first.ID
		retry.Players[1].Score, retry.Players[1].Chips = 999, 999
		retry.Replay, retry.Result = []byte("log-retry"), []byte("result-retry")
		retry.Ops.Settlements = append(retry.Ops.Settlements, retry.Ops.Settlements[0])
		retry.Ops.Ledger = append(retry.Ops.Ledger, retry.Ops.Ledger[0], retry.Ops.Ledger[3])
		if err := s.SaveMatch(ctx, retry); !errors.Is(err, store.ErrDuplicate) {
			t.Fatalf("同一局再寫一次應回 store.ErrDuplicate，實際 %v", err)
		}
		got, err := collectOps(ctx, s, 0, end.Add(time.Hour).UnixMilli())
		if err != nil || len(got) != 1 || got[0].ID != first.ID {
			t.Fatalf("應只有一場：%v %+v", err, got)
		}
		if !equalOps(got[0].Records, first.Ops) {
			t.Errorf("第二次寫入留下了紀錄：\n得 %+v\n應 %+v", got[0].Records, first.Ops)
		}
		rows, err := s.DailyLeaderboard(ctx, store.Day(end), 10)
		if err != nil || len(rows) != 1 || rows[0].MatchesPlayed != 1 || rows[0].BestScore != first.Players[1].Score {
			t.Errorf("排行榜應只算第一次的一局：%v %+v", err, rows)
		}
		seats, err := s.SeatsByPlayers(ctx, []string{human})
		if err != nil || len(seats) != 1 {
			t.Errorf("座位應只有一筆：%v %+v", err, seats)
		}
		r, err := s.GetReplay(ctx, first.ID)
		if err != nil || !bytes.Equal(r.Log, first.Replay) || !bytes.Equal(r.Result, first.Result) {
			t.Errorf("重播應是第一次的：%v %q", err, r.Log)
		}
	})
}

// RunDrillContract 是演練身分的契約（驗收 m-drill D4；platform/opsmetrics/SPEC.md §3）：演練登入建立的玩家記著演練與族群，
// 統計讀場時跟著座位讀回；兩個只給一個的玩家建不起來。
func RunDrillContract(t *testing.T, open func(t *testing.T) Store) {
	t.Helper()
	t.Run("演練玩家的身分跟著座位讀回；真人與補位 bot 是空的", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		drill, human := ids.UUID(), ids.UUID()
		if err := s.CreatePlayer(ctx, store.Player{ID: drill, Name: "bot", Drill: "d1", Cohort: "a"}); err != nil {
			t.Fatal(err)
		}
		if err := s.CreatePlayer(ctx, store.Player{ID: human, Name: "Alice"}); err != nil {
			t.Fatal(err)
		}
		end := time.Date(2026, 12, 11, 4, 1, 30, 0, time.UTC)
		m := opsMatch(end, human)
		m.Players[0].PlayerID = drill
		if err := s.SaveMatch(ctx, m); err != nil {
			t.Fatal(err)
		}
		got, err := collectOps(ctx, s, end.Add(-time.Hour).UnixMilli(), end.Add(time.Hour).UnixMilli())
		if err != nil || len(got) != 1 {
			t.Fatalf("應讀回 1 場：%v %+v", err, got)
		}
		want := [4]store.DrillTag{{Drill: "d1", Cohort: "a"}}
		if got[0].PlayerIDs != [4]string{drill, human, "", ""} || got[0].Drills != want {
			t.Errorf("座位的演練身分不符：玩家 %v 演練 %+v", got[0].PlayerIDs, got[0].Drills)
		}
	})
	t.Run("演練的 bot 不上排行榜：排行榜只有真人", func(t *testing.T) {
		s := open(t)
		ctx := t.Context()
		drill, human := ids.UUID(), ids.UUID()
		for _, p := range []store.Player{{ID: drill, Name: "bot", Drill: "d1", Cohort: "a"}, {ID: human, Name: "Alice"}} {
			if err := s.CreatePlayer(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		day := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC) // 台北 12-11 00:00
		if err := s.SaveMatch(ctx, newMatch(day.Add(time.Hour), [4]string{drill, human, "", ""}, [4]uint64{9000, 100, 0, 0}, true)); err != nil {
			t.Fatal(err)
		}
		rows, err := s.DailyLeaderboard(ctx, "2026-12-11", 10)
		if err != nil || len(rows) != 1 || rows[0].PlayerID != human {
			t.Errorf("排行榜應只有真人 Alice：%v %+v", err, rows)
		}
	})
	t.Run("演練與族群只給一個的玩家建不起來", func(t *testing.T) {
		s := open(t)
		for _, p := range []store.Player{{ID: ids.UUID(), Name: "x", Drill: "d1"}, {ID: ids.UUID(), Name: "y", Cohort: "a"}} {
			if err := s.CreatePlayer(t.Context(), p); !errors.Is(err, store.ErrInvalidPlayer) {
				t.Errorf("%+v 應回 store.ErrInvalidPlayer，得 %v", p, err)
			}
		}
	})
}

// errUnsorted：EachOpsMatch 交出的場沒有依場次編號排序。
var errUnsorted = errors.New("沒有依場次編號排序")

// equalOps 比較兩份營運紀錄（順序照寫入）；nil 與空切片視為相同。
func equalOps(a, b opsrec.Records) bool {
	return slices.Equal(a.Settlements, b.Settlements) && slices.Equal(a.Refunds, b.Refunds) && slices.Equal(a.Ledger, b.Ledger)
}

// collectOps 把 EachOpsMatch 交出的每一場收成切片（複製一份：交出的場只在呼叫期間有效），並檢查依場次編號排序。
func collectOps(ctx context.Context, s Store, fromMS, toMS int64) ([]store.OpsMatch, error) {
	var out []store.OpsMatch
	_, err := s.EachOpsMatch(ctx, fromMS, toMS, func(m *store.OpsMatch) error {
		cp := *m
		cp.Settlements, cp.Refunds, cp.Ledger = slices.Clone(m.Settlements), slices.Clone(m.Refunds), slices.Clone(m.Ledger)
		if n := len(out); n > 0 && out[n-1].ID >= cp.ID {
			return errUnsorted
		}
		out = append(out, cp)
		return nil
	})
	return out, err //nolint:wrapcheck // 測試工具
}
