package sim

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/market"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// 定理 1、2：每 tick 結束 Σchips + escrow + house = 4000，且 chips ≥ 0。
func TestLedgerConservation(t *testing.T) {
	t.Parallel()
	n := 200
	if testing.Short() {
		n = 20
	}
	for _, id := range fixedSeeds(n) {
		seed := seedFor(id)
		g := newInputGen(id, 400, 50)
		var kills, hits int
		s := runGame(t, seed, g, func(s *State, res StepResult) {
			if err := s.Ledger.Check(); err != nil {
				t.Fatalf("種子 %d tick %d: %v", id, s.Tick, err)
			}
			for _, e := range res.Events {
				if e.Type == EvHit {
					hits++
					if e.Killed {
						kills++
					}
				}
			}
		})
		if s.Ledger.Escrow != 0 || len(s.Bullets) != 0 {
			t.Fatalf("種子 %d：局終仍有 escrow=%d bullets=%d", id, s.Ledger.Escrow, len(s.Bullets))
		}
		if hits == 0 || kills == 0 {
			t.Fatalf("種子 %d：整局沒有命中（hits=%d kills=%d），測試輸入沒有打到東西", id, hits, kills)
		}
	}
}

// 憲法第 2 條：同種子同輸入 → 每 tick 同雜湊。
func TestDeterminism(t *testing.T) {
	t.Parallel()
	for _, id := range fixedSeeds(5) {
		seed := seedFor(id)
		var first []uint64
		runGame(t, seed, newInputGen(id, 300, 30), func(s *State, _ StepResult) { first = append(first, s.Hash()) })
		i := 0
		runGame(t, seed, newInputGen(id, 300, 30), func(s *State, _ StepResult) {
			if h := s.Hash(); h != first[i] {
				t.Fatalf("種子 %d tick %d：雜湊不同 %x != %x", id, s.Tick, h, first[i])
			}
			i++
		})
	}
}

// 定理 4：行情換成任意函式，帳本、命中與擊殺完全不變。
func TestMarketIndependence(t *testing.T) {
	t.Parallel()
	for _, id := range fixedSeeds(10) {
		seed := seedFor(id)
		type snap struct {
			ledger ledger.Ledger
			hits   string
		}
		record := func(replace func(*State)) []snap {
			var out []snap
			s := newPlaying(t, seed)
			replace(s)
			g := newInputGen(id, 400, 0)
			buf := make([]FireInput, 0, 16)
			for !s.Done() {
				res, err := s.Step(g.gen(buf))
				if err != nil {
					t.Fatal(err)
				}
				var hits strings.Builder
				for _, e := range res.Events {
					if e.Type == EvHit || e.Type == EvBulletFired || e.Type == EvSpawned || e.Type == EvBulletExpired {
						fmt.Fprintf(&hits, "%d:%d:%d:%v:%d:%v;", e.Type, e.BulletID, e.TargetID, e.Killed, e.Payout, e.Fake)
					}
				}
				l := s.Ledger
				l.Journal = slices.Clone(l.Journal) // 分錄也在比較之內：換掉行情後每一步的分錄同樣不得改變
				out = append(out, snap{ledger: l, hits: hits.String()})
			}
			return out
		}
		base := record(func(*State) {})
		constant := record(func(s *State) {
			c := &market.Curve{}
			for i := range c.Prices {
				for k := range c.Prices[i] {
					c.Prices[i][k] = rules.PriceOne
				}
			}
			s.market = c
		})
		random := record(func(s *State) {
			c := &market.Curve{Events: []market.Event{{Start: 300, Kind: rules.KindSSD, News: rules.NewsProductionCut, Magnitude: 5000}}}
			r := rng(id)
			for i := range c.Prices {
				for k := range c.Prices[i] {
					c.Prices[i][k] = uint32(rules.PriceMin + r.n(rules.PriceMax-rules.PriceMin))
				}
			}
			s.market = c
		})
		// 逐欄比較：籌碼帳含分錄切片，不能直接用 ==（sim 的測試也不准用 reflect）。
		same := func(a, b snap) bool {
			return a.hits == b.hits && a.ledger.Seats == b.ledger.Seats && a.ledger.Escrow == b.ledger.Escrow &&
				a.ledger.House == b.ledger.House && slices.Equal(a.ledger.Journal, b.ledger.Journal)
		}
		for i := range base {
			if !same(base[i], constant[i]) || !same(base[i], random[i]) {
				t.Fatalf("種子 %d tick %d：換掉行情後帳本或命中結果改變", id, i+1)
			}
		}
	}
}

