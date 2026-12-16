package storetest

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// GMStore 是 GM 監聽的局紀錄查詢（protocol.md §9）在記憶體版與 Postgres 版共同的行為。
type GMStore interface {
	CreatePlayer(ctx context.Context, p store.Player) error
	SaveMatch(ctx context.Context, rec *store.Match) error
	GMMatches(ctx context.Context, q store.GMPageQuery) ([]store.GMSeat, error)
	GMMatch(ctx context.Context, q store.GMDetailQuery) (store.GMDetail, error)
}

// gmFixture 是一組固定的局：玩家 a 在範圍內坐了四局（其中兩局結束在同一毫秒）、範圍外一局；b 和 a 同坐第一局；d 是演練玩家。
// 結束時刻帶微秒：查詢取到毫秒再排序，兩種儲存的結果要一樣。
type gmFixture struct {
	a, b, d                         string
	first, second, tieX, tieY, past *store.Match
	botsOnly, drill                 *store.Match
}

// 台北 2026-12-16 11:12:45.123456 = UTC 03:12:45.123456。
var gmT0 = time.Date(2026, 12, 16, 3, 12, 45, 123456000, time.UTC)

func gmMatch(end time.Time, who [4]string) *store.Match {
	m := newMatch(end, who, [4]uint64{11, 22, 33, 44}, false)
	for i := range m.Players {
		m.Players[i].Wagered, m.Players[i].PaidOut = uint64(100*(i+1)), uint64(10*(i+1))
	}
	return m
}

