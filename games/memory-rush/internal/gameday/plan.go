// Package gameday 是搶記憶體的演練 bot：照劇本展開的 bot 清單（tools/gameday 產生的計畫檔）上線，
// 每個 bot 只看自己座位的事件記總帳，結束後和伺服器落庫的 match_players 逐局逐座位對帳。
// 格式與欄位說明：tools/gameday/README.md。
package gameday

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// GameID 是計畫檔裡這款遊戲的名字。
const GameID = "memory-rush"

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

// Play 是族群在搶記憶體的玩法：押注與開火間隔（tick，20 Hz），惡意族群另列要送的不合法輸入。
type Play struct {
	Bet     uint32   `json:"bet"`
	MinGap  uint32   `json:"min_gap"`
	MaxGap  uint32   `json:"max_gap"`
	Attacks []Attack `json:"attacks"`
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

// 搶記憶體的不合法輸入：伺服器都要拒絕（FireRejected）或關線（garbage），帳不受影響。
const (
	AttackInvalidBet Attack = "invalid_bet" // 押注不是 1、2、5
	AttackBadAngle   Attack = "bad_angle"   // 角度超出座位的合法範圍
	AttackStaleSeq   Attack = "stale_seq"   // 重用已確認過的序號
	AttackGarbage    Attack = "garbage"     // 解不開的位元組：伺服器關線，bot 重連
)

var knownAttacks = []Attack{AttackInvalidBet, AttackBadAngle, AttackStaleSeq, AttackGarbage}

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

func (b *Bot) validate() error {
	n := len([]rune(b.Name))
	switch {
	case n < 1 || n > 16: // players.name 的長度限制
		return fmt.Errorf("名稱長度 %d 不在 1–16: %w", n, ErrPlan)
	case b.Population == "":
		return fmt.Errorf("沒有族群: %w", ErrPlan)
	case !rules.ValidBet(b.Play.Bet):
		return fmt.Errorf("押注 %d 不是 1、2、5: %w", b.Play.Bet, ErrPlan)
	case b.Play.MinGap < rules.FireCooldown || b.Play.MaxGap < b.Play.MinGap:
		return fmt.Errorf("開火間隔 %d–%d 不合理（下限是冷卻 %d tick）: %w", b.Play.MinGap, b.Play.MaxGap, rules.FireCooldown, ErrPlan)
	case b.Network.SendDelayMs[0] < 0 || b.Network.SendDelayMs[1] < b.Network.SendDelayMs[0] || b.Network.SendDelayMs[1] > 5000:
		return fmt.Errorf("送出延遲 %v 不合理（0–5000 毫秒、下限不大於上限）: %w", b.Network.SendDelayMs, ErrPlan)
	case len(b.Play.Attacks) > 0 && (b.Malicious == nil || b.Malicious.Every <= 0):
		return fmt.Errorf("列了不合法輸入卻沒給 malicious.every: %w", ErrPlan)
	case b.Malicious != nil && len(b.Play.Attacks) == 0:
		return fmt.Errorf("惡意族群沒有列 attacks: %w", ErrPlan)
	}
	for _, a := range b.Play.Attacks {
		if !slices.Contains(knownAttacks, a) {
			return fmt.Errorf("不認得的不合法輸入 %q（可用 %v）: %w", a, knownAttacks, ErrPlan)
		}
	}
	return nil
}
