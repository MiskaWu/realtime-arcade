// Package gameday 是百家樂的演練 bot：照劇本展開的 bot 清單（tools/gameday 產生的計畫檔）上桌，
// 每個 bot 自己記總帳（開戶積分、每一注的扣款、依公開種子自己算出的結算），逐筆和伺服器回報的餘額與結算對帳，
// 結束時重連一次讀帳本的最後餘額，再和伺服器日誌的每局注數對。格式與欄位說明：tools/gameday/README.md。
package gameday

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// GameID 是計畫檔裡這款遊戲的名字。
const GameID = "baccarat"

// PlanVersion 是本套件認得的計畫檔版本。
const PlanVersion = 1

// ErrPlan 是計畫檔不合規定。
var ErrPlan = errors.New("計畫檔不合規定")

// Plan 是 tools/gameday 從劇本展開、只含這款遊戲的 bot 清單。
type Plan struct {
	Plan           int      `json:"plan"`
	Game           string   `json:"game"`
	Scenario       string   `json:"scenario"`
	ScenarioSHA256 string   `json:"scenario_sha256"`
	Duration       Duration `json:"duration"`
	Bots           []Bot    `json:"bots"`
}

// Bot 是一個 bot 的設定：族群名稱、自己的亂數種子，以及族群在這款遊戲的玩法、網路與惡意輸入。
type Bot struct {
	Name       string     `json:"name"`
	Population string     `json:"population"`
	Seed       uint64     `json:"seed"`
	Play       Play       `json:"play"`
	Network    Network    `json:"network"`
	Malicious  *Malicious `json:"malicious"`
}

// Play 是族群在百家樂的玩法：每局押不押（百分比）、押幾注、每注幾個押注單位（20 積分）、押哪一區的權重。
type Play struct {
	BetChance    int            `json:"bet_chance"`
	BetsPerRound [2]int         `json:"bets_per_round"`
	StakeUnits   [2]int         `json:"stake_units"`
	Areas        map[string]int `json:"areas"`
	Attacks      []Attack       `json:"attacks"`
}

// Network 是族群的網路狀況：上行訊息送出前的隨機延遲（毫秒，含兩端），以及每隔多久主動斷線重連（0 不斷）。
type Network struct {
	SendDelayMs    [2]int   `json:"send_delay_ms"`
	ReconnectEvery Duration `json:"reconnect_every"`
}

// Malicious 是惡意族群送不合法輸入的間隔。
type Malicious struct {
	Every Duration `json:"every"`
}

// Attack 是一種不合法的輸入。
type Attack string

// 百家樂的不合法輸入（table.md §5）：伺服器都要拒絕、重送要冪等、亂碼要關線，帳不受影響。
const (
	AttackBadAmount  Attack = "bad_amount"  // 不是押注單位的倍數
	AttackOverLimit  Attack = "over_limit"  // 超過和的單局上限
	AttackBadArea    Attack = "bad_area"    // 不存在的區
	AttackWrongRound Attack = "wrong_round" // 不是目前的局號
	AttackDupBetID   Attack = "dup_bet_id"  // 原樣重送已接受的注：只能回「重送」，不能再扣一次
	AttackGarbage    Attack = "garbage"     // 解不開的位元組：伺服器關線，bot 重連
)

var knownAttacks = []Attack{AttackBadAmount, AttackOverLimit, AttackBadArea, AttackWrongRound, AttackDupBetID, AttackGarbage}

// areaNames 是計畫檔裡區的名字。
var areaNames = map[string]rules.Area{"player": rules.AreaPlayer, "banker": rules.AreaBanker, "tie": rules.AreaTie}

// Duration 是 JSON 裡的時間長度字串（例如 "2m"、"20s"）；空字串或 "0" 是 0。
type Duration time.Duration

// UnmarshalJSON 解析 time.ParseDuration 的格式。
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("時間長度要是字串: %w", err)
	}
	if s == "" || s == "0" {
		*d = 0
		return nil
	}
	v, err := time.ParseDuration(s)
	if err != nil || v < 0 {
		return fmt.Errorf("時間長度 %q: %w", s, ErrPlan)
	}
	*d = Duration(v)
	return nil
}

