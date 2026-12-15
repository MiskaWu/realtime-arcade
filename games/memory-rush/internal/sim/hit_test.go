package sim

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/combat"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// 命中的選擇與結算順序（game-rules §7）：同一顆子彈取交點最早的目標，時間相同取 target_id 最小；
// 子彈依 bullet_id 遞增處理，命中後即消失；擊殺的目標當場移除，後面的子彈看不到它。

// emptyState 是空場的狀態（不開局、不生成目標），讓測試自己擺目標與子彈。
func emptyState(seed fairness.Seed) *State {
	s := New(seed, [rules.Seats]bool{})
	s.Targets, s.Bullets = s.Targets[:0], s.Bullets[:0]
	return s
}

// place 放一顆子彈，照帳本先扣押注（命中結算會從 escrow 扣回）。
func (s *State) place(b Bullet) {
	s.Ledger.Fire(b.Seat, b.ClientSeq, uint64(b.Bet))
	s.Bullets = append(s.Bullets, b)
}

// hitsThrough 從 tick 0 跑移動與命中到 last（含），回傳所有命中事件。
func hitsThrough(s *State, last uint32) []Event {
	var out []Event
	for tick := uint32(0); tick <= last; tick++ {
		s.events = s.events[:0]
		s.moveAndHit(tick)
		for _, e := range s.events {
			if e.Type == EvHit {
				out = append(out, e)
			}
		}
	}
	return out
}

// firstHit 是子彈在 tick 內對目標的最早命中時間（直接用 combat 的掃掠，給搜尋情境用）。
func firstHit(b Bullet, tg Target, tick uint32) int64 {
	var ps [3]combat.Piece
	np := combat.Pieces(b.Seat, uint32(b.Angle), int64(tick)-int64(b.FireTick), &ps)
	age := int64(tick) - int64(tg.SpawnTick)
	t0, t1 := geom.TargetPos(tg.PathID, tg.Kind, age), geom.TargetPos(tg.PathID, tg.Kind, age+1)
	for i := range np {
		if h := combat.Sweep(&ps[i], t0, t1, combat.HitRadius(tg.Kind)); h != combat.NoHit {
			return h
		}
	}
	return combat.NoHit
}

// aimAt 找一個角度，讓座位 0 在 tick 0 開的子彈命中 tg；回傳角度與命中的 tick。
func aimAt(t *testing.T, tg Target) (uint16, uint32) {
	t.Helper()
	r := rules.AngleRange[0]
	for angle := r[0]; angle <= r[1]; angle++ {
		b := Bullet{ID: 1, Seat: 0, Bet: 1, Angle: uint16(angle)}
		for tick := range uint32(rules.BulletLifetime) {
			if firstHit(b, tg, tick) != combat.NoHit {
				return uint16(angle), tick
			}
		}
	}
	t.Fatalf("找不到會命中 %+v 的角度", tg)
	return 0, 0
}

func TestHitTieGoesToSmallerTargetID(t *testing.T) {
	small := Target{ID: 5, Kind: rules.KindMemoryCard, PathID: 0}
	twin := small
	twin.ID = 9 // 同路徑、同時出生：位置永遠相同，交點時間必然相同
	angle, tick := aimAt(t, small)
	s := emptyState(fairness.Seed{1})
	s.Targets = append(s.Targets, small, twin)
	s.place(Bullet{ID: 1, Seat: 0, Bet: 1, Angle: angle})
	hits := hitsThrough(s, tick)
	if len(hits) != 1 || hits[0].TargetID != small.ID {
		t.Fatalf("交點時間相同應取 target_id 最小（%d），實際 %+v", small.ID, hits)
	}
}