// 憲法第 2 條：穩態 Step 零配置。
func TestStepAllocs(t *testing.T) {
	s := newPlaying(t, seedFor(7))
	g := newInputGen(7, 600, 50)
	buf := make([]FireInput, 0, 16)
	in := make([]FireInput, 0, 16)
	for s.Tick < 400 {
		if _, err := s.Step(g.gen(buf)); err != nil {
			t.Fatal(err)
		}
	}
	allocs := testing.AllocsPerRun(200, func() {
		in = g.gen(in)
		if _, err := s.Step(in); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("Step 每次配置 %.1f 次，應為 0", allocs)
	}
	if a := testing.AllocsPerRun(50, func() { _ = s.Hash() }); a != 0 {
		t.Fatalf("Hash 每次配置 %.1f 次，應為 0", a)
	}
}

// BenchmarkStep 量典型負載下一次 Step 的耗時與配置（README 指標表；由 scripts/bench-report.sh 寫進 games/memory-rush/perf/results）。
// 典型負載：四席每 tick 各 25% 機率開火、一次 1–2 發（約為冷卻上限的全速，部分被限速拒絕），
// 一局跑完就換新局（換局不計時）。
func BenchmarkStep(b *testing.B) {
	g := newInputGen(7, 250, 0)
	buf := make([]FireInput, 0, 16)
	s := newPlaying(b, seedFor(7))
	b.ReportAllocs()
	for b.Loop() {
		if s.Done() {
			b.StopTimer()
			s = newPlaying(b, seedFor(7))
			b.StartTimer()
		}
		if _, err := s.Step(g.gen(buf)); err != nil {
			b.Fatal(err)
		}
	}
}

// game-rules §4：每個拒絕原因，以及檢查順序。
func TestFireValidation(t *testing.T) {
	t.Parallel()
	seat0Lo := rules.AngleRange[0][0]
	tests := []struct {
		name  string
		setup func(s *State)
		in    FireInput
		want  rules.RejectReason // 0 表示接受
		seq   uint32             // 預期之後的 last_client_seq
	}{
		{name: "合法", in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 1}, seq: 1},
		{name: "角度上界合法", in: FireInput{Seat: 2, ClientSeq: 1, Angle: rules.AngleRange[2][1], Bet: 5}, seq: 1},
		{
			name: "非遊戲階段", setup: func(s *State) { s.Phase = rules.PhaseCountdown },
			in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 1}, want: rules.RejectNotPlaying, seq: 1,
		},
		{
			name: "舊序號", setup: func(s *State) { s.Players[0].LastClientSeq = 5 },
			in: FireInput{Seat: 0, ClientSeq: 5, Angle: seat0Lo, Bet: 1}, want: rules.RejectStaleSeq, seq: 5,
		},
		{
			name: "舊序號優先於押注不合法", setup: func(s *State) { s.Players[0].LastClientSeq = 5 },
			in: FireInput{Seat: 0, ClientSeq: 4, Angle: seat0Lo, Bet: 3}, want: rules.RejectStaleSeq, seq: 5,
		},
		{name: "押注 3", in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 3}, want: rules.RejectInvalidBet, seq: 1},
		{name: "押注 0", in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 0}, want: rules.RejectInvalidBet, seq: 1},
		{name: "押注優先於角度", in: FireInput{Seat: 0, ClientSeq: 1, Angle: 0, Bet: 10}, want: rules.RejectInvalidBet, seq: 1},
		{name: "角度低於範圍", in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo - 1, Bet: 1}, want: rules.RejectInvalidAngle, seq: 1},
		{name: "角度高於範圍", in: FireInput{Seat: 3, ClientSeq: 1, Angle: rules.AngleRange[3][1] + 1, Bet: 1}, want: rules.RejectInvalidAngle, seq: 1},
		{name: "角度超過一圈", in: FireInput{Seat: 0, ClientSeq: 1, Angle: rules.AngleUnits + seat0Lo, Bet: 1}, want: rules.RejectInvalidAngle, seq: 1},
		{
			name: "冷卻中", setup: func(s *State) { s.Players[0].NextFireTick = s.Tick + 1 },
			in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 1}, want: rules.RejectRateLimited, seq: 1,
		},
		{name: "冷卻優先於籌碼不足", setup: func(s *State) {
			s.Players[0].NextFireTick = s.Tick + 1
			s.Ledger.Seats[0].Chips = 0
		}, in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 1}, want: rules.RejectRateLimited, seq: 1},
		{
			name: "籌碼不足", setup: func(s *State) { s.Ledger.Seats[0].Chips = 4 },
			in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 5}, want: rules.RejectInsufficientChips, seq: 1,
		},
		{
			name: "籌碼剛好", setup: func(s *State) { s.Ledger.Seats[0].Chips = 5 },
			in: FireInput{Seat: 0, ClientSeq: 1, Angle: seat0Lo, Bet: 5}, seq: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newPlaying(t, seedFor(1))
			if tt.setup != nil {
				tt.setup(s)
			}
			reason, ok := s.validate(s.Tick, tt.in)
			if tt.want == 0 {
				if !ok {
					t.Fatalf("應接受，得到拒絕 %d", reason)
				}
			} else if ok || reason != tt.want {
				t.Fatalf("拒絕原因 = %d（ok=%v），want %d", reason, ok, tt.want)
			}
			if s.Phase != rules.PhasePlaying {
				return
			}
			res, err := s.Step([]FireInput{tt.in})
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Players[tt.in.Seat].LastClientSeq; got != tt.seq {
				t.Fatalf("last_client_seq = %d, want %d", got, tt.seq)
			}
			if tt.want == 0 {
				if len(res.Rejects) != 0 || res.Events[0].Type != EvBulletFired {
					t.Fatalf("應產生 BulletFired，得到 rejects=%v", res.Rejects)
				}
				if s.Players[tt.in.Seat].NextFireTick != rules.FireCooldown {
					t.Fatalf("next_fire_tick = %d", s.Players[tt.in.Seat].NextFireTick)
				}
			} else if len(res.Rejects) != 1 || res.Rejects[0].Reason != tt.want {
				t.Fatalf("Step 的拒絕 = %v, want %d", res.Rejects, tt.want)
			}
		})
	}
}

