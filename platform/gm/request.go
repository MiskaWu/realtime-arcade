package gm

import (
	"fmt"
	"time"
)

// RequestState 是一筆申請的狀態。
type RequestState string

// 申請的狀態。
const (
	StatePending   RequestState = "pending"   // 等人核准
	StateApproving RequestState = "approving" // 核准了、正在記帳；記帳途中中斷時停在這裡，原本的核准人用同一個編號重送，或由另一位核准人接手，就會完成
	StateApproved  RequestState = "approved"  // 已核准並套用
	StateRejected  RequestState = "rejected"  // 已駁回
	StateFailed    RequestState = "failed"    // 核准了但套用時被拒，要重新提出
	StateExpired   RequestState = "expired"   // 過了有效期限沒有人決定
)

// transitions 是申請的狀態機：目前的狀態 × 事件 → 下一個狀態。表上沒有的組合代表稽核紀錄壞了。
// 狀態只由稽核紀錄裡的事件推出來，不另外存，所以畫面上的狀態和實際發生的事一定一致。
var transitions = map[RequestState]map[Event]RequestState{
	"": {EventCreated: StatePending},
	StatePending: {
		EventApproving: StateApproving,
		EventRejected:  StateRejected,
		EventExpired:   StateExpired,
	},
	StateApproving: {
		EventApproved: StateApproved,
		EventFailed:   StateFailed,
	},
}

// Request 是一筆申請現在的樣子。
type Request struct {
	ID        RequestID
	Action    Action // 提出它的動作
	Input     Input  // 提出時的內容
	Requester OperatorID
	CreatedAt time.Time
	ExpiresAt time.Time
	State     RequestState
	DecidedBy OperatorID // 核准、駁回或碰到期限的人
	DecidedAt time.Time
	Note      string     // 核准或駁回時寫的話
	TakenBy   OperatorID // 核准的人沒有完成、由別人接手完成時，是接手的人（Service.TakeOver）
	Demo      bool       // 示範身分提出的
}

// foldRequests 依序套用稽核紀錄裡的事件，推出每一筆申請的樣子；沒有事件的紀錄略過。
// 有效期限讀提出時寫進紀錄的那個值，之後改設定不會讓舊申請的期限變長或變短。
func foldRequests(rs []Record) (map[RequestID]*Request, []RequestID, error) {
	out := map[RequestID]*Request{}
	var order []RequestID
	for _, r := range rs {
		if r.Event == "" {
			continue
		}
		req, seen := out[r.Request]
		if !seen {
			req = &Request{ID: r.Request}
		}
		next, ok := transitions[req.State][r.Event]
		if !ok {
			return nil, nil, fmt.Errorf("申請 %q 在 %q 時收到 %q（第 %d 筆）：%w", r.Request, req.State, r.Event, r.Seq, ErrCorrupt)
		}
		switch {
		case r.Event == EventCreated:
			if !r.ExpiresAt.After(r.At) {
				return nil, nil, fmt.Errorf("申請 %q 的有效期限 %s 不在提出時間之後（第 %d 筆）：%w", r.Request, r.ExpiresAt, r.Seq, ErrCorrupt)
			}
			*req = Request{ID: r.Request, Action: r.Action, Input: r.Input, Requester: r.Actor, CreatedAt: r.At, ExpiresAt: r.ExpiresAt, Demo: r.Demo}
			out[r.Request] = req
			order = append(order, r.Request)
		case req.State == StatePending:
			req.DecidedBy, req.DecidedAt, req.Note = r.Actor, r.At, r.Input.Reason
		case r.Actor != req.DecidedBy: // 決定的人不變，套用由別人接手完成
			req.TakenBy = r.Actor
		}
		req.State = next
	}
	return out, order, nil
}

// StateAt 是 now 這個時刻看到的狀態：還在等核准、但已經過了期限的申請算過期（只是顯示，不寫紀錄）。
func (r Request) StateAt(now time.Time) RequestState {
	if r.State == StatePending && !now.Before(r.ExpiresAt) {
		return StateExpired
	}
	return r.State
}
