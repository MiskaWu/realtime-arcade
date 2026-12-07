package replay

import (
	"crypto/sha256"
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// recordGame 以固定輸入跑一局並回傳紀錄。
func recordGame(t *testing.T) *pb.ReplayLog {
	t.Helper()
	seed := sha256.Sum256([]byte("replay-test"))
	isBot := [rules.Seats]bool{false, true, false, true}
	s := sim.New(seed, isBot)
	if _, err := s.Begin(); err != nil {
		t.Fatal(err)
	}
	rec := NewRecorder("m-1", seed, isBot, "test")
	rec.After(s)
	var seq [rules.Seats]uint32
	for !s.Done() {
		var in []sim.FireInput
		if s.Tick%5 == 0 {
			for seat := range uint8(rules.Seats) {
				seq[seat]++
				lo := rules.AngleRange[seat][0]
				in = append(in, sim.FireInput{Seat: seat, ClientSeq: seq[seat], Angle: lo + (s.Tick*7)%1800, Bet: 2})
			}
			// 一筆會被拒的舊序號，也要進紀錄（拒絕會推進 last_client_seq）。
			in = append(in, sim.FireInput{Seat: 0, ClientSeq: 0, Angle: 9999, Bet: 3})
		}
		tick := s.Tick
		if _, err := s.Step(in); err != nil {
			t.Fatal(err)
		}
		rec.Inputs(tick, in)
		rec.After(s)
	}
	return rec.Finish(s)
}

func TestReplayRoundTrip(t *testing.T) {
	t.Parallel()
	log := recordGame(t)
	if got := len(log.GetCheckpoints()); got != rules.RoundTicks/CheckpointInterval+1 {
		t.Fatalf("檢查點數 = %d", got)
	}
	b, err := proto.Marshal(log)
	if err != nil {
		t.Fatal(err)
	}
	var back pb.ReplayLog
	if err := proto.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if err := Verify(&back); err != nil {
		t.Fatalf("原樣重跑應一致：%v", err)
	}
}

func TestReplayDetectsTampering(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		tamper func(*pb.ReplayLog)
		want   error
		tick   uint32
	}{
		{name: "改一發角度", tamper: func(l *pb.ReplayLog) { l.Inputs[50].Fires[1].Angle++ }, want: ErrMismatch},
		{name: "改檢查點", tamper: func(l *pb.ReplayLog) { l.Checkpoints[30].StateHash ^= 1 }, want: ErrMismatch, tick: 600},
		{name: "改最終雜湊", tamper: func(l *pb.ReplayLog) { l.FinalStateHash ^= 1 }, want: ErrMismatch, tick: rules.RoundTicks},
		{name: "規則版本不同", tamper: func(l *pb.ReplayLog) { l.Header.RulesVersion++ }, want: ErrRulesVersion},
		{name: "種子與承諾不符", tamper: func(l *pb.ReplayLog) { l.Header.Seed[0] ^= 1 }, want: ErrCommit},
		{name: "輸入 tick 倒退", tamper: func(l *pb.ReplayLog) { l.Inputs[10].Tick = l.Inputs[9].Tick }, want: ErrHeader},
		{name: "座位越界", tamper: func(l *pb.ReplayLog) { l.Inputs[3].Fires[0].Seat = 7 }, want: ErrHeader},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			log := recordGame(t)
			tt.tamper(log)
			err := Verify(log)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			var me *MismatchError
			if tt.tick != 0 && (!errors.As(err, &me) || me.Tick != tt.tick) {
				t.Fatalf("第一個不符的 tick 應為 %d，得到 %v", tt.tick, err)
			}
		})
	}
}
