package table

import (
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// Stats 收下牌桌寫的營運統計紀錄：遊戲那一側的押注與結算紀錄（RULES.md「營運統計」、platform/opsmetrics/SPEC.md §6.3）。
// 帳本分錄由帳本自己寫（ledger.Journal），兩邊由不同的程式路徑寫入，對帳才有意義。
// 在牌桌的 goroutine 裡呼叫，不能回呼牌桌。
type Stats interface {
	// Accepted：扣款成功、收下一注（被拒的注不記）。這一注之後開出結果或作廢之前，帳本上的押注分錄是「未決」、不是孤兒。
	Accepted(round string, p ledger.PlayerID, bet ledger.BetID, at time.Time)
	// Settled：一手的每一注都在帳本了結之後寫一次；at 是發完牌、進結算的時刻（結算事件），同一手的注都歸它。
	Settled(round string, at time.Time, bets []SettledBet)
	// Voided：沒有注的局作廢（table.md §10）；at 是作廢的時刻。作廢局不存注，退款由帳本依局列出押注分錄（SPEC §6.3）。
	Voided(round string, at time.Time)
}

// SettledBet 是結算紀錄裡的一注。
type SettledBet struct {
	Player ledger.PlayerID
	Bet    ledger.BetID
	Area   rules.Area
	Stake  int64
	Kind   sim.Kind // 輸、和局退注或派彩
	Return int64    // 拿回的積分（含本金；輸是 0）
}

// noStats 是沒有接統計時的替身。
type noStats struct{}

func (noStats) Accepted(string, ledger.PlayerID, ledger.BetID, time.Time) {}
func (noStats) Settled(string, time.Time, []SettledBet)                   {}
func (noStats) Voided(string, time.Time)                                  {}

// settledBets 是本局每一注的結算紀錄；只在每一注都了結之後呼叫。
func (c *core) settledBets() []SettledBet {
	out := make([]SettledBet, len(c.bets))
	for i, b := range c.bets {
		out[i] = SettledBet{
			Player: b.player, Bet: betKey(b.rec.id), Area: b.area, Stake: int64(b.rec.amount), Kind: b.kind, Return: b.ret,
		}
	}
	return out
}
