package gm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Clock 是時間來源；正式的實作在 cmd，測試注入假的。
type Clock interface {
	Now() time.Time
}

// Policy 是服務的規定，由設定給。
type Policy struct {
	Games           []GameID      // 認得的遊戲
	AdjustThreshold int64         // 同一個 GM 帳號對同一位玩家、同一款遊戲，AdjustWindow 內直接生效的調整（取絕對值）合計不能超過它；超過的那一筆成為申請
	AdjustWindow    time.Duration // 累計門檻的時間範圍
	AdjustLimit     int64         // 一筆調整的絕對值上限
	RequestTTL      time.Duration // 申請多久沒人決定就失效
	Writes          bool          // false 時一切寫入動作都拒絕（正式環境）
}

// MaxAdjustLimit 是 AdjustLimit 能設的最大值：遠小於 int64 的範圍，加總不會溢位。
const MaxAdjustLimit = 1_000_000_000_000

// Deps 是服務用到的連接埠。
type Deps struct {
	Ledgers map[GameID]Ledger // 每款遊戲一本帳；Policy.Games 的每一款都要有
	Rounds  map[GameID]Rounds // 每款遊戲的局紀錄；Policy.Games 的每一款都要有
	Audit   Audit
	Clock   Clock
}

// Actor 是發出請求的 GM 帳號與它的角色（由登入那一層給，服務不信任其他來源）。
type Actor struct {
	ID    OperatorID
	Roles []Role
}

// Result 是一道指令的結果；被拒時另外回錯誤。
type Result struct {
	Command   CommandID
	Outcome   Outcome
	Code      Code
	Request   RequestID
	EffectKey string
	Seq       uint64 // 稽核紀錄的序號
	Replay    bool   // 這個編號之前已經處理過，這次沒有再做任何事
}

// Service 是 GM 後台的服務。寫入一次只處理一道指令（一把鎖），讀取不用鎖。
type Service struct {
	mu      sync.Mutex
	policy  Policy
	ledgers map[GameID]Ledger
	rounds  map[GameID]Rounds
	audit   Audit
	clock   Clock
}

// New 檢查規定與連接埠後建立服務。
func New(p Policy, d Deps) (*Service, error) {
	if d.Audit == nil || d.Clock == nil {
		return nil, fmt.Errorf("連接埠沒接齊：%w", ErrInvalid)
	}
	if len(p.Games) == 0 || slices.ContainsFunc(p.Games, func(g GameID) bool { return !ValidID(string(g)) }) {
		return nil, fmt.Errorf("遊戲清單 %v：%w", p.Games, ErrInvalid)
	}
	ledgers := make(map[GameID]Ledger, len(p.Games))
	for _, g := range p.Games {
		if d.Ledgers[g] == nil {
			return nil, fmt.Errorf("%s 沒有接帳本：%w", g, ErrInvalid)
		}
		ledgers[g] = d.Ledgers[g]
	}
	rounds := make(map[GameID]Rounds, len(p.Games))
	for _, g := range p.Games {
		if d.Rounds[g] == nil {
			return nil, fmt.Errorf("%s 沒有接局紀錄：%w", g, ErrInvalid)
		}
		rounds[g] = d.Rounds[g]
	}
	if p.AdjustThreshold < 0 || p.AdjustLimit <= p.AdjustThreshold || p.AdjustLimit > MaxAdjustLimit || p.AdjustWindow <= 0 || p.RequestTTL <= 0 {
		return nil, fmt.Errorf("門檻 %d、時間範圍 %s、上限 %d、有效期限 %s：%w", p.AdjustThreshold, p.AdjustWindow, p.AdjustLimit, p.RequestTTL, ErrInvalid)
	}
	p.Games = slices.Clone(p.Games)
	return &Service{policy: p, ledgers: ledgers, rounds: rounds, audit: d.Audit, clock: d.Clock}, nil
}

