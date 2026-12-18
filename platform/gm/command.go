package gm

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxText 是原因與備註的上限（位元組；中文一字三個位元組，約 166 字）。原因會寫進帳本的附註，所以與 MaxNoteBytes 相同。
const MaxText = MaxNoteBytes

// Command 是一道寫入指令。具體的指令是本檔的幾個型別：每一個自己知道內容怎麼驗、怎麼執行；
// 新增一種指令就是加一個型別，Service.Do 不必改。
type Command interface {
	header() (CommandID, Action, Input)
	// check 驗內容；不合規定回 ErrInvalid，不寫紀錄。
	check(p Policy) error
	// run 在權限與寫入開關都過了之後做決定，不做副作用：要記帳的回 OutcomeApplying 與交易鍵（意圖），由 effects 照意圖記帳。
	run(ctx context.Context, x *execution) verdict
}

// verdict 是一個決定或一個副作用的結果，寫進稽核紀錄。err 不是 nil 代表結果不明（例如帳本逾時）：不寫紀錄，呼叫端用同一個編號重送。
type verdict struct {
	outcome Outcome
	code    Code
	request RequestID
	event   Event
	effect  string
	expires time.Time // 提出申請時：申請的有效期限
	game    GameID    // 意圖（OutcomeApplying）要記帳的那一款：服務照它向分位子的帳本取標記
	pin     string    // 意圖的位子標記，寫意圖之前由服務填（Service.Do）
	err     error
}

func refused(err error) verdict {
	c, ok := codeOf(err)
	if !ok {
		return verdict{err: err}
	}
	return verdict{outcome: OutcomeRefused, code: c}
}

// Adjust 是積分調整：Amount 正數加、負數扣。同一個帳號在 AdjustWindow 內對同一位玩家、同一款遊戲直接生效的調整，
// 連這一筆（都取絕對值）合計超過門檻時成為申請，等另一個人核准；否則直接記帳。累計是為了讓拆單繞不過門檻。
type Adjust struct {
	ID     CommandID
	Game   GameID
	Player PlayerID
	Amount int64
	Reason string // 必填
}

func (c Adjust) header() (CommandID, Action, Input) {
	return c.ID, ActionAdjust, Input{Game: c.Game, Player: c.Player, Amount: c.Amount, Reason: c.Reason}
}

func (c Adjust) check(p Policy) error {
	switch {
	case !slices.Contains(p.Games, c.Game):
		return fmt.Errorf("不認得遊戲 %q：%w", c.Game, ErrInvalid)
	case !ValidID(string(c.Player)):
		return fmt.Errorf("玩家 %q：%w", c.Player, ErrInvalid)
	case c.Amount == 0 || c.Amount > p.AdjustLimit || c.Amount < -p.AdjustLimit:
		return fmt.Errorf("調整 %d 要在 ±%d 以內且不是 0：%w", c.Amount, p.AdjustLimit, ErrInvalid)
	}
	return checkText(c.Reason, true)
}

func (c Adjust) run(ctx context.Context, x *execution) verdict {
	if slices.Contains(x.policy.NoPoints, c.Game) {
		return refused(ErrNotAdjustable)
	}
	if x.demoBlocked(c.Game) {
		return refused(ErrDemoGame)
	}
	used, err := x.usedQuota(ctx, c.Game, c.Player)
	if err != nil {
		return verdict{err: err}
	}
	if abs(c.Amount) > x.policy.AdjustThreshold-used {
		return verdict{outcome: OutcomePending, request: RequestID(c.ID), event: EventCreated, expires: x.now.Add(x.policy.RequestTTL)}
	}
	return verdict{outcome: OutcomeApplying, effect: effectKey(x.actor.Demo, string(c.ID)), game: c.Game}
}

// Approve 核准一筆別人提出的申請，並立刻套用。先寫核准的意圖（申請變成套用中），再照意圖套用。
type Approve struct {
	ID      CommandID
	Request RequestID
	Note    string // 選填
}

func (c Approve) header() (CommandID, Action, Input) {
	return c.ID, ActionApprove, Input{Request: c.Request, Reason: c.Note}
}

func (c Approve) check(Policy) error {
	if !ValidID(string(c.Request)) {
		return fmt.Errorf("申請 %q：%w", c.Request, ErrInvalid)
	}
	return checkText(c.Note, false)
}

func (c Approve) run(ctx context.Context, x *execution) verdict {
	req, v, ok := x.decidable(ctx, c.Request)
	if !ok {
		return v
	}
	if _, ok := appliers[req.Action]; !ok {
		return verdict{err: fmt.Errorf("申請 %q 的動作 %q 沒有套用的方法：%w", req.ID, req.Action, ErrCorrupt)}
	}
	if _, ok := x.ledgers[req.Input.Game]; !ok {
		return withRequest(refused(ErrGameUnavailable), req.ID, "")
	}
	if x.demoBlocked(req.Input.Game) {
		return withRequest(refused(ErrDemoGame), req.ID, "")
	}
	return verdict{outcome: OutcomeApplying, request: req.ID, event: EventApproving, effect: effectKey(x.actor.Demo, string(req.ID)), game: req.Input.Game}
}

