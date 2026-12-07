// Package botai 是 bot 的決策（game-rules §11）。只看公開視圖（depguard botai-public-only），拿不到種子與真假。
// 預設策略：每 6–10 tick 開一發、押注 2；瞄準「預估擊中時間內期望分數最高」的目標，再加固定範圍的角度抖動。
// 自己的隨機性用呼叫端給的種子（房間用 crypto/rand 產生；黃金重播用固定值），與房間種子無關。
package botai

import (
	"math"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
)

// Config 是策略參數。
type Config struct {
	MinGap, MaxGap uint32 // 兩發之間的 tick 數範圍（含兩端）
	Bet            uint32
	Jitter         uint32 // 角度抖動上限（角度單位，±）
}

// Default 是 game-rules §11 的預設策略。
var Default = Config{MinGap: 6, MaxGap: 10, Bet: 2, Jitter: 24}

// Bot 是一個座位的 bot。不是並行安全的；每個座位一個。
type Bot struct {
	cfg      Config
	rng      uint64
	seat     uint8
	seq      uint32
	nextFire uint32
}

// New 建立座位 seat 的 bot；seed 是 bot 自己的亂數種子。
func New(seat uint8, seed uint64, cfg Config) *Bot {
	b := &Bot{cfg: cfg, rng: seed, seat: seat}
	b.nextFire = uint32(b.intn(uint64(cfg.MaxGap) + 1))
	return b
}

// SetSeq 以快照的 last_client_seq 接續序號（重連時）。只往上調：快照會落後於還在路上的開火，
// 倒退就會重用序號而被判 STALE_SEQ。
func (b *Bot) SetSeq(seq uint32) { b.seq = max(b.seq, seq) }

// Fire 是 bot 決定的一發。
type Fire struct {
	ClientSeq  uint32
	Angle, Bet uint32
}

func (b *Bot) next() uint64 {
	b.rng += 0x9e3779b97f4a7c15
	z := b.rng
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (b *Bot) intn(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	return b.next() % n
}

// Decide 依公開視圖決定這個 tick 要不要開火。
func (b *Bot) Decide(v *view.View) (Fire, bool) {
	if !view.Playing(v.Phase) || v.Tick < b.nextFire || v.Tick < v.NextFireTick || v.Chips < uint64(b.cfg.Bet) {
		return Fire{}, false
	}
	angle, ok := b.aim(v)
	if !ok {
		return Fire{}, false
	}
	b.seq++
	gap := b.cfg.MinGap + uint32(b.intn(uint64(b.cfg.MaxGap-b.cfg.MinGap)+1))
	b.nextFire = v.Tick + gap
	return Fire{ClientSeq: b.seq, Angle: angle, Bet: b.cfg.Bet}, true
}

// aim 找期望分數 ÷ 飛行時間最高的目標，回傳抖動後的合法角度。
func (b *Bot) aim(v *view.View) (uint32, bool) {
	lo, hi := view.AngleRange(b.seat)
	m := view.Muzzle(b.seat)
	speed := float64(45 * view.FP)
	best := -1.0
	var bestAngle uint32
	for i := range v.Targets {
		t := &v.Targets[i]
		info := view.Info(t.Kind)
		price := float64(v.Prices[t.Kind-1]) / float64(view.PriceOne)
		value := float64(info.KillPPM) / 1e6 * float64(info.Multiplier) * price
		// 以飛行時間 n 迭代求攔截點（忽略反彈，只瞄直射可及的目標）。
		for n := int64(1); n <= 60; n++ {
			if !view.Alive(t, int64(v.Tick)+n) {
				break
			}
			p := view.TargetPos(t, int64(v.Tick)+n)
			dx, dy := float64(p.X-m.X), float64(p.Y-m.Y)
			if p.X < 0 || p.X > view.FieldW || p.Y < 0 || p.Y > view.FieldH {
				continue
			}
			if math.Hypot(dx, dy) > speed*float64(n) {
				continue
			}
			a := math.Atan2(dy, dx) / (2 * math.Pi) * view.AngleUnits
			if a < 0 {
				a += view.AngleUnits
			}
			angle := uint32(math.Round(a)) % view.AngleUnits
			if angle < lo || angle > hi {
				break
			}
			if score := value / float64(n+10); score > best {
				best, bestAngle = score, angle
			}
			break
		}
	}
	if best < 0 {
		return 0, false
	}
	j := int64(b.intn(uint64(2*b.cfg.Jitter)+1)) - int64(b.cfg.Jitter)
	a := min(max(int64(bestAngle)+j, int64(lo)), int64(hi))
	return uint32(a), true
}
