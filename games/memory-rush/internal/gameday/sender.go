package gameday

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// sender 依序寫出上行訊息；網路不穩族群在每則之前隨機等一段時間（模擬上行延遲與抖動，順序不變）。
// 寫入失敗之後不再寫：連線多半已被伺服器關閉，結束原因以讀取端讀到的關線碼為準（lessons L-007）。
type sender struct {
	q    chan outMsg
	wg   sync.WaitGroup
	once sync.Once
}

type outMsg struct {
	b   []byte
	seq uint32 // 開火的序號；0 表示不量回覆時間
}

func newSender(ctx context.Context, ws *websocket.Conn, delayMs [2]int, seed uint64, clk clock.Clock, wrote func(seq uint32, at time.Time)) *sender {
	s := &sender{q: make(chan outMsg, 256)}
	rng := newRNG(seed, 0x5eed)
	s.wg.Go(func() {
		ok := true
		for m := range s.q {
			if !ok {
				continue
			}
			if lo, hi := delayMs[0], delayMs[1]; hi > 0 {
				if !sleep(ctx, clk, time.Duration(lo+rng.IntN(hi-lo+1))*time.Millisecond) {
					ok = false
					continue
				}
			}
			if err := ws.Write(ctx, websocket.MessageBinary, m.b); err != nil {
				ok = false
				continue
			}
			if m.seq != 0 {
				wrote(m.seq, clk.Now())
			}
		}
	})
	return s
}

// send 編碼並排進佇列；佇列滿（伺服器早就不收了）時丟掉，不擋住主迴圈。
func (s *sender) send(m *pb.ClientMessage, seq uint32) {
	b, err := proto.Marshal(m)
	if err != nil {
		return // 自己組的訊息不會編碼失敗
	}
	s.enqueue(outMsg{b: b, seq: seq})
}

// raw 送原始位元組（惡意輸入）。
func (s *sender) raw(b []byte) { s.enqueue(outMsg{b: b}) }

func (s *sender) enqueue(m outMsg) {
	select {
	case s.q <- m:
	default:
	}
}

// stop 關閉佇列並等送出協程結束；可以重複呼叫。
func (s *sender) stop() {
	s.once.Do(func() { close(s.q) })
	s.wg.Wait()
}