// Do 執行一道寫入指令，一道指令只寫一筆稽核紀錄：
//
//  1. 內容不合規定回 ErrInvalid，不寫紀錄、不用掉編號。
//  2. 這個編號已經有紀錄：同一個帳號送同樣的內容，回第一次的結果（Replay 為 true），不再做任何事；否則回 ErrKeyConflict。
//  3. 權限表不允許回 ErrForbidden；環境關閉寫入回 ErrWritesDisabled。這兩種也寫紀錄。
//  4. 執行指令，寫紀錄。帳本與遊戲的副作用都以指令或申請的編號為鍵，寫紀錄前中斷的話，用同一個編號重送不會生效第二次。
func (s *Service) Do(ctx context.Context, a Actor, c Command) (Result, error) {
	id, action, in := c.header()
	if !ValidID(string(a.ID)) || !ValidID(string(id)) {
		return Result{}, fmt.Errorf("帳號 %q 的指令 %q：%w", a.ID, id, ErrInvalid)
	}
	if err := CheckRoles(a.Roles); err != nil {
		return Result{}, fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrInvalid, err)
	}
	if err := c.check(s.policy); err != nil {
		return Result{}, fmt.Errorf("指令 %q：%w", id, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prior, err := s.audit.List(ctx, Filter{Command: id})
	if err != nil {
		return Result{}, fmt.Errorf("查指令 %q 的紀錄：%w", id, err)
	}
	if len(prior) > 0 {
		p := prior[0]
		if p.Actor != a.ID || p.Action != action || p.Input != in {
			return Result{}, fmt.Errorf("指令 %q：%w", id, ErrKeyConflict)
		}
		return resultOf(p, true)
	}
	x := &execution{Service: s, actor: a, now: s.clock.Now().UTC().Truncate(time.Microsecond)}
	v := x.decide(ctx, action, c)
	if v.err != nil {
		return Result{}, fmt.Errorf("指令 %q：%w", id, v.err)
	}
	rec, err := s.audit.Append(ctx, Record{
		At: x.now, Actor: a.ID, Roles: slices.Clone(a.Roles), Command: id, Action: action, Input: in,
		Outcome: v.outcome, Code: v.code, Request: v.request, Event: v.event, EffectKey: v.effect,
	})
	if err != nil {
		return Result{}, fmt.Errorf("寫指令 %q 的稽核紀錄：%w", id, err)
	}
	return resultOf(rec, false)
}

// resultOf 把稽核紀錄轉回結果；被拒的紀錄另外回代碼對映的錯誤。
func resultOf(r Record, replay bool) (Result, error) {
	res := Result{Command: r.Command, Outcome: r.Outcome, Code: r.Code, Request: r.Request, EffectKey: r.EffectKey, Seq: r.Seq, Replay: replay}
	if r.Outcome != OutcomeRefused {
		return res, nil
	}
	return res, fmt.Errorf("指令 %q：%w", r.Command, errOf(r.Code))
}

// Requests 列出全部申請，先提出的在前；狀態是現在這一刻看到的（過了期限的顯示成過期）。
func (s *Service) Requests(ctx context.Context, a Actor) ([]Request, error) {
	if err := authorize(a, ActionViewRequests); err != nil {
		return nil, err
	}
	all, order, err := s.requests(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := make([]Request, 0, len(order))
	for _, id := range order {
		r := *all[id]
		r.State = r.StateAt(now)
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) requests(ctx context.Context) (map[RequestID]*Request, []RequestID, error) {
	rs, err := s.audit.List(ctx, Filter{})
	if err != nil {
		return nil, nil, fmt.Errorf("讀稽核紀錄：%w", err)
	}
	return foldRequests(rs, s.policy.RequestTTL)
}

// authorize 檢查讀取動作的權限。
func authorize(a Actor, action Action) error {
	if !ValidID(string(a.ID)) {
		return fmt.Errorf("帳號 %q：%w", a.ID, ErrInvalid)
	}
	if err := CheckRoles(a.Roles); err != nil {
		return fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrInvalid, err)
	}
	if !Allowed(a.Roles, action) {
		return fmt.Errorf("%s 做 %s：%w", a.ID, action, ErrForbidden)
	}
	return nil
}

// execution 是一道指令執行時的情境。
type execution struct {
	*Service
	actor Actor
	now   time.Time
}

// decide 依序檢查權限、寫入開關，都過了才執行指令。
func (x *execution) decide(ctx context.Context, action Action, c Command) verdict {
	switch {
	case !Allowed(x.actor.Roles, action):
		return refused(ErrForbidden)
	case IsWrite(action) && !x.policy.Writes:
		return refused(ErrWritesDisabled)
	}
	return c.run(ctx, x)
}

// post 把一筆調整記進帳本，交易鍵是 gm/<ref>：直接生效的調整用指令編號，核准的申請用申請編號（就是提出它的指令編號）。
func (x *execution) post(ctx context.Context, ref string, in Input) verdict {
	key := "gm/" + ref
	wallet, err := PlayerAccount(in.Player)
	if err != nil {
		return verdict{err: err}
	}
	err = x.ledgers[in.Game].Post(ctx, Tx{
		Key:     key,
		Entries: []Entry{{Account: wallet, Amount: in.Amount}, {Account: AdjustAccount, Amount: -in.Amount}},
		Note:    in.Reason,
		At:      x.now,
	})
	switch {
	case err == nil:
		return verdict{outcome: OutcomeDone, effect: key}
	case errors.Is(err, ErrLedgerInsufficient):
		return refused(ErrInsufficient)
	case errors.Is(err, ErrLedgerLimit):
		return refused(ErrBalanceLimit)
	default:
		return verdict{err: fmt.Errorf("記帳 %s：%w", key, err)}
	}
}

// decidable 找出一筆可以決定（核准或駁回）的申請；不行時回寫進紀錄的拒絕。決定的人不能是提出的人：
// 角色設定已經讓同一個帳號不能同時提出與決定（CheckRoles），這裡擋的是同一個帳號後來換了角色。
func (x *execution) decidable(ctx context.Context, id RequestID) (Request, verdict, bool) {
	all, _, err := x.requests(ctx)
	if err != nil {
		return Request{}, verdict{err: err}, false
	}
	req, ok := all[id]
	switch {
	case !ok:
		return Request{}, withRequest(refused(ErrNoRequest), id, ""), false
	case req.Requester == x.actor.ID:
		return *req, withRequest(refused(ErrSelfApproval), id, ""), false
	case req.State != StatePending:
		return *req, withRequest(refused(ErrNotPending), id, ""), false
	case !x.now.Before(req.ExpiresAt):
		return *req, withRequest(refused(ErrExpired), id, EventExpired), false
	}
	return *req, verdict{}, true
}

func withRequest(v verdict, id RequestID, e Event) verdict {
	v.request, v.event = id, e
	return v
}

// usedQuota 是這個帳號在 AdjustWindow 內，對這位玩家、這款遊戲直接生效的調整（取絕對值）合計，由稽核紀錄算。
// 被拒的、成為申請的不算（沒有生效）；核准生效的也不算（那是核准紀錄，另一個人看過）。正負不互抵：加了又扣也是兩次額度。
func (x *execution) usedQuota(ctx context.Context, g GameID, p PlayerID) (int64, error) {
	rs, err := x.audit.List(ctx, Filter{Player: p})
	if err != nil {
		return 0, fmt.Errorf("查 %s 的調整紀錄：%w", p, err)
	}
	since := x.now.Add(-x.policy.AdjustWindow)
	var used int64
	for _, r := range rs {
		if r.Actor == x.actor.ID && r.Action == ActionAdjust && r.Outcome == OutcomeDone && r.Input.Game == g && r.At.After(since) {
			used += abs(r.Input.Amount)
		}
	}
	return used, nil
}

// abs 是絕對值。調整的金額在 ±AdjustLimit 以內，不會是 math.MinInt64。
func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
