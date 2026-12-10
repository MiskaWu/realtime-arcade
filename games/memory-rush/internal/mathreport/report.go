// Package mathreport 產生搶記憶體的數學報告 games/memory-rush/docs/math-report.md（憲法第 3 條：CI 產生數學報告，未過不得合併）。
//
// 報告裡每個數字都由這裡重算，不抄規格：
//   - 精確值：每種目標對全部 10^6 個擲骰值（翻新貨再加 10^6 個真假值）逐一走真正的結算函式 combat.Settle 與帳本，
//     以有理數算出派彩機率、每次命中的 RTP 與變異數（game-rules §7、§10 定理 3）。
//   - 每次命中的模擬：真正的 PRF 串流（ROLL、FAKE）各 10^6 次命中，和 TestRTPConvergence 同一組種子。
//   - 整局模擬：真正的 sim.Step 跑完整局，四個座位照冷卻能開就開、角度與押注隨機，從事件統計每種目標的押注與派彩。
//
// 報告與程式不一致時 TestReportUpToDate 失敗；重新產生：`go run ./games/memory-rush/cmd/mathreport`。
package mathreport

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/combat"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// FilePath 是報告在 repo 裡的位置（從 repo 根目錄算）。
const FilePath = "games/memory-rush/docs/math-report.md"

const (
	ppm = 1_000_000
	// HitsPerSeed 是每次命中模擬每個種子的命中數。
	HitsPerSeed = 1_000_000
	// Rounds 是整局模擬的局數。
	Rounds = 200
	// ToleranceSigma 是模擬的容許範圍（標準差的倍數），和 L1 的收斂測試相同。
	ToleranceSigma = 4
)

// HitSeeds 是每次命中模擬的種子，和 TestRTPConvergence 相同。
var HitSeeds = [...]fairness.Seed{{1}, {0xa5, 0x5a, 7}}

// Names 是 game-rules §5 的目標名稱，索引 = Kind。
var Names = [rules.NumKinds + 1]string{"", "記憶卡", "記憶體", "SSD", "翻新貨", "顯示卡 Boss"}

// declaredRTP 是規章宣告的每次命中 RTP（game-rules §10 定理 3、RULES.md）。
var declaredRTP = big.NewRat(24, 25)

// ErrNotDeclared 表示窮舉出來的 RTP 不等於宣告值；這時不產生報告。
var ErrNotDeclared = errors.New("窮舉的 RTP 不等於宣告的 24/25")

// ErrRejectedFire 表示模擬的輸入產生器送出了被拒的開火：產生器要照規則（冷卻、餘額、角度）只送合法的輸入。
var ErrRejectedFire = errors.New("輸入產生器送出被拒的開火")

// Exact 是一種目標的精確值（押注 1）。
type Exact struct {
	Kind         rules.Kind
	Multiplier   uint64   // 擊殺時派彩倍數，走真正的帳本算出
	KillRolls    uint64   // 10^6 個擲骰值裡會擊殺的個數
	GenuineRolls uint64   // 10^6 個真假值裡是真品的個數；不是翻新貨就是 10^6
	P            *big.Rat // 每次命中拿到派彩的機率
	RTP          *big.Rat // 每次命中的期望派彩 = M × P
	Var          *big.Rat // 每次命中派彩的變異數 = M² × P − RTP²
}

// HitSim 是一種目標、一個種子的每次命中模擬。
type HitSim struct {
	Kind  rules.Kind
	Seed  int // HitSeeds 的索引
	Hits  uint64
	Paid  uint64 // 押注 1 的派彩總和
	Sigma float64
}

// KindTally 是整局模擬裡一種目標的合計。
type KindTally struct {
	Hits, Kills, Fakes uint64
	Bet, BetSq, Payout uint64
}

// RoundSim 是整局模擬的合計。
type RoundSim struct {
	Rounds    int
	Shots     uint64 // 被接受的開火
	Refunds   uint64 // 沒打中、逾時或局終退還
	ByKind    [rules.NumKinds + 1]KindTally
	RoundRTPs []float64 // 每局四個座位合計的實際 RTP（派彩 ÷ 已結算押注），由小到大
}

