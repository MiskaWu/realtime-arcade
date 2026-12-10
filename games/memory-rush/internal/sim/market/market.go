// Package market 是行情（game-rules §8）：(seed, tick) 的純函式，開局時整條算完。
// 它不影響籌碼帳本（定理 4）：ledger 與 combat 不得 import 本套件。
package market

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// Event 是一則行情事件。
type Event struct {
	Start     uint32
	Kind      rules.Kind
	News      rules.NewsKind
	Magnitude int64 // 基點，正數
}

// Curve 是整局的行情：Prices[t][k-1]，t = 0..RoundTicks。
type Curve struct {
	Events []Event
	Prices [rules.RoundTicks + 1][rules.NumKinds]uint32
}

// Digest 是整條曲線的指紋：依 tick、再依種類，每格 uint32 大端序，取 sha256。
// 給跨語言的共用向量用（cmd/genvectors 寫入、Go 與前端各自重算比對），不在對局路徑上。
func (c *Curve) Digest() [sha256.Size]byte {
	buf := make([]byte, 0, len(c.Prices)*rules.NumKinds*4)
	for t := range c.Prices {
		for _, p := range c.Prices[t] {
			buf = binary.BigEndian.AppendUint32(buf, p)
		}
	}
	return sha256.Sum256(buf)
}

// Events 依 §8 推導本局事件。
func Events(seed *fairness.Seed) []Event {
	e := rules.MarketMinEvents + fairness.Uniform(fairness.PRF(seed, rules.StreamMarketEvent, 0), rules.MarketEventSpan)
	evs := make([]Event, 0, e)
	for i := range e {
		c := 16 * (i + 1)
		start := rules.EventStartMin + fairness.Uniform(fairness.PRF(seed, rules.StreamMarketEvent, c+0), rules.EventStartSpan)
		kind := rules.Kind(1 + fairness.Uniform(fairness.PRF(seed, rules.StreamMarketEvent, c+1), rules.NumKinds))
		cut := fairness.PPM(fairness.PRF(seed, rules.StreamMarketEvent, c+2)) < rules.EventCutPPM
		mu := fairness.PRF(seed, rules.StreamMarketEvent, c+3)
		ev := Event{Start: uint32(start), Kind: kind}
		if cut {
			ev.News = rules.NewsProductionCut
			ev.Magnitude = int64(rules.CutMagnitudeMin + fairness.Uniform(mu, rules.CutMagnitudeSpan))
		} else {
			ev.News = rules.NewsOrderCancel
			ev.Magnitude = int64(rules.CxlMagnitudeMin + fairness.Uniform(mu, rules.CxlMagnitudeSpan))
		}
		evs = append(evs, ev)
	}
	return evs
}

// Factor 是事件 e 在 tick t 的係數 f_e(t)（基點）。
func Factor(e Event, t uint32) int64 {
	elapsed := int64(t) - int64(e.Start)
	elapsed = max(elapsed, 0)
	elapsed = min(elapsed, rules.MarketRampTicks)
	delta := e.Magnitude * elapsed / rules.MarketRampTicks
	if e.News == rules.NewsProductionCut {
		return rules.PriceOne + delta
	}
	return rules.PriceOne - delta
}

// Build 算出整局行情。
func Build(seed *fairness.Seed) *Curve {
	c := &Curve{Events: Events(seed)}
	var base [rules.NumKinds]int64
	for k := range base {
		base[k] = rules.MarketBase
	}
	for t := uint32(0); t <= rules.RoundTicks; t++ {
		for k := range rules.NumKinds {
			f := int64(rules.PriceOne)
			for _, e := range c.Events {
				if int(e.Kind)-1 == k {
					f = f * Factor(e, t) / rules.PriceOne
				}
			}
			p := base[k] * f / rules.MarketBase
			p = max(p, rules.PriceMin)
			p = min(p, rules.PriceMax)
			c.Prices[t][k] = uint32(p)
		}
		if t == rules.RoundTicks {
			break
		}
		for k := range rules.NumKinds {
			amp := rules.MarketAmp[k]
			u := fairness.PRF(seed, rules.StreamMarketNoise, uint64(t)*8+uint64(k))
			noise := int64(fairness.Uniform(u, uint64(2*amp+1))) - amp
			base[k] += base[k] * (rules.MarketDrift[k] + noise) / 1_000_000
		}
	}
	return c
}
