package gameday

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"
)

// ResultSchema 是各款演練 bot 共用的結果格式版本（tools/gameday/README.md「各款的結果」）。
const ResultSchema = 1

// maxExamples 是結果檔最多列幾筆對不上的例子。
const maxExamples = 20

// Result 是一款遊戲的演練結果：對帳數字、惡意輸入、重連與錯誤。tools/gameday 把各款的結果合成一份結果檔。
type Result struct {
	Schema         int            `json:"schema"`
	Game           string         `json:"game"`
	Scenario       string         `json:"scenario"`
	ScenarioSHA256 string         `json:"scenario_sha256"`
	ServerSource   string         `json:"server_source"` // 伺服器那一側的帳從哪裡讀
	StartedAt      string         `json:"started_at"`
	EndedAt        string         `json:"ended_at"`
	Bots           int            `json:"bots"`
	Populations    map[string]int `json:"populations"`
	Rounds         int            `json:"rounds"` // bot 參與的不同局數

	Rows            int    `json:"rows"`                  // 對過的帳列數
	Mismatched      int    `json:"mismatched_rows"`       // 數字對不上的列
	DiffPoints      uint64 `json:"diff_points"`           // 對不上的積分絕對值總和
	Duplicates      int    `json:"duplicate_settlements"` // 同一個鍵在伺服器有不只一筆結算
	MissingOnServer int    `json:"missing_on_server"`     // bot 記了、伺服器沒有
	MissingOnBot    int    `json:"missing_on_bot"`        // 伺服器有、bot 沒記
	Unverified      int    `json:"unverified_rows"`       // bot 沒打完、沒辦法對的列
	GapRebases      int    `json:"gap_rebases"`           // 重連時以快照補上斷線期間的帳的次數
	SnapshotRebases int    `json:"snapshot_rebases"`      // 同一條連線上快照和 bot 的帳不同、改用伺服器數字的次數（每次都算對不上，必須是 0）
	SnapshotChecks  int    `json:"snapshot_checks"`       // 比過的快照則數
	Unconserved     int    `json:"unconserved_rows"`      // 不守恆的列（bot 與伺服器各自算）：籌碼 + 在途押注 + 已結算押注 − 派彩 ≠ 開局籌碼

	Wagered  uint64  `json:"wagered"`
	Returned uint64  `json:"returned"`
	RTP      float64 `json:"rtp"` // 實際 RTP = returned / wagered；沒有押注時是 0

	Malicious  MaliciousStats `json:"malicious"`
	Reconnects int            `json:"reconnects"`
	Ack        Latency        `json:"ack_ms"` // 上行到伺服器回覆（BulletFired 或 FireRejected）的時間
	Errors     map[string]int `json:"errors"`
	Examples   []Mismatch     `json:"examples"`

	OK      bool   `json:"ok"`
	Verdict string `json:"verdict"`
}

// MaliciousStats 是惡意輸入的結果：送出、被拒、被關線、被接受（被接受就是伺服器的漏洞）；
// 沒有回覆的是連線在回覆前就結束（例如剛好局終），沒有看到被接受，也沒有看到被拒。
type MaliciousStats struct {
	Sent       int `json:"sent"`
	Rejected   int `json:"rejected"`
	Closed     int `json:"closed"`
	Accepted   int `json:"accepted"`
	Unanswered int `json:"unanswered"`
	// Kinds 是各種不合法輸入送出的則數。
	Kinds map[string]int `json:"kinds,omitempty"`
}

// Latency 是毫秒的分位數。
type Latency struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

// Mismatch 是一筆對不上的例子。
type Mismatch struct {
	Bot    string `json:"bot"`
	Key    string `json:"key"`
	What   string `json:"what"`
	BotV   int64  `json:"bot_value"`
	Server int64  `json:"server_value"`
}

func latency(ds []time.Duration) Latency {
	if len(ds) == 0 {
		return Latency{}
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	at := func(q float64) float64 {
		i := int(math.Ceil(q*float64(len(s)))) - 1
		return float64(s[max(i, 0)].Microseconds()) / 1000
	}
	return Latency{N: len(s), P50: at(0.50), P99: at(0.99), Max: float64(s[len(s)-1].Microseconds()) / 1000}
}

// finish 填 RTP、判定與一句話的結論。判定通過要：有對到帳、每一項差異都是 0、惡意輸入沒有被接受、bot 沒有錯誤。
func (r *Result) finish() {
	if r.Wagered > 0 {
		r.RTP = math.Round(float64(r.Returned)/float64(r.Wagered)*1e6) / 1e6
	}
	slices.SortFunc(r.Examples, func(a, b Mismatch) int { return cmp.Or(cmp.Compare(a.Bot, b.Bot), cmp.Compare(a.Key, b.Key)) })
	if len(r.Examples) > maxExamples {
		r.Examples = r.Examples[:maxExamples]
	}
	problems := []struct {
		n    int
		what string
	}{
		{r.Mismatched, "對不上的列"},
		{int(min(r.DiffPoints, math.MaxInt32)), "分差額"},
		{r.SnapshotRebases, "則快照和 bot 照事件記的帳不同"},
		{r.Unconserved, "不守恆的列"},
		{r.Duplicates, "重複結算"},
		{r.MissingOnServer, "伺服器少記"},
		{r.MissingOnBot, "bot 少記"},
		{r.Unverified, "沒打完、沒對到的列"},
		{r.Malicious.Accepted, "被接受的惡意輸入"},
		{len(r.Errors), "種 bot 錯誤"},
	}
	r.OK = r.Rows > 0
	r.Verdict = fmt.Sprintf("%s：對了 %d 列（另比了 %d 則快照），差額 %d，重複結算 %d", r.Game, r.Rows, r.SnapshotChecks, r.DiffPoints, r.Duplicates)
	if r.Rows == 0 {
		r.Verdict += "；一列都沒有對到"
	}
	for _, p := range problems {
		if p.n > 0 {
			r.OK = false
			r.Verdict += fmt.Sprintf("；%d %s", p.n, p.what)
		}
	}
}