func newGMFixture(t *testing.T, s GMStore) gmFixture {
	t.Helper()
	ctx := t.Context()
	f := gmFixture{a: ids.UUID(), b: ids.UUID(), d: ids.UUID()}
	for _, p := range []store.Player{{ID: f.a, Name: "A"}, {ID: f.b, Name: "B"}, {ID: f.d, Name: "D", Drill: "gm-l3", Cohort: "c1"}} {
		if err := s.CreatePlayer(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	f.first = gmMatch(gmT0, [4]string{f.b, "", f.a, ""})
	start := f.first.StartedAt.UnixMilli()
	f.first.Ops = opsrec.Records{
		Settlements: []opsrec.Settlement{
			{Seat: 2, ClientSeq: 1, AtMS: start + 2000, Bet: 200, Payout: 450, Target: "gpu-boss", Build: "v1"},
			{Seat: 2, ClientSeq: 0, AtMS: start + 1000, Bet: 100, Payout: 0, Target: "memory-card", Build: "v1"},
			{Seat: 0, ClientSeq: 5, AtMS: start + 1500, Bet: 300, Payout: 0, Target: "ssd", Build: "v1"},
		},
		Refunds: []opsrec.Refund{
			{Seat: 2, ClientSeq: 2, AtMS: start + 3000, Amount: 100, Build: "v1"},
			{Seat: 0, ClientSeq: 6, AtMS: start + 3500, Amount: 300, Build: "v1"},
		},
	}
	f.second = gmMatch(time.Date(2026, 12, 15, 22, 1, 7, 0, time.UTC), [4]string{f.a, "", "", ""})
	tie := time.Date(2026, 12, 13, 8, 0, 0, 500100000, time.UTC)
	f.tieX = gmMatch(tie, [4]string{"", f.a, "", ""})
	f.tieY = gmMatch(tie.Add(800*time.Microsecond), [4]string{"", "", "", f.a}) // 同一毫秒、晚 0.8 毫秒
	f.past = gmMatch(time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC), [4]string{"", "", f.a, ""})
	f.botsOnly = gmMatch(gmT0.Add(-time.Hour), [4]string{"", "", "", ""})
	f.drill = gmMatch(gmT0.Add(-2*time.Hour), [4]string{"", f.d, "", ""})
	for _, m := range []*store.Match{f.first, f.second, f.tieX, f.tieY, f.past, f.botsOnly, f.drill} {
		if err := s.SaveMatch(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// seatOf 是 m 裡玩家 p 的座位，轉成查詢回的那一列。
func seatOf(m *store.Match, p string) store.GMSeat {
	for _, mp := range m.Players {
		if mp.PlayerID == p {
			return store.GMSeat{
				MatchID: m.ID, EndedAtMS: m.EndedAt.UnixMilli(), RulesVersion: m.RulesVersion, Seat: mp.Seat,
				Score: mp.Score, Chips: mp.Chips, Wagered: mp.Wagered, PaidOut: mp.PaidOut,
			}
		}
	}
	panic("玩家不在這一局")
}

// newestFirst 照查詢的順序排：結束時刻（毫秒）新的在前，同一毫秒局號大的在前。
func newestFirst(rows []store.GMSeat) []store.GMSeat {
	out := slices.Clone(rows)
	slices.SortFunc(out, func(x, y store.GMSeat) int {
		return cmp.Or(cmp.Compare(y.EndedAtMS, x.EndedAtMS), cmp.Compare(y.MatchID, x.MatchID))
	})
	return out
}

// RunGMContract 是 GM 監聽的局紀錄查詢的契約（驗收 g-mr-gm-lookup ML12、ML13、ML14 的儲存那一側）。
func RunGMContract(t *testing.T, open func(t *testing.T) GMStore) {
	t.Helper()
	week := func(p string) store.GMPageQuery {
		return store.GMPageQuery{PlayerID: p, FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 50}
	}
	t.Run("清單：範圍內這位玩家自己的座位，新的在前；別人、bot 與範圍外的日子不在", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		got, err := s.GMMatches(t.Context(), week(f.a))
		if err != nil {
			t.Fatal(err)
		}
		want := newestFirst([]store.GMSeat{seatOf(f.first, f.a), seatOf(f.second, f.a), seatOf(f.tieX, f.a), seatOf(f.tieY, f.a)})
		if !slices.Equal(got, want) {
			t.Errorf("清單\n得 %+v\n要 %+v", got, want)
		}
		if got[0].EndedAtMS != gmT0.UnixMilli() || got[0].EndedAtMS%1000 != 123 {
			t.Errorf("結束時刻要取到毫秒（%d），得 %d", gmT0.UnixMilli(), got[0].EndedAtMS)
		}
		past, err := s.GMMatches(t.Context(), store.GMPageQuery{PlayerID: f.a, FromDay: "2026-12-09", ToDay: "2026-12-09", Limit: 50})
		if err != nil || !slices.Equal(past, []store.GMSeat{seatOf(f.past, f.a)}) {
			t.Errorf("只查 12-09 應只有那一局：%+v %v", past, err)
		}
		none, err := s.GMMatches(t.Context(), week(ids.UUID()))
		if err != nil || len(none) != 0 {
			t.Errorf("沒見過的玩家是空的（不分有沒有這位玩家）：%+v %v", none, err)
		}
	})
	t.Run("清單：一頁的筆數照 Limit，游標接得上、不重不漏（同一毫秒的兩局也是）", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		all, err := s.GMMatches(t.Context(), week(f.a))
		if err != nil {
			t.Fatal(err)
		}
		var walked []store.GMSeat
		q := week(f.a)
		q.Limit = 1
		for range len(all) + 1 {
			page, perr := s.GMMatches(t.Context(), q)
			if perr != nil {
				t.Fatal(perr)
			}
			if len(page) > 1 {
				t.Fatalf("Limit 1 回了 %d 列", len(page))
			}
			if len(page) == 0 {
				break
			}
			walked = append(walked, page[0])
			q.Before = &store.GMCursor{EndedAtMS: page[0].EndedAtMS, MatchID: page[0].MatchID}
		}
		if !slices.Equal(walked, all) {
			t.Errorf("一頁一列走完\n得 %+v\n要 %+v", walked, all)
		}
	})
	t.Run("清單：偽造的游標只會縮小結果，不會擴大到範圍或玩家之外", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		all, err := s.GMMatches(t.Context(), week(f.a))
		if err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct {
			cur  store.GMCursor
			want []store.GMSeat
		}{
			"未來的時刻":      {store.GMCursor{EndedAtMS: 1 << 52, MatchID: "ffffffff-ffff-ffff-ffff-ffffffffffff"}, all},
			"很舊的時刻":      {store.GMCursor{EndedAtMS: 0, MatchID: "00000000-0000-0000-0000-000000000000"}, nil},
			"範圍之前那一局":    {store.GMCursor{EndedAtMS: f.past.EndedAt.UnixMilli(), MatchID: f.past.ID}, nil},
			"別人在範圍外的局之後": {store.GMCursor{EndedAtMS: f.drill.EndedAt.UnixMilli(), MatchID: f.drill.ID}, all[1:]},
		} {
			q := week(f.a)
			q.Before = &c.cur
			got, gerr := s.GMMatches(t.Context(), q)
			if gerr != nil || !slices.Equal(got, c.want) {
				t.Errorf("%s：得 %+v %v，要 %+v", name, got, gerr, c.want)
			}
		}
		q := week(f.b)
		q.Before = &store.GMCursor{EndedAtMS: 1 << 52, MatchID: "ffffffff-ffff-ffff-ffff-ffffffffffff"}
		got, err := s.GMMatches(t.Context(), q)
		if err != nil || !slices.Equal(got, []store.GMSeat{seatOf(f.first, f.b)}) {
			t.Errorf("換一位玩家帶同一個游標，只看得到他自己的局：%+v %v", got, err)
		}
	})
	t.Run("明細：只回這個座位的結算與退款，依序號；上限照 MaxRows", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		d, err := s.GMMatch(t.Context(), store.GMDetailQuery{MatchID: f.first.ID, PlayerID: f.a, SinceDay: "2026-09-17", MaxRows: 10})
		if err != nil {
			t.Fatal(err)
		}
		start := f.first.StartedAt.UnixMilli()
		if d.GMSeat != seatOf(f.first, f.a) ||
			!slices.Equal(d.Settlements, []store.GMSettlement{
				{Seq: 0, AtMS: start + 1000, Bet: 100, Payout: 0, Target: "memory-card", Build: "v1"},
				{Seq: 1, AtMS: start + 2000, Bet: 200, Payout: 450, Target: "gpu-boss", Build: "v1"},
			}) ||
			!slices.Equal(d.Refunds, []store.GMRefund{{Seq: 2, AtMS: start + 3000, Amount: 100, Build: "v1"}}) {
			t.Errorf("明細：%+v", d)
		}
		cut, err := s.GMMatch(t.Context(), store.GMDetailQuery{MatchID: f.first.ID, PlayerID: f.a, SinceDay: "2026-09-17", MaxRows: 1})
		if err != nil || len(cut.Settlements) != 1 || cut.Settlements[0].Seq != 0 || len(cut.Refunds) != 1 {
			t.Errorf("MaxRows 1：結算與退款各最多 1 筆：%+v %v", cut, err)
		}
		quiet, err := s.GMMatch(t.Context(), store.GMDetailQuery{MatchID: f.second.ID, PlayerID: f.a, SinceDay: "2026-09-17", MaxRows: 10})
		if err != nil || len(quiet.Settlements) != 0 || len(quiet.Refunds) != 0 || quiet.GMSeat != seatOf(f.second, f.a) {
			t.Errorf("整局沒開火的座位：%+v %v", quiet, err)
		}
	})
	t.Run("明細：沒坐這一局、只有 bot 的局、早於 SinceDay、沒有這一局都是 ErrNotFound", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		for name, q := range map[string]store.GMDetailQuery{
			"同局的別人查不到我的座位，我也查不到別局": {MatchID: f.second.ID, PlayerID: f.b},
			"只有 bot 的局":   {MatchID: f.botsOnly.ID, PlayerID: f.a},
			"早於 SinceDay": {MatchID: f.past.ID, PlayerID: f.a, SinceDay: "2026-12-10"},
			"沒有這一局":       {MatchID: ids.UUID(), PlayerID: f.a},
		} {
			if q.SinceDay == "" {
				q.SinceDay = "2026-09-17"
			}
			q.MaxRows = 10
			if _, err := s.GMMatch(t.Context(), q); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s：要 ErrNotFound，得 %v", name, err)
			}
		}
		if d, err := s.GMMatch(t.Context(), store.GMDetailQuery{MatchID: f.past.ID, PlayerID: f.a, SinceDay: "2026-12-09", MaxRows: 10}); err != nil || d.MatchID != f.past.ID {
			t.Errorf("SinceDay 當天的局查得到：%+v %v", d, err)
		}
	})
	t.Run("演練玩家有真的玩家編號，照樣查得到；查詢不帶演練欄位", func(t *testing.T) {
		s := open(t)
		f := newGMFixture(t, s)
		got, err := s.GMMatches(t.Context(), week(f.d))
		if err != nil || !slices.Equal(got, []store.GMSeat{seatOf(f.drill, f.d)}) {
			t.Errorf("演練玩家：%+v %v", got, err)
		}
	})
	t.Run("玩家編號或局號不是 UUID 是錯誤，不當成查無資料", func(t *testing.T) {
		s := open(t)
		if _, err := s.GMMatches(t.Context(), store.GMPageQuery{PlayerID: "..", FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 50}); err == nil || errors.Is(err, store.ErrNotFound) {
			t.Errorf("清單：玩家編號 ..：%v", err)
		}
		if _, err := s.GMMatch(t.Context(), store.GMDetailQuery{MatchID: "..", PlayerID: ids.UUID(), SinceDay: "2026-09-17", MaxRows: 10}); err == nil || errors.Is(err, store.ErrNotFound) {
			t.Errorf("明細：局號 ..：%v", err)
		}
	})
}