// Reject 駁回一筆申請；備註必填。和核准一樣，提出的人不能決定自己的申請（decidable）。
type Reject struct {
	ID      CommandID
	Request RequestID
	Note    string
}

func (c Reject) header() (CommandID, Action, Input) {
	return c.ID, ActionReject, Input{Request: c.Request, Reason: c.Note}
}

func (c Reject) check(Policy) error {
	if !ValidID(string(c.Request)) {
		return fmt.Errorf("申請 %q：%w", c.Request, ErrInvalid)
	}
	return checkText(c.Note, true)
}

func (c Reject) run(ctx context.Context, x *execution) verdict {
	req, v, ok := x.decidable(ctx, c.Request)
	if !ok {
		return v
	}
	if x.demoBlocked(req.Input.Game) {
		return withRequest(refused(ErrDemoGame), req.ID, "")
	}
	return verdict{outcome: OutcomeDone, request: req.ID, event: EventRejected}
}

// appliedEvents 是套用之後申請收到的事件：套用成功是核准；套用被拒（例如玩家餘額不足）申請就結束，要重新提出。
var appliedEvents = map[Outcome]Event{OutcomeDone: EventApproved, OutcomeRefused: EventFailed}

// appliers 是「核准之後怎麼套用」的註冊表：提出申請的動作 → 照核准的意圖套用的方法。
var appliers = map[Action]func(ctx context.Context, x *execution, r Request, intent Record) verdict{
	ActionAdjust: func(ctx context.Context, x *execution, r Request, intent Record) verdict {
		return x.post(ctx, intent.EffectKey, r.Input, intent.At, intent.Pin)
	},
}

// effects 是「意圖紀錄怎麼完成」的註冊表：寫意圖的動作 → 照意圖做副作用，回要寫進結果的樣子。
// 只讀意圖與不會變的紀錄（提出申請時的內容），不看現在的權限、額度與申請狀態（寫入開關由 finish 先擋）。
var effects = map[Action]func(ctx context.Context, x *execution, intent Record) verdict{
	ActionAdjust: func(ctx context.Context, x *execution, intent Record) verdict {
		return x.post(ctx, intent.EffectKey, intent.Input, intent.At, intent.Pin)
	},
	ActionApprove: func(ctx context.Context, x *execution, intent Record) verdict {
		all, _, err := x.requests(ctx, x.actor)
		if err != nil {
			return verdict{err: err}
		}
		req, err := approved(intent, all)
		if err != nil {
			return verdict{err: err}
		}
		apply, ok := appliers[req.Action]
		if !ok {
			return verdict{err: fmt.Errorf("申請 %q 的動作 %q 沒有套用的方法：%w", req.ID, req.Action, ErrCorrupt)}
		}
		v := apply(ctx, x, *req, intent)
		v.request, v.event = req.ID, appliedEvents[v.outcome]
		return v
	},
}

// approved 是核准的意圖套用的那筆申請。完成它（重送、接手）與列出它（Dangling）都從這裡找，畫面寫的和套用的是同一筆。
func approved(intent Record, all map[RequestID]*Request) (*Request, error) {
	req, ok := all[intent.Request]
	if !ok {
		return nil, fmt.Errorf("核准的意圖指向不存在的申請 %q：%w", intent.Request, ErrCorrupt)
	}
	return req, nil
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// ValidID 回答一個識別碼（玩家、指令、申請、GM 帳號、遊戲）合不合格式：1 到 128 個英數字或 ._:-，不含「/」與空白。
//
// 也不能只是「.」或「..」：局號會拼進往遊戲的路徑，url.PathEscape 不跳脫點，這兩個會被當成這一層與上一層（lessons L-1315）。
func ValidID(s string) bool { return s != "." && s != ".." && idPattern.MatchString(s) }

// checkText 驗原因與備註：合法的 UTF-8、不超過 MaxText 位元組、沒有控制字元與格式字元（例如反轉文字方向，會讓稽核紀錄顯示的和存的不一樣）；required 時去掉空白後不能是空的。
func checkText(s string, required bool) error {
	switch {
	case !utf8.ValidString(s):
		return fmt.Errorf("文字不是合法的 UTF-8：%w", ErrInvalid)
	case len(s) > MaxText:
		return fmt.Errorf("文字超過 %d 位元組：%w", MaxText, ErrInvalid)
	case strings.ContainsFunc(s, invisible):
		return fmt.Errorf("文字含控制字元或格式字元：%w", ErrInvalid)
	case required && strings.TrimSpace(s) == "":
		return fmt.Errorf("原因必填：%w", ErrInvalid)
	}
	return nil
}

// invisible 是不該出現在原因與備註裡的字元：控制字元與格式字元（Cf，含方向控制與零寬字元）。
// 行分隔與段落分隔（Zl、Zp）不屬於前兩類，但在 JSON 與日誌裡會換行，一起擋。
func invisible(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
}
