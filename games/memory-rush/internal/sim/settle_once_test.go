package sim

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// settleKey 是一局內的結算鍵（座位、client_seq）；加上場次就是營運統計的結算鍵（game-rules §15）。
type settleKey struct {
	seat uint8
	seq  uint32
}

// lossyNet 把用戶端每 tick 送出的開火，照一條不可靠的網路送達伺服器：
// 延後 0–3 tick（跨 tick 亂序：較大的序號可能先到）、15% 多送一份（重送），
// 每個座位每 tick 0.3% 機率「重連」，把過去 20 tick 送過的開火全部再送一次（用戶端重連後沒照 netcode §6 對齊序號就重送）。
// 每一份副本都和原件逐欄相同。送達 tick 超過局終的直接丟掉（局已經結束）。
type lossyNet struct {
	r       rng
	arrive  [rules.RoundTicks][]FireInput // 依送達 tick 排好的輸入，同一 tick 內照送達先後
	sent    [rules.Seats][]sentFire       // 每座位送過的開火，重連重送用
	resends int                           // 重連重送的次數
}

type sentFire struct {
	tick uint32
	in   FireInput
}

func (n *lossyNet) deliver(at uint32, in FireInput) {
	if at < rules.RoundTicks {
		n.arrive[at] = append(n.arrive[at], in)
	}
}

// send 是用戶端在 tick t 送出的一批開火。
func (n *lossyNet) send(t uint32, ins []FireInput) {
	for _, in := range ins {
		n.deliver(t+uint32(n.r.n(4)), in)
		if n.r.n(1000) < 150 {
			n.deliver(t+uint32(n.r.n(6)), in)
		}
		n.sent[in.Seat] = append(n.sent[in.Seat], sentFire{t, in})
	}
	for seat := range uint8(rules.Seats) {
		if n.r.n(1000) >= 3 {
			continue
		}
		n.resends++
		at := t + 1 + uint32(n.r.n(3))
		for _, f := range n.sent[seat] {
			if f.tick+20 >= t {
				n.deliver(at, f.in)
			}
		}
	}
}

// firstCopies 是同一條送達順序裡，每份開火只留最早送到的那一份（其餘副本拿掉、原件的相對順序不變）。
func (n *lossyNet) firstCopies() [rules.RoundTicks][]FireInput {
	var out [rules.RoundTicks][]FireInput
	seen := map[FireInput]bool{}
	for t := range n.arrive {
		for _, in := range n.arrive[t] {
			if !seen[in] {
				seen[in] = true
				out[t] = append(out[t], in)
			}
		}
	}
	return out
}

// countLate 數出亂序送達的開火：同座位較大的序號已經先到了。
func (n *lossyNet) countLate() int {
	var maxSeen [rules.Seats]uint32
	late := 0
	for t := range n.arrive {
		for _, in := range n.arrive[t] {
			if in.ClientSeq < maxSeen[in.Seat] {
				late++
			}
			maxSeen[in.Seat] = max(maxSeen[in.Seat], in.ClientSeq)
		}
	}
	return late
}

// settleTally 是一局裡每個結算鍵的押注、結清（輸、派彩、退款）與開火事件數。
type settleTally struct {
	wager, settle, fired map[settleKey]int
	staleRejects         int
	kills                int
}

func newSettleTally() *settleTally {
	return &settleTally{wager: map[settleKey]int{}, settle: map[settleKey]int{}, fired: map[settleKey]int{}}
}

func (c *settleTally) add(res StepResult) {
	for _, p := range res.Postings {
		k := settleKey{p.Seat, p.ClientSeq}
		switch p.Kind {
		case ledger.PostWager:
			c.wager[k]++
		case ledger.PostPayout, ledger.PostLose, ledger.PostRefund:
			c.settle[k]++
		}
	}
	for _, e := range res.Events {
		switch {
		case e.Type == EvBulletFired:
			c.fired[settleKey{e.Seat, e.ClientSeq}]++
		case e.Type == EvHit && e.Killed:
			c.kills++
		}
	}
	for _, r := range res.Rejects {
		if r.Reason == rules.RejectStaleSeq {
			c.staleRejects++
		}
	}
}

// playArrivals 照送達表跑完整局，每 tick 交出狀態雜湊與這一步的結果。
func playArrivals(tb testing.TB, id uint64, arrive *[rules.RoundTicks][]FireInput, onTick func(hash uint64, res StepResult)) *State {
	tb.Helper()
	s := newPlaying(tb, seedFor(id))
	buf := make([]FireInput, 0, 64)
	for !s.Done() {
		buf = append(buf[:0], arrive[s.Tick]...) // Step 會就地排序，送達表本身不動
		res, err := s.Step(buf)
		if err != nil {
			tb.Fatalf("種子 %d：Step(t=%d): %v", id, s.Tick, err)
		}
		if err := s.Ledger.Check(); err != nil {
			tb.Fatalf("種子 %d tick %d：%v", id, s.Tick, err)
		}
		onTick(s.Hash(), res)
	}
	return s
}

