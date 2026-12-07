package room

import (
	"testing"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// 用戶端送來的任意位元組：解碼與轉成模擬輸入都不會 panic；開火的欄位原樣進模擬（不截斷，驗證只在 sim）；
// 交給 Step 時不是被接受就是被拒絕（verification.md §L1、protocol.md §5）。
func FuzzDecodeClientMessage(f *testing.F) {
	for _, m := range []*pb.ClientMessage{
		{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{ClientSeq: 1, Angle: 3000, Bet: 2}}},
		{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{ClientSeq: 1, Angle: 3000 + 1<<16, Bet: 2 + 1<<8}}},
		{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{ClientTimeMs: 12345}}},
		{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, RoomToken: "x"}}},
	} {
		b, err := proto.Marshal(m)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte{})
	f.Add([]byte{0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		if _, ok := decodeClient(websocket.MessageText, b); ok {
			t.Fatal("文字訊息一律不合法")
		}
		m, ok := decodeClient(websocket.MessageBinary, b)
		if !ok || m.GetFire() == nil {
			return
		}
		fire := m.GetFire()
		in := fireInput(0, fire)
		if in.Seat != 0 || in.Angle != fire.GetAngle() || in.Bet != fire.GetBet() || in.ClientSeq != fire.GetClientSeq() {
			t.Fatalf("轉換改了數值：%+v ← %v", in, fire)
		}
		s := sim.New(prf.Seed{9}, [rules.Seats]bool{})
		if _, err := s.Begin(); err != nil {
			t.Fatal(err)
		}
		res, err := s.Step([]sim.FireInput{in})
		if err != nil {
			t.Fatal(err)
		}
		fired := 0
		for _, e := range res.Events {
			if e.Type == sim.EvBulletFired {
				fired++
			}
		}
		if fired+len(res.Rejects) != 1 {
			t.Fatalf("一則開火應恰好被接受或被拒絕一次：fired=%d rejects=%d", fired, len(res.Rejects))
		}
	})
}
