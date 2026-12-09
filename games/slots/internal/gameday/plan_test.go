package gameday

import (
	"errors"
	"strings"
	"testing"
)

const okBot = `{"name": "gd-normal-1", "population": "normal", "seed": 1, "network": {}, "play": {"line_bets": [1, 5], "gap_ms": [800, 2000]}}`

func planWith(bots string) string {
	return `{"plan": 1, "game": "slots", "scenario": "t", "scenario_sha256": "x", "duration": "1m", "bots": [` + bots + `]}`
}

// 計畫檔嚴格解析：不合理的玩法、不認得的欄位或攻擊、不在款式選項裡的線注都拒絕，不默默用預設值跑。
func TestLoadPlan(t *testing.T) {
	cases := map[string]struct {
		plan string
		ok   bool
	}{
		"一般":         {planWith(okBot), true},
		"惡意族群":       {planWith(`{"name": "m", "population": "malicious", "seed": 2, "network": {}, "play": {"line_bets": [1], "gap_ms": [250, 400], "attacks": ["replay", "trimmed_replay", "garbage"]}, "malicious": {"every": "4s"}}`), true},
		"別款遊戲":       {strings.Replace(planWith(okBot), `"slots"`, `"baccarat"`, 1), false},
		"不認得的欄位":     {strings.Replace(planWith(okBot), `"gap_ms"`, `"bet": 1, "gap_ms"`, 1), false},
		"線注不在選項裡":    {strings.Replace(planWith(okBot), `[1, 5]`, `[3]`, 1), false},
		"款式不存在":      {strings.Replace(planWith(okBot), `"line_bets"`, `"title": "no-such-title", "line_bets"`, 1), false},
		"間隔低於速率上限":   {strings.Replace(planWith(okBot), `[800, 2000]`, `[100, 2000]`, 1), false},
		"間隔下限大於上限":   {strings.Replace(planWith(okBot), `[800, 2000]`, `[2000, 800]`, 1), false},
		"沒有線注":       {strings.Replace(planWith(okBot), `[1, 5]`, `[]`, 1), false},
		"不認得的攻擊":     {planWith(`{"name": "m", "population": "malicious", "seed": 2, "network": {}, "play": {"line_bets": [1], "gap_ms": [250, 400], "attacks": ["nope"]}, "malicious": {"every": "4s"}}`), false},
		"有攻擊沒有間隔":    {planWith(`{"name": "m", "population": "malicious", "seed": 2, "network": {}, "play": {"line_bets": [1], "gap_ms": [250, 400], "attacks": ["replay"]}}`), false},
		"名稱重複":       {planWith(okBot + "," + okBot), false},
		"送出延遲上下限顛倒":  {strings.Replace(planWith(okBot), `"network": {}`, `"network": {"send_delay_ms": [400, 80]}`, 1), false},
		"沒有 bot":     {planWith(""), false},
		"duration 0": {strings.Replace(planWith(okBot), `"1m"`, `"0"`, 1), false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadPlan(strings.NewReader(c.plan))
			if c.ok && err != nil {
				t.Fatalf("應可用：%v", err)
			}
			if !c.ok && !errors.Is(err, ErrPlan) {
				t.Fatalf("應以 ErrPlan 拒絕，拿到 %v", err)
			}
		})
	}
}
