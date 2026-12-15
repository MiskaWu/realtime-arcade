// Package gameday 是老虎機的演練 bot：照劇本展開的 bot 清單（tools/gameday 產生的計畫檔）各自登入、轉輪，
// 每個 bot 自己記總帳（開戶 5,000、每局的總押注與贏分），逐局核對伺服器回的結算前後餘額與序號，
// 結束時重連讀餘額與最近的局紀錄逐筆對，再換一次種子讓伺服器揭露種子、把每一局重算一遍。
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
)

// GameID 是計畫檔裡這款遊戲的名字。
const GameID = "slots"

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

// Play 是族群在老虎機的玩法：款式（空字串用預設款式 titles.Default）、會押的線注（要在款式的選項裡）、兩局之間隔多久（毫秒，含兩端）。
// 積分不夠押某個線注時改押付得起的較小線注；一個都付不起就不再轉。
type Play struct {
	Title    string   `json:"title"`
	LineBets []int64  `json:"line_bets"`
	GapMs    [2]int   `json:"gap_ms"`
	Attacks  []Attack `json:"attacks"`
}

// Network 是族群的網路狀況：上行訊息送出前的隨機延遲（毫秒，含兩端），以及每隔多久在送出一局之後、讀到結果之前斷線（0 不斷）。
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

// 老虎機的不合法輸入（game-rules §6、§11.3）：伺服器都要拒絕、重送要冪等、亂碼要關線，帳不受影響。
const (
	AttackBadLineBet    Attack = "bad_line_bet"   // 不在選項裡的線注
	AttackBadRoundID    Attack = "bad_round_id"   // 不是 UUID 的局號
	AttackBadCommit     Attack = "bad_commit"     // 期望的承諾不是目前種子期的
	AttackConflict      Attack = "conflict"       // 上一局的局號配不同的線注：ROUND_ID_CONFLICT
	AttackReplay        Attack = "replay"         // 原樣重送上一局：只能拿回同一個結果，不能再結算一次
	AttackTrimmedReplay Attack = "trimmed_replay" // 原樣重送已修剪的舊局號（記憶體儲存只留最近 50 局）：ROUND_ID_CONFLICT，不算成功
	AttackUnseen        Attack = "unseen"         // 上一局還沒確認就開新局：UNSEEN_RESULTS
	AttackGarbage       Attack = "garbage"        // 解不開的位元組：伺服器關線，bot 重連
)

var knownAttacks = []Attack{
	AttackBadLineBet, AttackBadRoundID, AttackBadCommit, AttackConflict, AttackReplay, AttackTrimmedReplay, AttackUnseen, AttackGarbage,
}

// gapLimitsMs 是兩局間隔的範圍：下限照連線的速率上限（每秒 10 則，一局連確認是 2 則），上限一分鐘。
var gapLimitsMs = [2]int{250, 60_000}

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
// 線注與款式要對照款式資料，在 Run 開始時檢查（validateTitles）。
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
	if err := p.validate(); err != nil {
		return nil, err
	}
	if _, err := newCatalog(&p); err != nil {
		return nil, err
	}
	return &p, nil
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
	pl := &b.Play
	switch {
	case n < 1 || n > 32:
		return fmt.Errorf("名稱長度 %d 不在 1–32: %w", n, ErrPlan)
	case b.Population == "":
		return fmt.Errorf("沒有族群: %w", ErrPlan)
	case len(pl.LineBets) == 0:
		return fmt.Errorf("沒有 line_bets: %w", ErrPlan)
	case pl.GapMs[0] < gapLimitsMs[0] || pl.GapMs[1] < pl.GapMs[0] || pl.GapMs[1] > gapLimitsMs[1]:
		return fmt.Errorf("gap_ms %v 不合理（%d–%d 毫秒、下限不大於上限）: %w", pl.GapMs, gapLimitsMs[0], gapLimitsMs[1], ErrPlan)
	case b.Network.SendDelayMs[0] < 0 || b.Network.SendDelayMs[1] < b.Network.SendDelayMs[0] || b.Network.SendDelayMs[1] > 5000:
		return fmt.Errorf("送出延遲 %v 不合理（0–5000 毫秒、下限不大於上限）: %w", b.Network.SendDelayMs, ErrPlan)
	case len(pl.Attacks) > 0 && (b.Malicious == nil || b.Malicious.Every <= 0):
		return fmt.Errorf("列了不合法輸入卻沒給 malicious.every: %w", ErrPlan)
	case b.Malicious != nil && len(pl.Attacks) == 0:
		return fmt.Errorf("惡意族群沒有列 attacks: %w", ErrPlan)
	}
	for _, a := range pl.Attacks {
		if !slices.Contains(knownAttacks, a) {
			return fmt.Errorf("不認得的不合法輸入 %q（可用 %v）: %w", a, knownAttacks, ErrPlan)
		}
	}
	return nil
}
