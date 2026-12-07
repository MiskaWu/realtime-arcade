package botai

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
)

func playingView(seat uint8, targets []view.Target) *view.View {
	return &view.View{Tick: 100, Phase: view.PhasePlaying, Seat: seat, Chips: 1000, Prices: [5]uint32{10000, 10000, 10000, 10000, 10000}, Targets: targets}
}

// bot 的角度一定在座位的合法範圍內，間隔 6–10 tick，押注 2，序號遞增。
func TestBotFiresLegally(t *testing.T) {
	t.Parallel()
	for seat := range uint8(4) {
		b := New(seat, uint64(seat)+1, Default)
		lo, hi := view.AngleRange(seat)
		var last, lastSeq uint32
		fired := 0
		for tick := uint32(0); tick < 400; tick++ {
			v := playingView(seat, []view.Target{
				{ID: 1, Kind: 1, PathID: uint16(seat * 3), SpawnTick: tick - tick%200},
				{ID: 2, Kind: 2, PathID: uint16(seat*3 + 1), SpawnTick: tick - tick%150},
			})
			v.Tick = tick
			f, ok := b.Decide(v)
			if !ok {
				continue
			}
			if f.Angle < lo || f.Angle > hi || f.Bet != 2 || f.ClientSeq != lastSeq+1 {
				t.Fatalf("座位 %d tick %d：不合法的一發 %+v", seat, tick, f)
			}
			if fired > 0 && (tick-last < Default.MinGap || tick-last > Default.MaxGap+60) {
				t.Fatalf("座位 %d：間隔 %d", seat, tick-last)
			}
			last, lastSeq = tick, f.ClientSeq
			fired++
		}
		if fired < 20 {
			t.Fatalf("座位 %d 400 tick 只開了 %d 發", seat, fired)
		}
	}
}

// 非遊戲階段、冷卻中、籌碼不足、沒有目標時不開火。
func TestBotHoldsFire(t *testing.T) {
	t.Parallel()
	target := []view.Target{{ID: 1, Kind: 1, PathID: 0, SpawnTick: 60}}
	cases := map[string]func(v *view.View){
		"倒數中":  func(v *view.View) { v.Phase = view.PhaseCountdown },
		"冷卻中":  func(v *view.View) { v.NextFireTick = v.Tick + 1 },
		"籌碼不足": func(v *view.View) { v.Chips = 1 },
		"沒有目標": func(v *view.View) { v.Targets = nil },
	}
	for name, mut := range cases {
		b := New(0, 1, Default)
		b.nextFire = 0
		v := playingView(0, target)
		mut(v)
		if _, ok := b.Decide(v); ok {
			t.Errorf("%s 時不應開火", name)
		}
	}
}

// 快照的 last_client_seq 會落後於還在路上的開火；SetSeq 只能往上調，否則會重用序號被判 STALE_SEQ。
func TestSetSeqNeverRewinds(t *testing.T) {
	b := New(0, 1, Config{MinGap: 0, MaxGap: 0, Bet: 1})
	b.SetSeq(10)
	b.SetSeq(7)
	if b.seq != 10 {
		t.Fatalf("SetSeq(7) 把序號倒退成 %d", b.seq)
	}
}