// MarshalJSON 輸出 time.Duration 的字串。
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String()) //nolint:wrapcheck // 字串編碼不會失敗
}

// LoadPlan 嚴格解析計畫檔：不認得的欄位、別款遊戲、不合理的數值都拒絕，不默默用預設值跑。
func LoadPlan(r io.Reader) (*Plan, error) {
	b, err := io.ReadAll(io.LimitReader(r, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("讀計畫檔: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var p Plan
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("解析計畫檔: %w: %w", ErrPlan, err)
	}
	return &p, p.validate()
}

func (p *Plan) validate() error {
	switch {
	case p.Plan != PlanVersion:
		return fmt.Errorf("plan 版本 %d，本程式只認 %d: %w", p.Plan, PlanVersion, ErrPlan)
	case p.Game != GameID:
		return fmt.Errorf("計畫檔是 %q 的，不是 %s: %w", p.Game, GameID, ErrPlan)
	case p.Duration <= 0:
		return fmt.Errorf("duration 要大於 0: %w", ErrPlan)
	case len(p.Bots) == 0:
		return fmt.Errorf("沒有 bot: %w", ErrPlan)
	}
	names := map[string]bool{}
	for i := range p.Bots {
		b := &p.Bots[i]
		if names[b.Name] {
			return fmt.Errorf("bot 名稱 %q 重複: %w", b.Name, ErrPlan)
		}
		names[b.Name] = true
		if err := b.validate(); err != nil {
			return fmt.Errorf("bot %q: %w", b.Name, err)
		}
	}
	return nil
}

// maxStakeUnits 是單注最多幾個押注單位：閒、莊的單局上限。
var maxStakeUnits = int(rules.Limit(rules.AreaPlayer) / rules.Unit)

func (b *Bot) validate() error {
	n := len([]rune(b.Name))
	pl := &b.Play
	switch {
	case n < 1 || n > 16:
		return fmt.Errorf("名稱長度 %d 不在 1–16: %w", n, ErrPlan)
	case b.Population == "":
		return fmt.Errorf("沒有族群: %w", ErrPlan)
	case pl.BetChance < 0 || pl.BetChance > 100:
		return fmt.Errorf("bet_chance %d 不在 0–100: %w", pl.BetChance, ErrPlan)
	case pl.BetsPerRound[0] < 1 || pl.BetsPerRound[1] < pl.BetsPerRound[0] || pl.BetsPerRound[1] > 10:
		return fmt.Errorf("bets_per_round %v 不合理（1–10）: %w", pl.BetsPerRound, ErrPlan)
	case pl.StakeUnits[0] < 1 || pl.StakeUnits[1] < pl.StakeUnits[0] || pl.StakeUnits[1] > maxStakeUnits:
		return fmt.Errorf("stake_units %v 不合理（1–%d）: %w", pl.StakeUnits, maxStakeUnits, ErrPlan)
	case b.Network.SendDelayMs[0] < 0 || b.Network.SendDelayMs[1] < b.Network.SendDelayMs[0] || b.Network.SendDelayMs[1] > 5000:
		return fmt.Errorf("送出延遲 %v 不合理（0–5000 毫秒、下限不大於上限）: %w", b.Network.SendDelayMs, ErrPlan)
	case len(pl.Attacks) > 0 && (b.Malicious == nil || b.Malicious.Every <= 0):
		return fmt.Errorf("列了不合法輸入卻沒給 malicious.every: %w", ErrPlan)
	case b.Malicious != nil && len(pl.Attacks) == 0:
		return fmt.Errorf("惡意族群沒有列 attacks: %w", ErrPlan)
	}
	sum := 0
	for name, w := range pl.Areas {
		if _, ok := areaNames[name]; !ok || w < 0 {
			return fmt.Errorf("areas 的 %q 不是 player、banker、tie，或權重是負的: %w", name, ErrPlan)
		}
		sum += w
	}
	if sum != 100 {
		return fmt.Errorf("areas 的權重加起來是 %d，要是 100: %w", sum, ErrPlan)
	}
	for _, a := range pl.Attacks {
		if !slices.Contains(knownAttacks, a) {
			return fmt.Errorf("不認得的不合法輸入 %q（可用 %v）: %w", a, knownAttacks, ErrPlan)
		}
	}
	return nil
}
