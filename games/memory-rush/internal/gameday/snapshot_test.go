package gameday

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// snap 是只有自己座位（1）的快照；bullets 是 {子彈 id, 押注}。
func snap(chips, wagered, paid uint64, bullets ...[2]uint32) *pb.Snapshot {
	s := &pb.Snapshot{Players: []*pb.PlayerState{{Seat: 1, Chips: chips, Wagered: wagered, PaidOut: paid}}}
	for _, b := range bullets {
		s.Bullets = append(s.Bullets, &pb.BulletState{Id: b[0], Seat: 1, Bet: b[1]})
	}
	return s
}

func fired(id, bet uint32) *pb.Event {
	return &pb.Event{Kind: &pb.Event_BulletFired{BulletFired: &pb.BulletFired{BulletId: id, Seat: 1, Bet: bet}}}
}

func hit(id uint32, payout uint64) *pb.Event {
	return &pb.Event{Kind: &pb.Event_Hit{Hit: &pb.Hit{BulletId: id, Payout: payout}}}
}

func newTestMatch() *match {
	return &match{
		bot: &bot{spec: Bot{Name: "t"}}, seat: 1, bullets: map[uint32]uint64{}, attacks: map[uint32]int{},
		rec: &SeatRecord{Bot: "t", MatchID: "m"},
	}
}

// 快照的三種角色（netcode §2、§5）：開局的第一則要是開局的帳；同一條連線上的定期快照緊接在同一 tick 的 Frame 之後，
// 只照事件記帳的 bot 一定和它相同，有差就是對不上；只有重連後新連線的第一則可以改用伺服器的數字（補帳）。
func TestSnapshotRoles(t *testing.T) {
	cases := []struct {
		name                    string
		run                     func(m *match)
		snapRebases, gapRebases int
		diff                    uint64
		checks                  int
		chips, wagered, paidOut uint64
	}{
		{
			name: "開局的帳", run: func(m *match) { m.connected(); m.rebase(snap(1000, 0, 0)) },
			checks: 1, chips: 1000,
		},
		{
			name: "開局籌碼 1005：對不上，改用伺服器的數字", run: func(m *match) { m.connected(); m.rebase(snap(1005, 0, 0)) },
			snapRebases: 1, diff: 5, checks: 1, chips: 1005,
		},
		{
			name: "開局就有押注與子彈：對不上", run: func(m *match) { m.connected(); m.rebase(snap(998, 3, 0, [2]uint32{7, 2})) },
			snapRebases: 1, diff: 2 + 3 + 2, checks: 1, chips: 998, wagered: 3,
		},
		{
			name: "同一條連線的定期快照和事件記的帳相同", run: func(m *match) {
				m.connected()
				m.rebase(snap(1000, 0, 0))
				m.apply(fired(7, 2))
				m.rebase(snap(998, 0, 0, [2]uint32{7, 2}))
				m.apply(hit(7, 4))
				m.rebase(snap(1002, 2, 4))
			},
			checks: 3, chips: 1002, wagered: 2, paidOut: 4,
		},
		{
			name: "同一條連線的定期快照派彩少 1：對不上，改用伺服器的數字", run: func(m *match) {
				m.connected()
				m.rebase(snap(1000, 0, 0))
				m.apply(fired(7, 2))
				m.apply(hit(7, 4))
				m.rebase(snap(1001, 2, 3))
			},
			snapRebases: 1, diff: 2, checks: 2, chips: 1001, wagered: 2, paidOut: 3,
		},
		{
			name: "重連後第一則快照不同：補帳，不算對不上；之後的定期快照照常比", run: func(m *match) {
				m.connected()
				m.rebase(snap(1000, 0, 0))
				m.apply(fired(7, 2))
				m.connected() // 斷線期間 7 號命中
				m.rebase(snap(1002, 2, 4))
				m.rebase(snap(1002, 2, 4))
				m.rebase(snap(1003, 2, 4))
			},
			gapRebases: 1, snapRebases: 1, diff: 1, checks: 3, chips: 1003, wagered: 2, paidOut: 4,
		},
		{
			name: "重連後第一則快照沒有自己的座位：算對不上，下一則是定期快照、照常比", run: func(m *match) {
				m.connected()
				m.rebase(snap(1000, 0, 0))
				m.apply(fired(7, 2))
				m.connected()
				m.rebase(&pb.Snapshot{Tick: 40})
				m.rebase(snap(1003, 2, 4))
			},
			// 第二則：bot 998/0/0、在途 2，快照 1003/2/4、沒有子彈：5 + 2 + 4 + 2
			snapRebases: 2, diff: 13, checks: 3, chips: 1003, wagered: 2, paidOut: 4,
		},
		{
			name: "開局第一則沒有自己的座位：算對不上，下一則仍要是開局的帳", run: func(m *match) {
				m.connected()
				m.rebase(&pb.Snapshot{})
				m.rebase(snap(1001, 0, 0))
			},
			snapRebases: 2, diff: 1, checks: 2, chips: 1001,
		},
		{
			name: "重連後第一則快照相同：不算補帳", run: func(m *match) {
				m.connected()
				m.rebase(snap(1000, 0, 0))
				m.connected()
				m.rebase(snap(1000, 0, 0))
			},
			checks: 1, chips: 1000,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTestMatch()
			c.run(m)
			r := m.rec
			if r.SnapshotRebases != c.snapRebases || r.ReconnectRebases != c.gapRebases || r.SnapshotDiff != c.diff || r.SnapshotChecks != c.checks {
				t.Errorf("定期快照改用 %d（要 %d）、重連補帳 %d（要 %d）、差額 %d（要 %d）、比了 %d 則（要 %d）",
					r.SnapshotRebases, c.snapRebases, r.ReconnectRebases, c.gapRebases, r.SnapshotDiff, c.diff, r.SnapshotChecks, c.checks)
			}
			if m.chips != c.chips || m.wagered != c.wagered || m.paidOt != c.paidOut {
				t.Errorf("帳應改成伺服器的數字 %d/%d/%d，實際 %d/%d/%d", c.chips, c.wagered, c.paidOut, m.chips, m.wagered, m.paidOt)
			}
			if c.snapRebases > 0 && len(r.Examples) != c.snapRebases {
				t.Errorf("每一則對不上的快照要留一個例子：%+v", r.Examples)
			}
		})
	}
}

// 快照對不上的次數進結果檔：算對不上的列與差額，判定不通過；重連補帳只計數。
func TestReconcileCountsSnapshotMismatches(t *testing.T) {
	bad := rec(pA, m1, 1, 990, 30, 20)
	bad.SnapshotRebases, bad.SnapshotDiff, bad.SnapshotChecks = 1, 3, 40
	bad.Examples = []Mismatch{{Bot: bad.Bot, Key: "m/座位 1", What: "同一條連線的定期快照和 bot 的帳不同"}}
	gap := rec(pB, m1, 2, 1010, 10, 20)
	gap.ReconnectRebases, gap.SnapshotChecks = 2, 30
	r := &Result{Game: GameID}
	Reconcile(r, []SeatRecord{bad, gap}, []store.PlayerSeat{row(pA, m1, 1, 990, 30, 20), row(pB, m1, 2, 1010, 10, 20)})
	r.finish()
	if r.OK || r.Mismatched != 1 || r.DiffPoints != 3 || r.SnapshotRebases != 1 || r.GapRebases != 2 || r.SnapshotChecks != 70 || len(r.Examples) != 1 {
		t.Fatalf("快照對不上要算進對不上的列與差額：%+v", r)
	}
}