// checkSettleOnce 是憲法第 3 條「每局只結算一次」在一個種子上的斷言（game-rules §4 第 1 步、§10 定理 1）：
//  1. 同一（座位、client_seq）最多一筆押注、最多一個開火事件；有押注的恰好一筆結清（輸、派彩或退款），沒押注的沒有結清。
//  2. 重送不影響任何結果：每 tick 的狀態雜湊，和只收到每份開火第一份的同一局完全相同。
//  3. 每一份多送的副本都被判為過期序號（STALE_SEQ）拒絕，恰好多出那麼多筆，不多不少。
//  4. 局終保管歸零、帳本守恆（每 tick 都查）。
func checkSettleOnce(t *testing.T, id uint64) {
	t.Helper()
	g := newInputGen(id, 400, 50)
	net := &lossyNet{r: rng(id ^ 0x5e771e0)}
	buf := make([]FireInput, 0, 16)
	for tick := range uint32(rules.RoundTicks) {
		net.send(tick, g.gen(buf))
	}

	ref := net.firstCopies()
	extra := 0 // 實際送到、但不是第一份的副本數
	for tick := range net.arrive {
		extra += len(net.arrive[tick]) - len(ref[tick])
	}
	var refHashes []uint64
	refTally := newSettleTally()
	playArrivals(t, id, &ref, func(h uint64, res StepResult) {
		refHashes = append(refHashes, h)
		refTally.add(res)
	})

	got := newSettleTally()
	i := 0
	s := playArrivals(t, id, &net.arrive, func(h uint64, res StepResult) {
		if h != refHashes[i] {
			t.Fatalf("種子 %d tick %d：重送改變了結果，狀態雜湊 %x，只收第一份時是 %x", id, i, h, refHashes[i])
		}
		i++
		got.add(res)
	})

	for k, n := range got.wager {
		if n > 1 {
			t.Errorf("種子 %d：座位 %d 序號 %d 押注了 %d 次", id, k.seat, k.seq, n)
		}
		if got.settle[k] != n {
			t.Errorf("種子 %d：座位 %d 序號 %d 押注 %d 筆、結清 %d 筆，應相同", id, k.seat, k.seq, n, got.settle[k])
		}
	}
	for k, n := range got.settle {
		if got.wager[k] == 0 {
			t.Errorf("種子 %d：座位 %d 序號 %d 沒有押注卻結清了 %d 次", id, k.seat, k.seq, n)
		}
	}
	for k, n := range got.fired {
		if n != 1 || got.wager[k] != 1 {
			t.Errorf("種子 %d：座位 %d 序號 %d 開火事件 %d 個、押注 %d 筆，應各 1", id, k.seat, k.seq, n, got.wager[k])
		}
	}
	if d := got.staleRejects - refTally.staleRejects; d != extra {
		t.Errorf("種子 %d：多送了 %d 份，過期序號的拒絕只多了 %d 筆", id, extra, d)
	}
	if s.Ledger.Escrow != 0 || len(s.Bullets) != 0 {
		t.Errorf("種子 %d：局終仍有 escrow=%d bullets=%d", id, s.Ledger.Escrow, len(s.Bullets))
	}
	// 測試輸入要真的走到每一種情況，否則上面的斷言是空的。
	if extra == 0 || net.resends == 0 || net.countLate() == 0 || len(got.wager) == 0 || got.kills == 0 {
		t.Fatalf("種子 %d：情境沒走到（多送 %d、重連重送 %d、亂序 %d、押注 %d、擊殺 %d）",
			id, extra, net.resends, net.countLate(), len(got.wager), got.kills)
	}
}

// 憲法第 3 條：同一局的開火在重複、亂序、重送（含重連後重送）下，每一發只押注一次、只結清一次，結果與只收到第一份相同。
// 隨機種子由 FuzzSettleOnce 涵蓋。
func TestSettleOnceUnderDuplicateReorderAndRetry(t *testing.T) {
	t.Parallel()
	n := 100
	if testing.Short() {
		n = 10
	}
	for _, id := range fixedSeeds(n) {
		checkSettleOnce(t, id)
	}
}

// FuzzSettleOnce 用隨機種子跑同一組斷言（make fuzz）；失敗時 go test 會印出並保存那個種子。
func FuzzSettleOnce(f *testing.F) {
	for _, id := range fixedSeeds(3) {
		f.Add(id)
	}
	f.Fuzz(func(t *testing.T, id uint64) { checkSettleOnce(t, id) })
}
