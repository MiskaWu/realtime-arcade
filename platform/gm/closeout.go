package gm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Finding 是查帳查到的結果：遊戲那邊的帳上有沒有這筆意圖的交易鍵。
type Finding string

// 查帳只有兩種結果。
const (
	FoundApplied    Finding = "applied"     // 帳上有：當成生效
	FoundNotApplied Finding = "not_applied" // 帳上沒有：當成沒生效，結果是被拒（not_applied）
)

// CloseOut 是查帳結案的內容（ADR-0005 決策 12）：哪一道懸著的指令、查到的結果、查了哪裡（必填）。
type CloseOut struct {
	Command CommandID
	Found   Finding
	Note    string
}

func (c CloseOut) check() error {
	if !ValidID(string(c.Command)) {
		return fmt.Errorf("結案 %q：%w", c.Command, ErrInvalid)
	}
	if c.Found != FoundApplied && c.Found != FoundNotApplied {
		return fmt.Errorf("查到的結果 %q：%w", c.Found, ErrInvalid)
	}
	if err := checkText(c.Note, true); err != nil {
		return fmt.Errorf("結案的備註：%w", err)
	}
	return nil
}

// CloseOut 由核准人替一筆懸著的意圖寫下結果（ADR-0005 決策 12）：遊戲換了位子或重開過，重送與接手都只會拿到
// ErrTargetChanged，帳到底記了沒，GM 自己查不出來，要有人查過遊戲那邊的帳。
//
// 先照原意圖再送一次（和 TakeOver 一樣）：送成了、或遊戲給了確定的拒絕，就照常寫結果，不收人查到的；
// 遊戲連不上這類「再送就可能完成」的錯，照原樣回，不結；只有這次也回 ErrTargetChanged，才照查到的寫結果，不碰帳本。
// 已生效寫成生效（核准的申請變成已核准）；沒生效寫成被拒（not_applied，申請變成套用失敗，要補就另提一筆）。
// 結果紀錄的編號、動作與內容都是原本的，帳號是結案的人，Note 是他的備註，照樣接進雜湊鏈。
//
// 寫下意圖的人自己不能結案：結案的人替別人的決定寫下結果，要是另一個人。已經有結果時回那個結果（Replay）。
func (s *Service) CloseOut(ctx context.Context, a Actor, c CloseOut) (Result, error) {
	if err := authorize(a, ActionCloseOut); err != nil {
		return Result{}, err
	}
	if err := c.check(); err != nil {
		return Result{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, err := s.own(a).List(ctx, Filter{Command: c.Command})
	if err != nil {
		return Result{}, fmt.Errorf("查指令 %q 的紀錄：%w", c.Command, err)
	}
	switch {
	case len(rs) == 0 || rs[0].Outcome != OutcomeApplying:
		return Result{}, fmt.Errorf("結案 %q：%w", c.Command, ErrNoIntent)
	case rs[0].Actor == a.ID:
		return Result{}, fmt.Errorf("結案 %q：%w", c.Command, ErrOwnIntent)
	case len(rs) > 1:
		return resultOf(rs[len(rs)-1], true)
	}
	intent := rs[0]
	x := &execution{Service: s, actor: a, now: s.clock.Now().UTC().Truncate(time.Microsecond)}
	res, err := x.finish(ctx, intent)
	if !errors.Is(err, ErrTargetChanged) {
		return res, err
	}
	v := verdict{outcome: OutcomeDone, effect: intent.EffectKey}
	if c.Found == FoundNotApplied {
		v = refused(ErrNotApplied)
	}
	if intent.Action == ActionApprove {
		v.request, v.event = intent.Request, appliedEvents[v.outcome]
	}
	r := x.record(intent.Command, intent.Action, intent.Input, v)
	r.Note = c.Note
	rec, err := x.own(a).Append(ctx, r)
	if errors.Is(err, ErrDuplicateCommand) {
		return x.finished(ctx, intent.Command)
	}
	if err != nil {
		return Result{}, fmt.Errorf("寫指令 %q 的結案結果：%w", intent.Command, err)
	}
	return resultOf(rec, false)
}
