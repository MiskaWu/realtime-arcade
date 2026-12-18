package gm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// 接手的錯：都沒有寫稽核紀錄，意圖照舊留著。
var (
	ErrNoIntent  = errors.New("這個編號沒有等著完成的意圖")
	ErrOwnIntent = errors.New("自己的意圖用原本的編號重送，不用接手")
)

// TakeOver 由另一位核准人完成別人懸著的意圖（ADR-0005 決策 10）：id 是原本的指令編號，照原意圖記帳、補寫結果。
// 結果紀錄的編號、動作與內容都是原本的，帳號是接手的人。只完成已經寫下的決定，不重新判斷額度、權限與申請狀態；
// 帳本照交易鍵冪等，原帳號之後再重送也只生效一次。已經有結果時回那個結果（Replay），不再做任何事。
//
// 只找得到自己那一份稽核紀錄裡的意圖：示範與正式互相接不了手。原帳號是不是真的停用，服務不知道，由登入那一層擋。
func (s *Service) TakeOver(ctx context.Context, a Actor, id CommandID) (Result, error) {
	if err := authorize(a, ActionTakeOver); err != nil {
		return Result{}, err
	}
	if !ValidID(string(id)) {
		return Result{}, fmt.Errorf("接手 %q：%w", id, ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, err := s.own(a).List(ctx, Filter{Command: id})
	if err != nil {
		return Result{}, fmt.Errorf("查指令 %q 的紀錄：%w", id, err)
	}
	switch {
	case len(rs) == 0 || rs[0].Outcome != OutcomeApplying:
		return Result{}, fmt.Errorf("接手 %q：%w", id, ErrNoIntent)
	case rs[0].Actor == a.ID:
		return Result{}, fmt.Errorf("接手 %q：%w", id, ErrOwnIntent)
	case len(rs) > 1:
		return resultOf(rs[len(rs)-1], true)
	}
	x := &execution{Service: s, actor: a, now: s.clock.Now().UTC().Truncate(time.Microsecond)}
	return x.finish(ctx, rs[0])
}