// Report 是整份報告的數字。
type Report struct {
	Exact  [rules.NumKinds + 1]Exact
	HitSim []HitSim
	Rounds RoundSim
}

// Build 算出整份報告。窮舉的 RTP 不等於宣告值時回 ErrNotDeclared。
func Build() (*Report, error) {
	r := &Report{}
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		e := exact(k)
		if e.RTP.Cmp(declaredRTP) != 0 {
			return nil, fmt.Errorf("%s：%s：%w", Names[k], e.RTP.RatString(), ErrNotDeclared)
		}
		r.Exact[k] = e
	}
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		v, _ := r.Exact[k].Var.Float64()
		for i := range HitSeeds {
			r.HitSim = append(r.HitSim, hitSim(k, i, v))
		}
	}
	rs, err := roundSim(Rounds)
	if err != nil {
		return nil, err
	}
	r.Rounds = rs
	return r, nil
}

// multiplier 走真正的帳本：押 1 擊殺種類 k 的派彩。
func multiplier(k rules.Kind) uint64 {
	l := ledger.New()
	l.Fire(0, 1, 1)
	return l.Kill(0, 1, 1, k)
}

// exact 對全部擲骰值與真假值走 combat.Settle，數出擊殺與真品的個數。
// 真假只在擊殺之後才看、和擲骰獨立（TestRTPExhaustive 鎖定），所以拿第一個擊殺的擲骰值數真品就夠。
func exact(k rules.Kind) Exact {
	e := Exact{Kind: k, Multiplier: multiplier(k)}
	first := uint64(ppm)
	for roll := range uint64(ppm) {
		if combat.Settle(roll, ppm-1, k) != combat.Miss {
			e.KillRolls++
			first = min(first, roll)
		}
	}
	for fake := range uint64(ppm) {
		if combat.Settle(first, fake, k) == combat.Kill {
			e.GenuineRolls++
		}
	}
	e.P = new(big.Rat).SetFrac(new(big.Int).SetUint64(e.KillRolls*e.GenuineRolls), big.NewInt(ppm*ppm))
	m := new(big.Rat).SetUint64(e.Multiplier)
	e.RTP = new(big.Rat).Mul(m, e.P)
	e.Var = new(big.Rat).Mul(new(big.Rat).Mul(m, m), e.P)
	e.Var.Sub(e.Var, new(big.Rat).Mul(e.RTP, e.RTP))
	return e
}

// hitSim 用真正的 PRF 串流模擬 HitsPerSeed 次命中（命中第 i 次的擲骰是 prf(ROLL, i)、真假是 prf(FAKE, i)）。
func hitSim(k rules.Kind, seedIdx int, variance float64) HitSim {
	seed := HitSeeds[seedIdx]
	m := multiplier(k)
	h := HitSim{Kind: k, Seed: seedIdx, Hits: HitsPerSeed}
	for i := range uint64(HitsPerSeed) {
		roll := fairness.PPM(fairness.PRF(&seed, rules.StreamRoll, i))
		var fake uint64
		if k == rules.KindRefurb {
			fake = fairness.PPM(fairness.PRF(&seed, rules.StreamFake, i))
		}
		if combat.Settle(roll, fake, k) == combat.Kill {
			h.Paid += m
		}
	}
	n := float64(h.Hits)
	h.Sigma = (float64(h.Paid) - 0.96*n) / math.Sqrt(n*variance)
	return h
}

// splitmix 是整局模擬的輸入產生器（固定種子，結果確定）。
type splitmix uint64