func TestHitPicksEarliestIntersection(t *testing.T) {
	// 搜尋一個情境：同一條路徑上先後出生的兩個目標，子彈在同一個 tick 內都碰得到，
	// 而 id 較大的那個交點較早。逐一試角度與出生間隔，找到第一個就用。
	r := rules.AngleRange[0]
	for angle := r[0]; angle <= r[1]; angle += 3 {
		b := Bullet{ID: 1, Seat: 0, Bet: 1, Angle: uint16(angle)}
		for gap := uint32(1); gap <= 30; gap++ {
			late := Target{ID: 5, Kind: rules.KindMemoryCard, PathID: 0, SpawnTick: gap}
			early := Target{ID: 9, Kind: rules.KindMemoryCard, PathID: 0, SpawnTick: 0}
			for tick := gap; tick < rules.BulletLifetime; tick++ {
				hl, he := firstHit(b, late, tick), firstHit(b, early, tick)
				if hl == combat.NoHit && he == combat.NoHit {
					continue
				}
				if hl != combat.NoHit && he != combat.NoHit && he < hl {
					s := emptyState(fairness.Seed{1})
					s.Targets = append(s.Targets, late, early)
					s.place(b)
					hits := hitsThrough(s, tick)
					if len(hits) != 1 || hits[0].TargetID != early.ID {
						t.Fatalf("角度 %d 間隔 %d tick %d：應命中交點較早的 %d（%d < %d），實際 %+v",
							angle, gap, tick, early.ID, he, hl, hits)
					}
					return
				}
				break
			}
		}
	}
	t.Fatal("搜尋不到兩個目標同 tick 被同一顆子彈碰到的情境，測試沒有涵蓋")
}

// seedWhere 找一個種子，讓 bullet 1 對種類 k 的擲骰結果為 want。
func seedWhere(t *testing.T, k rules.Kind, want combat.Outcome) fairness.Seed {
	t.Helper()
	for i := range 256 {
		seed := fairness.Seed{byte(i), 0x77}
		if combat.Settle(combat.RollPPM(&seed, 1), 0, k) == want {
			return seed
		}
	}
	t.Fatalf("找不到結果為 %d 的種子", want)
	return fairness.Seed{}
}

func TestBulletsSettleInIDOrder(t *testing.T) {
	tg := Target{ID: 5, Kind: rules.KindMemoryCard, PathID: 0}
	angle, tick := aimAt(t, tg)
	// 兩顆同一條軌跡、同一個 tick 抵達的子彈。
	setup := func(seed fairness.Seed) (*State, []Event) {
		s := emptyState(seed)
		s.Targets = append(s.Targets, tg)
		s.place(Bullet{ID: 1, Seat: 0, Bet: 1, Angle: angle})
		s.place(Bullet{ID: 2, Seat: 0, Bet: 1, Angle: angle})
		return s, hitsThrough(s, tick)
	}

	t.Run("先處理的子彈擊殺後，後面的子彈看不到目標、繼續飛", func(t *testing.T) {
		s, hits := setup(seedWhere(t, tg.Kind, combat.Kill))
		if len(hits) != 1 || hits[0].BulletID != 1 || !hits[0].Killed {
			t.Fatalf("應只有 bullet 1 擊殺：%+v", hits)
		}
		if len(s.Targets) != 0 {
			t.Error("被擊殺的目標應移除")
		}
		if len(s.Bullets) != 1 || s.Bullets[0].ID != 2 {
			t.Errorf("命中的子彈消失、bullet 2 繼續飛：%+v", s.Bullets)
		}
	})
	t.Run("未擊殺時目標留在場上，後面的子彈照樣命中它", func(t *testing.T) {
		s, hits := setup(seedWhere(t, tg.Kind, combat.Miss))
		if len(hits) < 1 || hits[0].BulletID != 1 || hits[0].Killed {
			t.Fatalf("bullet 1 應先命中且未擊殺：%+v", hits)
		}
		if len(hits) != 2 || hits[1].BulletID != 2 || hits[1].TargetID != tg.ID {
			t.Fatalf("目標還在，bullet 2 應接著命中它：%+v", hits)
		}
		for _, b := range s.Bullets {
			if b.ID == 1 || b.ID == 2 {
				t.Errorf("命中的子彈應消失：%+v", s.Bullets)
			}
		}
	})
}
