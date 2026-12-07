package sim

import (
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// cloneForTest 深複製可變狀態；行情曲線唯讀，共用指標即可。
func (s *State) cloneForTest() *State {
	c := *s
	c.Targets = slices.Clone(s.Targets)
	c.Bullets = slices.Clone(s.Bullets)
	c.events, c.rejects, c.tmotion = nil, nil, nil
	return &c
}

// rejectHeavyInputs 每座位每 tick 產生 0–3 發、序號嚴格遞增（同座位不重號），其中約一半不合法：
// 押注錯、角度錯、超過一圈、冷卻內連發，或重送已處理過的序號（STALE_SEQ，用已處理的最大值，不會跟本 tick 的新號撞）。
func rejectHeavyInputs(r *rng, s *State, seq *[rules.Seats]uint32, buf []FireInput) []FireInput {
	buf = buf[:0]
	for seat := range uint8(rules.Seats) {
		stale := false // 每座位每 tick 最多重送一次，免得兩發撞成同一號
		for range r.n(4) {
			ar := rules.AngleRange[seat]
			in := FireInput{Seat: seat, Bet: [3]uint32{1, 2, 5}[r.n(3)], Angle: ar[0] + uint32(r.n(uint64(ar[1]-ar[0]+1)))}
			seq[seat]++
			in.ClientSeq = seq[seat]
			switch r.n(10) {
			case 0:
				in.Bet = 3
			case 1:
				in.Angle = (ar[1] + 1 + uint32(r.n(100))) % rules.AngleUnits
			case 2:
				in.Angle = rules.AngleUnits + uint32(r.n(1000))
			case 3:
				if last := s.Players[seat].LastClientSeq; last > 0 && !stale {
					stale = true
					seq[seat]--
					in.ClientSeq = last
				}
			}
			buf = append(buf, in)
		}
	}
	return buf
}

// netcode §7：雜湊只涵蓋每個用戶端都能從公開訊息推導的狀態。FireRejected 只送給開火者本人，
// 所以「有沒有被拒的開火」不能在雜湊上留下任何痕跡，否則其他人的鏡像一定去同步（lessons L-004）。
// 做法：每個 tick 複製一份狀態，原本那份吃全部輸入，複本只吃會被接受的輸入，兩邊雜湊必須相同。
func TestRejectedInputsLeaveNoPublicTrace(t *testing.T) {
	t.Parallel()
	for _, id := range fixedSeeds(4) {
		r := rng(id)
		s := newPlaying(t, seedFor(id))
		var seq [rules.Seats]uint32
		buf := make([]FireInput, 0, 16)
		rejected := 0
		for !s.Done() {
			in := rejectHeavyInputs(&r, s, &seq, buf)
			twin := s.cloneForTest()
			res, err := s.Step(in) // Step 會把 in 依 (seat, client_seq) 排序
			if err != nil {
				t.Fatalf("種子 %d tick %d：%v", id, s.Tick, err)
			}
			rejected += len(res.Rejects)
			kept, ok := withoutRejected(in, res.Rejects)
			if !ok {
				t.Fatalf("種子 %d tick %d：產生器不該產生重號", id, s.Tick)
			}
			if _, err := twin.Step(kept); err != nil {
				t.Fatalf("種子 %d tick %d（複本）：%v", id, twin.Tick, err)
			}
			if s.Hash() != twin.Hash() {
				t.Fatalf("種子 %d tick %d：被拒的 %d 發開火改變了公開雜湊（%016x ≠ %016x）", id, s.Tick, len(res.Rejects), s.Hash(), twin.Hash())
			}
		}
		if rejected < 100 {
			t.Fatalf("種子 %d：整局只拒絕 %d 發，測試沒有涵蓋到被拒的情況", id, rejected)
		}
	}
}

// withoutRejected 回傳拿掉被拒輸入後的清單；同一 (座位, 序號) 出現不只一次時分不出是哪一發，回傳 false。
func withoutRejected(in []FireInput, rejects []Reject) ([]FireInput, bool) {
	count := map[[2]uint32]int{}
	for _, f := range in {
		count[[2]uint32{uint32(f.Seat), f.ClientSeq}]++
	}
	bad := map[[2]uint32]bool{}
	for _, rj := range rejects {
		k := [2]uint32{uint32(rj.Seat), rj.ClientSeq}
		if count[k] > 1 {
			return nil, false
		}
		bad[k] = true
	}
	return slices.DeleteFunc(slices.Clone(in), func(f FireInput) bool { return bad[[2]uint32{uint32(f.Seat), f.ClientSeq}] }), true
}
