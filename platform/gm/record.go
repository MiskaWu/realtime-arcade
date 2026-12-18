package gm

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"
)

// Outcome 是一道指令的結果。
type Outcome string

// 四種結果：前三種是一道指令最後的結果，OutcomeApplying 只出現在意圖紀錄、不會回給呼叫端。
const (
	OutcomeDone     Outcome = "done"     // 生效了
	OutcomePending  Outcome = "pending"  // 成為待核准的申請
	OutcomeRefused  Outcome = "refused"  // 沒有生效，原因在 Code
	OutcomeApplying Outcome = "applying" // 決定要記帳、帳本的結果還沒寫進來：同一個指令編號的下一筆紀錄是結果
)

// Event 是一筆紀錄對它所屬的申請發生了什麼；申請的狀態只由這些事件推出來（request.go）。
type Event string

// 申請的事件。
const (
	EventCreated   Event = "created"   // 提出
	EventApproving Event = "approving" // 核准了，正在記帳（核准的意圖紀錄）
	EventApproved  Event = "approved"  // 核准並套用
	EventRejected  Event = "rejected"  // 駁回
	EventFailed    Event = "failed"    // 核准了，套用時被拒（例如玩家餘額不足）
	EventExpired   Event = "expired"   // 過了有效期限才有人來決定
)

// Input 是指令的內容。同一個指令編號再送一次時，內容要和第一次完全相同才算重送。
type Input struct {
	Game    GameID    `json:"game,omitempty"`
	Player  PlayerID  `json:"player,omitempty"`
	Amount  int64     `json:"amount,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Request RequestID `json:"request,omitempty"`
	// 查局紀錄的範圍或局號（ADR-0005 決策 11）；只有查詢紀錄有，雜湊只在有值時才算進去。
	From   string  `json:"from,omitempty"`
	To     string  `json:"to,omitempty"`
	Before string  `json:"before,omitempty"`
	Match  MatchID `json:"match,omitempty"`
}

// Record 是一筆稽核紀錄，前後以雜湊串起來（Chain）。不記帳的指令一道一筆（成為申請、被拒、駁回）；要記帳的指令兩筆：
// 先寫意圖（Outcome 為 OutcomeApplying，帶交易鍵），記完帳再寫結果。兩筆之間中斷時，用同一個編號重送照意圖完成（Service.Do）。
type Record struct {
	Seq       uint64     `json:"seq"`
	At        time.Time  `json:"at"`
	Actor     OperatorID `json:"actor"`
	Roles     []Role     `json:"roles"`
	Demo      bool       `json:"demo,omitempty"` // 示範身分做的（只在本機與預備環境）
	Command   CommandID  `json:"command"`
	Action    Action     `json:"action"`
	Input     Input      `json:"input"`
	Outcome   Outcome    `json:"outcome"`
	Code      Code       `json:"code,omitempty"`
	Request   RequestID  `json:"request,omitempty"` // 提出或決定的申請
	Event     Event      `json:"event,omitempty"`
	EffectKey string     `json:"effect,omitempty"`    // 副作用的鍵：帳本的交易鍵或遊戲控制的鍵
	Pin       string     `json:"pin,omitempty"`       // 意圖才有：寫到分位子的帳本時，寫入前取得的位子標記（Pinner），重送帶同一個
	ExpiresAt time.Time  `json:"expires_at,omitzero"` // 提出申請的紀錄才有：申請的有效期限，提出時就定下
	Note      string     `json:"note,omitempty"`      // 查帳結案寫下的結果才有：查了哪裡、哪張工單（ADR-0005 決策 12）
	Prev      string     `json:"prev"`
	Hash      string     `json:"hash"`
}

// Chain 把 r 接在雜湊為 prev 的紀錄後面：填好 Prev 與 Hash。稽核紀錄的實作在 Append 時呼叫它。
func Chain(prev string, r Record) Record {
	r.Prev, r.Hash = prev, ""
	r.Hash = digest(r)
	return r
}

// VerifyChain 核對一段從第一筆開始、沒有過濾的稽核紀錄：序號從 1 連續、每一筆的 Prev 是前一筆的 Hash、Hash 是它內容的雜湊。
// 任何一筆被改過、刪掉或插入，這裡都會報錯。
func VerifyChain(rs []Record) error {
	prev := ""
	for i, r := range rs {
		if r.Seq != uint64(i)+1 {
			return fmt.Errorf("第 %d 筆的序號是 %d：%w", i+1, r.Seq, ErrCorrupt)
		}
		if r.Prev != prev {
			return fmt.Errorf("第 %d 筆接的不是前一筆：%w", r.Seq, ErrCorrupt)
		}
		if want := Chain(prev, r).Hash; r.Hash != want {
			return fmt.Errorf("第 %d 筆的內容和雜湊不符：%w", r.Seq, ErrCorrupt)
		}
		prev = r.Hash
	}
	return nil
}

// digest 是紀錄除了 Hash 以外每個欄位的 SHA-256。每個欄位先寫長度再寫內容，所以不同的內容不會拼成同一串；
// 時間取到微秒（服務寫入前已經截到微秒），和時區無關。新增欄位要加進來，TestDigestCoversEveryField 會抓漏。
func digest(r Record) string {
	h := sha256.New()
	put := func(s string) {
		var n [binary.MaxVarintLen64]byte
		h.Write(n[:binary.PutUvarint(n[:], uint64(len(s)))])
		h.Write([]byte(s))
	}
	put(strconv.FormatUint(r.Seq, 10))
	put(strconv.FormatInt(r.At.UnixMicro(), 10))
	put(string(r.Actor))
	put(strconv.Itoa(len(r.Roles)))
	for _, role := range r.Roles {
		put(string(role))
	}
	put(strconv.FormatBool(r.Demo))
	put(string(r.Command))
	put(string(r.Action))
	put(string(r.Input.Game))
	put(string(r.Input.Player))
	put(strconv.FormatInt(r.Input.Amount, 10))
	put(r.Input.Reason)
	put(string(r.Input.Request))
	// 查詢的欄位在 2026-12 才加：只在有值時連同名稱寫進去，之前的紀錄雜湊不變（TestOldRecordHashesUnchanged）。
	for _, f := range [...]struct{ name, v string }{{"from", r.Input.From}, {"to", r.Input.To}, {"before", r.Input.Before}, {"match", string(r.Input.Match)}} {
		if f.v != "" {
			put(f.name)
			put(f.v)
		}
	}
	put(string(r.Outcome))
	put(string(r.Code))
	put(string(r.Request))
	put(string(r.Event))
	put(r.EffectKey)
	put(r.Pin)
	put(strconv.FormatInt(r.ExpiresAt.UnixMicro(), 10))
	// 查帳結案的備註在 2026-12 才加：和查詢的欄位一樣只在有值時寫進去，之前的紀錄雜湊不變。
	if r.Note != "" {
		put("note")
		put(r.Note)
	}
	put(r.Prev)
	return hex.EncodeToString(h.Sum(nil))
}
