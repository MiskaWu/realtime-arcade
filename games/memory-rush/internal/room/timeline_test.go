package room

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// busy 讓 actor 卡住 d：送一個雜湊查詢，回覆通道不帶緩衝、d 之後才收。期間到期的喚醒沒人讀走。
func busy(r *Room, d time.Duration) {
	reply := make(chan hashResp)
	r.ctrl <- hashReq{tick: 0, reply: reply}
	time.Sleep(d) // synctest 假時鐘
	<-reply
}

func newTimelineRoom(t *testing.T, humans int, reg *prometheus.Registry) *Room {
	t.Helper()
	var seats [rules.Seats]Seat
	for i := range seats {
		seats[i] = Seat{Name: "bot", IsBot: i >= humans}
	}
	return New(Config{
		ID: "r1", MatchID: "m1", Seats: seats, Clock: clock.Real{}, Persister: &countingPersister{},
		HelloWait: 5 * time.Second,
		Metrics:   NewMetrics(reg),
		Logger:    slog.New(slog.DiscardHandler),
	})
}

// published 讀出最近送出的 tick 與它的送出時刻；還沒開局時 ok 為 false。
func published(r *Room) (tick uint32, at time.Time, ok bool) {
	tc := r.clockAt.Load()
	if tc.startNs == 0 {
		return 0, time.Time{}, false
	}
	return tc.tick, time.Unix(0, tc.startNs), true
}

// 房間只有一條時間軸（netcode §2）：開局後 tick n 排在開局時刻 + n×50 ms，房間依這條排程設定下一次喚醒。
// 2026-12-05 審查：原本由固定節拍的 ticker 喚醒，起算點卻取「開局那次醒來的時刻」。開局那次晚了 25–50 ms 時，
// 之後每個 tick 都要等下一次喚醒才到期，整局固定晚一截，延遲指標（README 的 tick 抖動 p99）被墊高。
func TestRoomTicksStayOnScheduleAfterLateStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := prometheus.NewRegistry()
		r := newTimelineRoom(t, 0, reg)
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now() // synctest 假時鐘
		go r.Run(ctx)

		// 四個座位都是 bot，房間一開始就倒數 3 秒；倒數結束前 10 ms 讓 actor 卡 40 ms，開局晚 30 ms。
		countdown := time.Duration(rules.CountdownTicks) * TickInterval
		time.Sleep(countdown - 10*time.Millisecond) // synctest 假時鐘
		busy(r, 40*time.Millisecond)
		synctest.Wait()
		tick, t0, ok := published(r)
		if !ok || tick != 0 || t0.Sub(start) != countdown+30*time.Millisecond {
			t.Fatalf("actor 一空下來就開局（tick 0 於 %v），實際 ok=%v、tick %d、於 %v",
				countdown+30*time.Millisecond, ok, tick, t0.Sub(start))
		}

		time.Sleep(time.Until(t0.Add(20 * TickInterval))) // synctest 假時鐘
		synctest.Wait()
		if tick, at, _ := published(r); tick != 20 || !at.Equal(t0.Add(20*TickInterval)) {
			t.Errorf("開局後 1 秒應剛好跑完 tick 20，實際 tick %d、送出於開局後 %v", tick, at.Sub(t0))
		}
		if n, sum := histogram(t, reg, "mr_tick_lateness_seconds"); n != 20 || sum != 0 {
			t.Errorf("20 個 tick 都應準時（延遲 0），實際 %d 筆、總和 %v 秒", n, sum)
		}
		cancel()
		<-r.Done()
	})
}

// 開局前的兩段等待（等真人 5 秒、倒數 3 秒）也照牆上時間的截止時刻，不數喚醒次數（lessons L-012）。
// 2026-12-05 審查：進行中的階段已改成依牆上時間，這兩段還在數喚醒；房間忙、喚醒被丟掉時，等待就被拉長。
func TestRoomPhaseDeadlinesFollowWallClock(t *testing.T) {
	t.Run("倒數：中途卡住 1 秒，仍在 3 秒整開局", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newTimelineRoom(t, 0, prometheus.NewRegistry())
			ctx, cancel := context.WithCancel(t.Context())
			start := time.Now() // synctest 假時鐘
			go r.Run(ctx)
			time.Sleep(time.Second) // synctest 假時鐘
			busy(r, time.Second)
			countdown := time.Duration(rules.CountdownTicks) * TickInterval
			time.Sleep(time.Until(start.Add(countdown))) // synctest 假時鐘
			synctest.Wait()
			if tick, at, ok := published(r); !ok || tick != 0 || !at.Equal(start.Add(countdown)) {
				t.Errorf("倒數 %v 整應開局（送出 tick 0），實際 ok=%v、tick %d、於 %v", countdown, ok, tick, at.Sub(start))
			}
			cancel()
			<-r.Done()
		})
	})
	t.Run("等真人：中途卡住 3 秒，仍在 5 秒整關房", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newTimelineRoom(t, 1, prometheus.NewRegistry())
			start := time.Now() // synctest 假時鐘
			go r.Run(t.Context())
			time.Sleep(time.Second) // synctest 假時鐘
			busy(r, 3*time.Second)
			select {
			case <-r.Done():
			case <-time.After(10 * time.Second): // synctest 假時鐘
				t.Fatal("沒有真人連上的房間應在 HelloWait 到期時關閉")
			}
			if got := time.Since(start); got != 5*time.Second { // synctest 假時鐘
				t.Errorf("應在 5 秒整關房，實際 %v", got)
			}
		})
	})
}

// 進入倒數失敗（狀態已壞）時直接關房，和開局失敗相同。留在 WAITING 的話，下一次喚醒一直是已過的截止時刻，
// 房間會不停空轉（2026-12-05 第二輪審查）。正常流程走不到，這裡故意弄壞狀態。
func TestRoomClosesWhenCountdownCannotStart(t *testing.T) {
	r := newTimelineRoom(t, 1, prometheus.NewRegistry())
	now := clock.Real{}.Now()
	r.waitUntil, r.humanSeen = now, true
	r.state.Tick = 1 // 開局前 tick 必須是 0，SetPrePhase 因此失敗
	r.onTick(t.Context(), now)
	if !r.closed {
		t.Fatal("進入倒數失敗時應關房")
	}
}
