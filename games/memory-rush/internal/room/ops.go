package room

import (
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// flight 是一顆飛行中子彈的結算鍵與押注（命中事件只帶子彈 id）。
type flight struct {
	seat uint8
	seq  uint32
	bet  uint64
}

// opsCollector 在對局中組出營運統計的紀錄（opsrec）：遊戲側從命中與到期事件組出，帳本側照抄 sim 籌碼帳的分錄。
// 只在房間 actor 裡用；一局一份，跟著局終結果交出去。
type opsCollector struct {
	startMS int64
	build   string
	bullets map[uint32]flight     // 子彈 id → 結算鍵與押注（命中或到期時刪除）
	kinds   map[uint32]rules.Kind // 目標 id → 種類（命中事件只帶目標 id）
	recs    opsrec.Records
}

func newOpsCollector(build string) opsCollector {
	return opsCollector{build: build, bullets: make(map[uint32]flight, 256), kinds: make(map[uint32]rules.Kind, 256)}
}

func (c *opsCollector) begin(start time.Time) { c.startMS = start.UnixMilli() }

// at 是 tick 的時刻：開局時刻 + tick × tick 長度。
func (c *opsCollector) at(tick uint32) int64 { return c.startMS + int64(tick)*opsrec.TickMS }

// event 處理一個事件；命中時回傳押注（給 RTP 指標用），其他事件回 0。
func (c *opsCollector) event(e *sim.Event, tick uint32) uint64 {
	switch e.Type {
	case sim.EvSpawned:
		c.kinds[e.TargetID] = e.Kind
	case sim.EvBulletFired:
		c.bullets[e.BulletID] = flight{seat: e.Seat, seq: e.ClientSeq, bet: uint64(e.Bet)}
	case sim.EvHit:
		f := c.bullets[e.BulletID]
		delete(c.bullets, e.BulletID)
		c.recs.Settlements = append(c.recs.Settlements, opsrec.Settlement{
			Seat: f.seat, ClientSeq: f.seq, AtMS: c.at(tick), Bet: f.bet, Payout: e.Payout,
			Target: opsrec.BetType(c.kinds[e.TargetID]), Build: c.build,
		})
		return f.bet
	case sim.EvBulletExpired:
		f := c.bullets[e.BulletID]
		delete(c.bullets, e.BulletID)
		c.recs.Refunds = append(c.recs.Refunds, opsrec.Refund{Seat: f.seat, ClientSeq: f.seq, AtMS: c.at(tick), Amount: f.bet, Build: c.build})
	case sim.EvMarketNews, sim.EvPhaseChanged:
	}
	return 0
}

// entryKinds 把 sim 籌碼帳的分錄種類對到落庫的分錄種類。索引 = ledger.PostingKind。
var entryKinds = [...]opsrec.EntryKind{
	ledger.PostWager:  opsrec.EntryWager,
	ledger.PostPayout: opsrec.EntryPayout,
	ledger.PostLose:   opsrec.EntryLose,
	ledger.PostRefund: opsrec.EntryRefund,
}

// postings 照抄這一步的籌碼帳分錄。
func (c *opsCollector) postings(ps []ledger.Posting, tick uint32) {
	for _, p := range ps {
		c.recs.Ledger = append(c.recs.Ledger, opsrec.LedgerEntry{
			Seat: p.Seat, ClientSeq: p.ClientSeq, AtMS: c.at(tick), Kind: entryKinds[p.Kind], Amount: p.Amount, Build: c.build,
		})
	}
}