func (s *splitmix) next() uint64 {
	*s += 0x9e3779b97f4a7c15
	z := uint64(*s)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (s *splitmix) n(k uint64) uint64 { return fairness.Uniform(s.next(), k) }

// roundSeed 是第 i 局的房間種子。回傳底層陣列：模擬器的種子型別從遊戲自己的亂數套件換到 platform/fairness 前後都接得上。
func roundSeed(i int) [32]byte {
	var seed [32]byte
	r := splitmix(uint64(i) * 0x6a09e667f3bcc909)
	for j := range seed {
		seed[j] = byte(r.next())
	}
	return seed
}

var bets = [3]uint32{1, 2, 5}

// roundSim 跑 n 局完整的 sim：四個真人座位照冷卻能開就開，角度在座位合法範圍內均勻、押注 1、2、5 均勻。
// 命中的押注與種類從事件對回去（命中事件只帶子彈與目標編號）。
func roundSim(n int) (RoundSim, error) {
	rs := RoundSim{Rounds: n}
	in := make([]sim.FireInput, 0, rules.Seats)
	for i := range n {
		s := sim.New(roundSeed(i), [rules.Seats]bool{})
		if _, err := s.Begin(); err != nil {
			return rs, fmt.Errorf("第 %d 局開局: %w", i, err)
		}
		r := splitmix(uint64(i) + 1)
		var seq [rules.Seats]uint32
		betOf := map[uint32]uint64{}
		kindOf := map[uint32]rules.Kind{}
		var wagered, paid uint64
		for !s.Done() {
			in = in[:0]
			for seat := range uint8(rules.Seats) {
				p := s.Players[seat]
				bet := bets[r.n(3)]
				if s.Tick < p.NextFireTick || !s.Ledger.CanAfford(seat, uint64(bet)) {
					continue
				}
				lo, hi := rules.AngleRange[seat][0], rules.AngleRange[seat][1]
				seq[seat]++
				in = append(in, sim.FireInput{Seat: seat, ClientSeq: seq[seat], Bet: bet, Angle: lo + uint32(r.n(uint64(hi-lo+1)))})
			}
			res, err := s.Step(in)
			if err != nil {
				return rs, fmt.Errorf("第 %d 局 tick %d: %w", i, s.Tick, err)
			}
			if len(res.Rejects) > 0 {
				return rs, fmt.Errorf("第 %d 局 tick %d：%w %+v", i, s.Tick, ErrRejectedFire, res.Rejects[0])
			}
			for _, e := range res.Events {
				switch e.Type {
				case sim.EvBulletFired:
					betOf[e.BulletID] = uint64(e.Bet)
					rs.Shots++
				case sim.EvSpawned:
					kindOf[e.TargetID] = e.Kind
				case sim.EvHit:
					bet, kind := betOf[e.BulletID], kindOf[e.TargetID]
					t := &rs.ByKind[kind]
					t.Hits++
					t.Bet += bet
					t.BetSq += bet * bet
					t.Payout += e.Payout
					switch {
					case e.Fake:
						t.Fakes++
					case e.Killed:
						t.Kills++
					}
					wagered += bet
					paid += e.Payout
				case sim.EvBulletExpired:
					rs.Refunds++
				case sim.EvMarketNews, sim.EvPhaseChanged:
				}
			}
		}
		if err := s.Ledger.Check(); err != nil {
			return rs, fmt.Errorf("第 %d 局局終: %w", i, err)
		}
		if wagered > 0 {
			rs.RoundRTPs = append(rs.RoundRTPs, float64(paid)/float64(wagered))
		}
	}
	slices.Sort(rs.RoundRTPs)
	return rs, nil
}

// Sigma 是一種目標（k = 0 為全部合計）在整局模擬裡偏離 96% 幾個標準差：(Σ派彩 − 0.96 Σ押注) ÷ √(Σ Var_k × 押注²)。
func (r *Report) Sigma(k rules.Kind) (rtp, sigma float64) {
	var bet, payout uint64
	var varSum float64
	for kk := rules.Kind(1); kk <= rules.NumKinds; kk++ {
		if k != 0 && kk != k {
			continue
		}
		t := r.Rounds.ByKind[kk]
		v, _ := r.Exact[kk].Var.Float64()
		bet += t.Bet
		payout += t.Payout
		varSum += v * float64(t.BetSq)
	}
	if bet == 0 {
		return 0, 0
	}
	return float64(payout) / float64(bet), (float64(payout) - 0.96*float64(bet)) / math.Sqrt(varSum)
}