// 同一 tick 兩發：第二發因冷卻被拒；輸入依 (seat, client_seq) 排序後套用。
func TestFireSameTickOrdering(t *testing.T) {
	t.Parallel()
	s := newPlaying(t, seedFor(2))
	lo := rules.AngleRange[1][0]
	res, err := s.Step([]FireInput{
		{Seat: 1, ClientSeq: 2, Angle: lo, Bet: 1},
		{Seat: 1, ClientSeq: 1, Angle: lo, Bet: 2},
		{Seat: 0, ClientSeq: 9, Angle: lo, Bet: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	var fired []uint32
	for _, e := range res.Events {
		if e.Type == EvBulletFired {
			fired = append(fired, e.BulletID*100+e.ClientSeq)
		}
	}
	if fmt.Sprint(fired) != "[109 201]" {
		t.Fatalf("開火順序 = %v，want 座位 0 序號 9 為子彈 1、座位 1 序號 1 為子彈 2", fired)
	}
	if len(res.Rejects) != 1 || res.Rejects[0].ClientSeq != 2 || res.Rejects[0].Reason != rules.RejectRateLimited {
		t.Fatalf("rejects = %v", res.Rejects)
	}
}

// game-rules §5：生成排程只依 (seed, tick)，與輸入無關。
func TestSpawnIndependentOfInputs(t *testing.T) {
	t.Parallel()
	seed := seedFor(11)
	collect := func(g *inputGen) []string {
		var out []string
		runGame(t, seed, g, func(_ *State, res StepResult) {
			for _, e := range res.Events {
				if e.Type == EvSpawned {
					out = append(out, fmt.Sprintf("%d:%d:%d:%d", e.TargetID, e.Kind, e.PathID, e.SpawnTick))
				}
			}
		})
		return out
	}
	a := collect(nil)
	b := collect(newInputGen(99, 800, 100))
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatalf("生成序列因輸入不同而改變（%d vs %d 筆）", len(a), len(b))
	}
	if len(a) < 100 {
		t.Fatalf("整局只生成 %d 個目標", len(a))
	}
	var bosses int
	for _, e := range a {
		var id, k, p, tk int
		if _, err := fmt.Sscanf(e, "%d:%d:%d:%d", &id, &k, &p, &tk); err != nil {
			t.Fatal(err)
		}
		if rules.Kind(k) == rules.KindGPUBoss {
			bosses++
			if p < rules.NormalPaths {
				t.Fatalf("Boss 走在一般路徑 %d", p)
			}
		}
	}
	if bosses != 3 {
		t.Fatalf("Boss 數 = %d，want 3", bosses)
	}
}

// 階段：tick 1200 進 BOSS、1800 結算並退還所有子彈；結算後 Step 回錯。
func TestPhases(t *testing.T) {
	t.Parallel()
	s := New(seedFor(3), [rules.Seats]bool{})
	if _, err := s.Step(nil); !errors.Is(err, ErrBadPhase) {
		t.Fatalf("WAITING 時 Step 應回 ErrBadPhase，得到 %v", err)
	}
	if _, err := s.SetPrePhase(rules.PhaseCountdown); err != nil {
		t.Fatal(err)
	}
	ev, err := s.Begin()
	if err != nil || ev.Phase != rules.PhasePlaying {
		t.Fatalf("Begin = %v, %v", ev, err)
	}
	if _, err := s.Begin(); !errors.Is(err, ErrBadPhase) {
		t.Fatalf("重複 Begin 應失敗")
	}
	var changes []string
	g := newInputGen(3, 900, 0)
	buf := make([]FireInput, 0, 16)
	for !s.Done() {
		res, err := s.Step(g.gen(buf))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Events {
			if e.Type == EvPhaseChanged {
				changes = append(changes, fmt.Sprintf("%d@%d", e.Phase, res.Tick))
			}
		}
	}
	want := fmt.Sprintf("[%d@1200 %d@1800]", rules.PhaseBoss, rules.PhaseSettling)
	if fmt.Sprint(changes) != want {
		t.Fatalf("階段變化 = %v, want %s", changes, want)
	}
	if s.Ledger.Escrow != 0 || len(s.Bullets) != 0 {
		t.Fatalf("結算後 escrow=%d bullets=%d", s.Ledger.Escrow, len(s.Bullets))
	}
	if _, err := s.Step(nil); !errors.Is(err, ErrBadPhase) {
		t.Fatalf("結算後 Step 應回 ErrBadPhase")
	}
}

// game-rules §9：名次依 score、chips、座位。
func TestResults(t *testing.T) {
	t.Parallel()
	s := newPlaying(t, seedFor(4))
	s.Ledger.Seats = [rules.Seats]ledger.Seat{
		{Chips: 900, Inventory: [rules.NumKinds]uint32{10}},
		{Chips: 950},
		{Chips: 950},
		{Chips: 1200},
	}
	final := s.market.Prices[rules.RoundTicks]
	iv0 := uint64(10) * 2 * uint64(final[0]) / rules.PriceOne
	res := s.Results()
	if res[0].InventoryValue != iv0 || res[0].Score != 900+iv0 {
		t.Fatalf("座位 0 估值 = %d，want %d", res[0].InventoryValue, iv0)
	}
	if res[3].Rank != 1 || res[1].Rank+1 != res[2].Rank {
		t.Fatalf("名次 = %d %d %d %d", res[0].Rank, res[1].Rank, res[2].Rank, res[3].Rank)
	}
}

// 解碼後的任意輸入都不會讓 Step panic，且守恆恆成立。
func FuzzStep(f *testing.F) {
	f.Add(uint64(1), []byte{0, 1, 2, 3, 200, 100, 7})
	f.Add(uint64(42), []byte{255, 255, 255, 255, 0, 0, 0, 0, 9, 9, 9})
	f.Fuzz(func(t *testing.T, seedID uint64, data []byte) {
		s := newPlaying(t, seedFor(seedID))
		in := make([]FireInput, 0, 8)
		pos := 0
		read := func() uint32 {
			if len(data) == 0 {
				return 0
			}
			v := data[pos%len(data)]
			pos++
			return uint32(v)
		}
		for range 400 {
			in = in[:0]
			for range read() % 4 {
				in = append(in, FireInput{
					Seat:      uint8(read() % 6),
					ClientSeq: read() * 7,
					Angle:     read()*17 + read()*4096/256, // 可能超出範圍
					Bet:       read() % 7,
				})
			}
			twin := s.cloneForTest()
			res, err := s.Step(in)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Ledger.Check(); err != nil {
				t.Fatalf("tick %d: %v", s.Tick, err)
			}
			// 被拒的開火不在公開雜湊留下痕跡（netcode §7、TestRejectedInputsLeaveNoPublicTrace）。
			// 同一 (座位, 序號) 出現兩次時分不出哪一發被拒，那個 tick 不比。
			if kept, ok := withoutRejected(in, res.Rejects); ok {
				if _, err := twin.Step(kept); err != nil {
					t.Fatal(err)
				}
				if s.Hash() != twin.Hash() {
					t.Fatalf("tick %d：被拒的開火改變了公開雜湊", s.Tick)
				}
			}
		}
	})
}
