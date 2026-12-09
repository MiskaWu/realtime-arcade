package room

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// capturePersister 記下房間交出的局終結果。
type capturePersister struct{ out *Outcome }

func (p *capturePersister) Enqueue(o *Outcome) bool                     { p.out = o; return true }
func (p *capturePersister) SaveNow(_ context.Context, o *Outcome) error { p.out = o; return nil }

type opsKey struct {
	seat uint8
	seq  uint32
}

// 局終結果帶著營運統計的三種紀錄（docs/acceptance/m-arcadeops-stats.md T9）：
// 遊戲側（結算、退款）由房間從事件組出，帳本側（分錄）來自 sim 的籌碼帳；兩側各自都要對得上座位總帳，彼此也要對得上。
func TestOutcomeCarriesOpsRecords(t *testing.T) {
	p := &capturePersister{}
	var seats [rules.Seats]Seat
	for i := range seats {
		seats[i] = Seat{Name: "bot", IsBot: true}
	}
	r := New(Config{
		ID: "r1", MatchID: "m1", Seats: seats, BotSeed: 7, Clock: clock.Real{}, Persister: p,
		Metrics: NewMetrics(prometheus.NewRegistry()), Logger: slog.New(slog.DiscardHandler), ServerBuild: "b-test",
	})
	start := time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)
	r.begin(t.Context(), start)
	for !r.closed {
		r.step(t.Context(), start)
	}
	o := p.out
	if o == nil {
		t.Fatal("房間沒有交出局終結果")
	}
	ops := o.Ops
	if len(ops.Settlements) == 0 || len(ops.Refunds) == 0 {
		t.Fatalf("這個種子的整局應有結算也有退款：結算 %d、退款 %d", len(ops.Settlements), len(ops.Refunds))
	}

	startMS, endMS := start.UnixMilli(), start.UnixMilli()+int64(rules.RoundTicks)*opsrec.TickMS
	checkAt := func(what string, at int64, build string) {
		t.Helper()
		if at < startMS || at > endMS || (at-startMS)%opsrec.TickMS != 0 {
			t.Errorf("%s 的時刻 %d 應落在開局到局終之間、對齊 tick", what, at)
		}
		if build != "b-test" {
			t.Errorf("%s 的部署版本應是 b-test，實際 %q", what, build)
		}
	}

	// 帳本側：每把押注恰一筆押注分錄，加上恰一筆結果分錄（派彩、輸、退款三選一）。
	var wager, refund, payout [rules.Seats]uint64
	wagerOf := map[opsKey]uint64{}
	result := map[opsKey]opsrec.LedgerEntry{}
	for _, e := range ops.Ledger {
		checkAt("分錄", e.AtMS, e.Build)
		k := opsKey{e.Seat, e.ClientSeq}
		switch e.Kind {
		case opsrec.EntryWager:
			if _, dup := wagerOf[k]; dup {
				t.Errorf("同一把押注有兩筆押注分錄：%+v", k)
			}
			wagerOf[k] = e.Amount
			wager[e.Seat] += e.Amount
		case opsrec.EntryPayout, opsrec.EntryLose, opsrec.EntryRefund:
			if prev, dup := result[k]; dup {
				t.Errorf("同一把押注有兩筆結果分錄：%+v 與 %+v", prev, e)
			}
			result[k] = e
			switch e.Kind {
			case opsrec.EntryPayout:
				payout[e.Seat] += e.Amount
			case opsrec.EntryRefund:
				refund[e.Seat] += e.Amount
			case opsrec.EntryWager, opsrec.EntryLose: // 押注在外層處理；輸沒有金額
			}
		default:
			t.Errorf("不認得的分錄種類：%+v", e)
		}
	}
	for s := range rules.Seats {
		if got, want := wager[s]-refund[s], o.Results[s].Wagered; got != want {
			t.Errorf("座位 %d：押注分錄減退款分錄 = %d，座位總帳的押注 = %d", s, got, want)
		}
		if got, want := payout[s], o.Results[s].PaidOut; got != want {
			t.Errorf("座位 %d：派彩分錄 = %d，座位總帳的派彩 = %d", s, got, want)
		}
	}
	if len(result) != len(wagerOf) {
		t.Errorf("局終時每把押注都要有結果：押注 %d 把、結果 %d 筆", len(wagerOf), len(result))
	}

	// 遊戲側：每筆結算與退款都對到一把押注、金額相同，結果分錄的種類與時刻也一致。
	seen := map[opsKey]bool{}
	for _, s := range ops.Settlements {
		checkAt("結算", s.AtMS, s.Build)
		k := opsKey{s.Seat, s.ClientSeq}
		if seen[k] {
			t.Errorf("同一把押注有兩筆遊戲側紀錄：%+v", k)
		}
		seen[k] = true
		if wagerOf[k] != s.Bet || s.Bet == 0 {
			t.Errorf("結算 %+v 的押注應等於押注分錄 %d", s, wagerOf[k])
		}
		if s.Target == "" {
			t.Errorf("結算 %+v 缺下注種類", s)
		}
		e := result[k]
		wantKind := opsrec.EntryLose
		if s.Payout > 0 {
			wantKind = opsrec.EntryPayout
		}
		if e.Kind != wantKind || (wantKind == opsrec.EntryPayout && e.Amount != s.Payout) || e.AtMS != s.AtMS {
			t.Errorf("結算 %+v 對應的結果分錄不符：%+v", s, e)
		}
	}
	for _, rf := range ops.Refunds {
		checkAt("退款", rf.AtMS, rf.Build)
		k := opsKey{rf.Seat, rf.ClientSeq}
		if seen[k] {
			t.Errorf("同一把押注有兩筆遊戲側紀錄：%+v", k)
		}
		seen[k] = true
		if e := result[k]; e.Kind != opsrec.EntryRefund || e.Amount != rf.Amount || wagerOf[k] != rf.Amount || e.AtMS != rf.AtMS {
			t.Errorf("退款 %+v 對應的分錄不符：結果 %+v、押注 %d", rf, e, wagerOf[k])
		}
	}
	if len(seen) != len(wagerOf) {
		t.Errorf("遊戲側紀錄應涵蓋每把押注：押注 %d 把、遊戲側 %d 筆", len(wagerOf), len(seen))
	}
}
