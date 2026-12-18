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
	Games           []GameID      // 認得的遊戲；可以是空的（只正式的一份還沒接上任何遊戲）
	AdjustThreshold int64         // 同一個 GM 帳號對同一位玩家、同一款遊戲，AdjustWindow 內直接生效的調整（取絕對值）合計不能超過它；超過的那一筆成為申請
	AdjustWindow    time.Duration // 累計門檻的時間範圍
	AdjustLimit     int64         // 一筆調整的絕對值上限
	RequestTTL      time.Duration // 申請多久沒人決定就失效
	Writes          bool          // false 時一切寫入動作都拒絕（正式環境），帳本不會有新的寫入：連中斷時留下的意圖也不完成
	NoDemo          []GameID      // 接上遊戲真帳本的遊戲：示範身分不能調整、核准、駁回，也查不到（ADR-0006 決策 6 的驗收）
	NoPoints        []GameID      // 沒有跨局積分的遊戲（ADR-0005 決策 11）：沒有帳本，調整一律拒絕（ErrNotAdjustable）
}

// MaxAdjustLimit 是 AdjustLimit 能設的最大值：遠小於 int64 的範圍，加總不會溢位。
const MaxAdjustLimit = 1_000_000_000_000

// Deps 是服務用到的連接埠。
type Deps struct {
	Ledgers map[GameID]Ledger       // 每款有積分的遊戲一本帳；Policy.Games 除了 NoPoints 的每一款都要有，NoPoints 的不能有
	Matches map[GameID]MatchRecords // 接上局紀錄查詢的遊戲；只能給 Policy.Games 裡、而且在 NoDemo 的（示範身分查不到真人的局紀錄）
	Audit   Audit                   // 正式帳號的稽核紀錄
	// DemoAudit 是示範身分的稽核紀錄，和正式的分開放（ADR-0005 決策 9）：示範登入人人可用、每次部署重置，正式的要留下來。
	DemoAudit Audit
	Clock     Clock
}

// Actor 是發出請求的 GM 帳號與它的角色（由登入那一層給，服務不信任其他來源）。
type Actor struct {
	ID    OperatorID
	Roles []Role
	Demo  bool // 示範身分：做的事在稽核紀錄裡標成示範。帳號的識別是 ID 加上它，同一個 ID 換了標記重送算衝突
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
	matches map[GameID]MatchRecords
	audit   Audit // 正式帳號的
	demo    Audit // 示範身分的
	clock   Clock
}

// New 檢查規定與連接埠後建立服務。
func New(p Policy, d Deps) (*Service, error) {
	if d.Audit == nil || d.DemoAudit == nil || d.Clock == nil {
		return nil, fmt.Errorf("連接埠沒接齊：%w", ErrInvalid)
	}
	// 清單可以是空的：只正式的一份還沒接上任何遊戲（ADR-0007），問任何一款都是不認得的遊戲。
	if slices.ContainsFunc(p.Games, func(g GameID) bool { return !ValidID(string(g)) }) {
		return nil, fmt.Errorf("遊戲清單 %v：%w", p.Games, ErrInvalid)
	}
	ledgers, err := ledgersOf(p, d)
	if err != nil {
		return nil, err
	}
	matches, err := matchesOf(p, d)
	if err != nil {
		return nil, err
	}
	if p.AdjustThreshold < 0 || p.AdjustLimit <= p.AdjustThreshold || p.AdjustLimit > MaxAdjustLimit || p.AdjustWindow <= 0 || p.RequestTTL <= 0 {
		return nil, fmt.Errorf("門檻 %d、時間範圍 %s、上限 %d、有效期限 %s：%w", p.AdjustThreshold, p.AdjustWindow, p.AdjustLimit, p.RequestTTL, ErrInvalid)
	}
	for _, g := range p.NoDemo {
		if !slices.Contains(p.Games, g) {
			return nil, fmt.Errorf("示範身分不能動的遊戲 %q 不在遊戲清單裡：%w", g, ErrInvalid)
		}
	}
	p.Games, p.NoDemo, p.NoPoints = slices.Clone(p.Games), slices.Clone(p.NoDemo), slices.Clone(p.NoPoints)
	return &Service{policy: p, ledgers: ledgers, matches: matches, audit: d.Audit, demo: d.DemoAudit, clock: d.Clock}, nil
}

// ledgersOf 是有積分的遊戲各一本帳：NoPoints 要在清單上、不能有帳本；其他每一款都要有。
func ledgersOf(p Policy, d Deps) (map[GameID]Ledger, error) {
	for _, g := range p.NoPoints {
		if !slices.Contains(p.Games, g) {
			return nil, fmt.Errorf("沒有積分的遊戲 %q 不在遊戲清單裡：%w", g, ErrInvalid)
		}
	}
	out := make(map[GameID]Ledger, len(p.Games))
	for _, g := range p.Games {
		l, given := d.Ledgers[g]
		switch points := !slices.Contains(p.NoPoints, g); {
		case points && l == nil:
			return nil, fmt.Errorf("%s 沒有接帳本：%w", g, ErrInvalid)
		case !points && given:
			return nil, fmt.Errorf("%s 沒有積分，不接帳本：%w", g, ErrInvalid)
		case points:
			out[g] = l
		}
	}
	return out, nil
}

// matchesOf 是接上局紀錄的遊戲：要在清單上、在 NoDemo（示範登入人人可用，查不到真人的局紀錄，審查 #308 (1)），轉接器不能是 nil。
func matchesOf(p Policy, d Deps) (map[GameID]MatchRecords, error) {
	out := make(map[GameID]MatchRecords, len(d.Matches))
	for g, m := range d.Matches {
		if m == nil || !slices.Contains(p.Games, g) || !slices.Contains(p.NoDemo, g) {
			return nil, fmt.Errorf("%s 的局紀錄：要在遊戲清單與 NoDemo 裡、不能是空的：%w", g, ErrInvalid)
		}
		out[g] = m
	}
	return out, nil
}

// Do 執行一道寫入指令。決定先落地，副作用照決定做：
//
//  1. 這個編號已經有紀錄：帳號、動作或內容和第一次不同回 ErrKeyConflict。已經有結果就回第一次的結果（Replay 為 true），
//     不再做任何事；只有意圖（記帳或寫結果時中斷）就照意圖記帳、補寫結果，不再看現在的權限、額度、內容的規定與申請狀態。
//     內容和第一次相同，就是第一次驗過的內容。寫入開關仍然擋：關閉時回 ErrWritesDisabled、不寫結果、帳本不動，意圖留著，
//     寫入打開後用同一個編號重送才完成（finish）。
//  2. 新的指令內容不合規定回 ErrInvalid，不寫紀錄、不用掉編號。
//  3. 權限表不允許回 ErrForbidden；環境關閉寫入回 ErrWritesDisabled。新的指令被拒也寫紀錄。
//  4. 執行指令。不記帳的（成為申請、被拒、駁回）寫一筆結果；要記帳的先寫意圖，再照 1 的方式記帳、寫結果。
//     帳本以交易鍵冪等，所以重送記帳不會生效第二次；交給帳本的內容（含時間）每次都從意圖算，和第一次一模一樣。
//
// 帳號與指令編號的格式、帳號的角色組合（CheckRoles）每次都驗：角色設定衝突的帳號什麼都不能做，連完成自己的意圖也不行。
//
// 換版時兩份服務同時寫同一份稽核紀錄，這裡的鎖只管得到自己這一份。所以判斷是照「目前最後一筆」做的，寫入時帶著它：
// 判斷之後有別的紀錄先寫進來（ErrStale）就從頭再判斷一次，兩位核准人在兩份服務上同時核准同一筆，只有一位成功。
func (s *Service) Do(ctx context.Context, a Actor, c Command) (Result, error) {
	id, _, _ := c.header()
	if !ValidID(string(a.ID)) || !ValidID(string(id)) {
		return Result{}, fmt.Errorf("帳號 %q 的指令 %q：%w", a.ID, id, ErrInvalid)
	}
	if err := CheckRoles(a.Roles); err != nil {
		return Result{}, fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrInvalid, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for range maxRejudge {
		res, err := s.judge(ctx, a, c)
		if !errors.Is(err, ErrStale) {
			return res, err
		}
	}
	return Result{}, fmt.Errorf("指令 %q 判斷了 %d 次，每次都有別的紀錄先寫進來：%w", id, maxRejudge, ErrStale)
}

// maxRejudge 是一道指令最多重新判斷幾次；每一次都代表別份服務寫成了一筆，平常一次就過。
const maxRejudge = 20

// judge 是 Do 的一次嘗試：照目前最後一筆紀錄判斷並寫下決定；判斷到寫入之間有別的紀錄先進來就回 ErrStale，什麼都沒做。
func (s *Service) judge(ctx context.Context, a Actor, c Command) (Result, error) {
	id, action, in := c.header()
	audit := s.own(a)
	last, err := audit.List(ctx, Filter{Last: 1})
	if err != nil {
		return Result{}, fmt.Errorf("讀稽核紀錄的最後一筆：%w", err)
	}
	var next uint64 = 1
	if len(last) > 0 {
		next = last[0].Seq + 1
	}
	prior, err := s.prior(ctx, a, id)
	if err != nil {
		return Result{}, err
	}
	x := &execution{Service: s, actor: a, now: s.clock.Now().UTC().Truncate(time.Microsecond)}
	if len(prior) > 0 {
		if p := prior[0]; p.Actor != a.ID || p.Demo != a.Demo || p.Action != action || p.Input != in {
			return Result{}, fmt.Errorf("指令 %q：%w", id, ErrKeyConflict)
		}
		if last := prior[len(prior)-1]; last.Outcome != OutcomeApplying {
			return resultOf(last, true)
		}
		return x.finish(ctx, prior[0])
	}
	if err = c.check(s.policy); err != nil {
		return Result{}, fmt.Errorf("指令 %q：%w", id, err)
	}
	v := x.decide(ctx, action, c)
	if v.err == nil && v.outcome == OutcomeApplying {
		v.pin, v.err = x.pin(ctx, v.game)
	}
	if v.err != nil {
		return Result{}, fmt.Errorf("指令 %q：%w", id, v.err)
	}
	rec := x.record(id, action, in, v)
	rec.Seq = next
	rec, err = audit.Append(ctx, rec)
	if err != nil {
		return Result{}, fmt.Errorf("寫指令 %q 的稽核紀錄：%w", id, err)
	}
	if rec.Outcome != OutcomeApplying {
		return resultOf(rec, false)
	}
	return x.finish(ctx, rec)
}

// own 是 a 寫的那一份稽核紀錄：示範身分做的事永遠不會進正式的那一份。
func (s *Service) own(a Actor) Audit {
	if a.Demo {
		return s.demo
	}
	return s.audit
}

// seen 是 a 讀得到的稽核紀錄。示範登入人人可用，所以示範身分只有示範那一份，看不到正式帳號做過什麼、對哪些玩家；正式帳號兩份都看得到。
func (s *Service) seen(a Actor) []Audit {
	if a.Demo {
		return []Audit{s.demo}
	}
	return []Audit{s.audit, s.demo}
}

// prior 是這個編號已經有的紀錄，只查 a 讀得到的（seen）。正式帳號兩份都查：在示範那一份的那一筆，帳號的示範標記一定不同，
// Do 當成編號衝突，所以正式帳號用不到示範已有的編號。示範身分只查示範那一份：正式紀錄的編號對它一律當成不存在，
// 用了也和沒用過的編號一樣；兩份的交易鍵分開（effectKey），各記各的帳。同一個申請編號因此可能兩份各有一筆，見 requests。
func (s *Service) prior(ctx context.Context, a Actor, id CommandID) ([]Record, error) {
	for _, log := range s.seen(a) {
		rs, err := log.List(ctx, Filter{Command: id})
		if err != nil {
			return nil, fmt.Errorf("查指令 %q 的紀錄：%w", id, err)
		}
		if len(rs) > 0 {
			return rs, nil
		}
	}
	return nil, nil
}

// finish 照意圖紀錄做副作用（記帳），再寫結果。只讀意圖與不會變的紀錄，不看現在的權限、額度、內容的規定與申請狀態：
// 那些在寫意圖時已經決定了。副作用的結果不明時（例如帳本逾時）不寫結果，意圖留著，用同一個編號重送再試。
//
// 寫入開關例外：它是環境的總開關（正式環境一律關閉，Policy.Writes），不是決定的一部分。關閉時不做副作用、不寫結果，
// 回 ErrWritesDisabled，意圖留著；寫入打開後重送才完成。所以寫入關閉的環境裡，帳本一定不會有新的寫入。
func (x *execution) finish(ctx context.Context, intent Record) (Result, error) {
	if !x.policy.Writes {
		return Result{}, fmt.Errorf("指令 %q 的意圖留到寫入打開再完成：%w：%w", intent.Command, ErrWritesDisabled, ErrIntentHeld)
	}
	effect, ok := effects[intent.Action]
	if !ok {
		return Result{}, fmt.Errorf("指令 %q 的動作 %q 沒有意圖的完成方法：%w", intent.Command, intent.Action, ErrCorrupt)
	}
	v := effect(ctx, x, intent)
	if v.err != nil {
		return Result{}, fmt.Errorf("指令 %q：%w", intent.Command, v.err)
	}
	rec, err := x.own(x.actor).Append(ctx, x.record(intent.Command, intent.Action, intent.Input, v))
	if errors.Is(err, ErrDuplicateCommand) { // 別份服務先完成了同一個意圖：帳本照交易鍵只記一次，回它寫下的結果
		return x.finished(ctx, intent.Command)
	}
	if err != nil {
		return Result{}, fmt.Errorf("寫指令 %q 的結果：%w", intent.Command, err)
	}
	return resultOf(rec, false)
}

// finished 是這個編號已經寫下的結果。
func (x *execution) finished(ctx context.Context, id CommandID) (Result, error) {
	rs, err := x.prior(ctx, x.actor, id)
	if err != nil {
		return Result{}, err
	}
	if len(rs) == 0 || rs[len(rs)-1].Outcome == OutcomeApplying {
		return Result{}, fmt.Errorf("指令 %q 說已經有結果，卻讀不到：%w", id, ErrCorrupt)
	}
	return resultOf(rs[len(rs)-1], true)
}

// record 是這一次執行要寫的稽核紀錄。
func (x *execution) record(id CommandID, action Action, in Input, v verdict) Record {
	return Record{
		At: x.now, Actor: x.actor.ID, Roles: slices.Clone(x.actor.Roles), Demo: x.actor.Demo, Command: id, Action: action, Input: in,
		Outcome: v.outcome, Code: v.code, Request: v.request, Event: v.event, EffectKey: v.effect, Pin: v.pin, ExpiresAt: v.expires,
	}
}

// pin 是意圖要記帳的那一款的位子標記（ADR-0005 決策 3）：分位子的帳本（Pinner）在寫意圖之前取得，和意圖一起留下，
// 之後記帳與延後重送都帶同一個；其他帳本是空的。取不到（連不上遊戲）回 ErrGameUnreachable，服務不寫任何紀錄。
func (x *execution) pin(ctx context.Context, g GameID) (string, error) {
	p, ok := x.ledgers[g].(Pinner)
	if !ok {
		return "", nil
	}
	pin, err := p.Pin(ctx)
	if err != nil {
		return "", fmt.Errorf("取 %s 的位子：%w：%w", g, ErrGameUnreachable, err)
	}
	if !validPin(pin) {
		return "", fmt.Errorf("%s 的位子標記 %q 不合格式：%w", g, pin, ErrGameUnreachable)
	}
	return pin, nil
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
	all, order, err := s.requests(ctx, a)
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
	slices.SortStableFunc(out, func(x, y Request) int { return x.CreatedAt.Compare(y.CreatedAt) })
	return out, nil
}

// requests 是 a 看得到的申請（seen），由稽核紀錄推出來；每一份紀錄裡照提出的順序。
// 同一個編號兩份各有一筆時（示範身分用了正式已有的編號，見 prior），正式那一筆優先：正式帳號看到、決定的是它，
// 示範那一筆只有示範身分看得到。seen 先列正式的那一份。
// 只取申請的進展：列整份會連查詢、登入與直接調整一起複製，每次開「待決申請」都要一次。
func (s *Service) requests(ctx context.Context, a Actor) (map[RequestID]*Request, []RequestID, error) {
	all := map[RequestID]*Request{}
	var order []RequestID
	for _, log := range s.seen(a) {
		rs, err := log.List(ctx, Filter{Requests: true})
		if err != nil {
			return nil, nil, fmt.Errorf("讀稽核紀錄：%w", err)
		}
		reqs, ids, err := foldRequests(rs)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range ids {
			if _, taken := all[id]; taken {
				continue
			}
			all[id] = reqs[id]
			order = append(order, id)
		}
	}
	return all, order, nil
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

// effectKey 是調整記進帳本的交易鍵 gm/<ref>（示範身分是 gm-demo/<ref>）：直接生效的調整用指令編號，核准的申請用申請編號（就是提出它的指令編號）。
func effectKey(demo bool, ref string) string {
	if demo {
		return demoKeyPrefix + ref
	}
	return "gm/" + ref
}

// demoKeyPrefix 是示範身分的交易鍵開頭：和正式的（gm/）分開，同一個編號在兩份各記各的帳；
// 接遊戲的轉接器只送 gm/ 開頭的交易，示範的交易到不了遊戲。
const demoKeyPrefix = "gm-demo/"

// post 照意圖把一筆調整記進帳本。時間與位子標記用意圖的，重送時交給帳本的內容和第一次一模一樣。
// 遊戲在寫意圖之後才從設定拿掉時，帳可能已經記了、也可能還沒，所以回結果不明（不寫結果），遊戲放回設定後重送完成。
// 遊戲換了位子或重開過也是結果不明，但重送不會自己好（標記是第一次的），所以另外回 ErrTargetChanged 交給人。
func (x *execution) post(ctx context.Context, key string, in Input, at time.Time, pin string) verdict {
	ledger, ok := x.ledgers[in.Game]
	if !ok {
		return verdict{err: fmt.Errorf("記帳 %s 到 %q：%w", key, in.Game, ErrGameUnavailable)}
	}
	wallet, err := PlayerAccount(in.Player)
	if err != nil {
		return verdict{err: err}
	}
	err = ledger.Post(ctx, Tx{
		Key:     key,
		Entries: []Entry{{Account: wallet, Amount: in.Amount}, {Account: AdjustAccount, Amount: -in.Amount}},
		Note:    in.Reason,
		At:      at,
		Pin:     pin,
	})
	switch {
	case err == nil:
		return verdict{outcome: OutcomeDone, effect: key}
	case errors.Is(err, ErrLedgerInsufficient):
		return refused(ErrInsufficient)
	case errors.Is(err, ErrLedgerLimit):
		return refused(ErrBalanceLimit)
	case errors.Is(err, ErrLedgerNoAccount):
		return refused(ErrNoPlayer)
	case errors.Is(err, ErrLedgerCap):
		return refused(ErrGameCap)
	case errors.Is(err, ErrLedgerTargetChanged):
		return verdict{err: fmt.Errorf("記帳 %s 到位子 %q：%w：%w", key, pin, ErrTargetChanged, err)}
	default:
		return verdict{err: fmt.Errorf("記帳 %s：%w", key, err)}
	}
}

// decidable 找出一筆可以決定（核准或駁回）的申請；不行時回寫進紀錄的拒絕。決定的人不能是提出的人：
// 角色設定已經讓同一個帳號不能同時提出與決定（CheckRoles），這裡擋的是同一個帳號後來換了角色。
// 示範身分看不到正式帳號的申請（它讀不到正式的那一份稽核紀錄，seen）：決定它和決定不存在的申請一樣，回應與紀錄都分不出來。
// 反過來，正式帳號看得到示範的申請、但不能決定（demo_request）：示範提出者人人可登，正式核准人一旦能核准它，
// 一個人就湊得出雙人核准；接上真帳本之前提出的示範申請（換上持久儲存後會留下來）也就進了真帳本。
func (x *execution) decidable(ctx context.Context, id RequestID) (Request, verdict, bool) {
	all, _, err := x.requests(ctx, x.actor)
	if err != nil {
		return Request{}, verdict{err: err}, false
	}
	req, ok := all[id]
	switch {
	case !ok:
		return Request{}, withRequest(refused(ErrNoRequest), id, ""), false
	case req.Demo && !x.actor.Demo:
		return *req, withRequest(refused(ErrDemoRequest), id, ""), false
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

// demoBlocked：示範身分不能動接上真帳本的遊戲（Policy.NoDemo）。
func (x *execution) demoBlocked(g GameID) bool {
	return x.actor.Demo && slices.Contains(x.policy.NoDemo, g)
}

// usedQuota 是這個帳號在 AdjustWindow 內，對這位玩家、這款遊戲決定直接生效的調整（取絕對值）合計，由稽核紀錄算。
// 算的是意圖紀錄（決定記帳的那一刻）：記帳途中中斷、還沒有結果的也算進去，帳本拒絕的（餘額不夠、超過上限）扣回來。
// 被拒的、成為申請的沒有意圖，不算；核准生效的也不算（那是核准紀錄，另一個人看過）。正負不互抵：加了又扣也是兩次額度。
func (x *execution) usedQuota(ctx context.Context, g GameID, p PlayerID) (int64, error) {
	// 只取這個帳號對這位玩家的調整：查這位玩家的局紀錄也帶著玩家，每一次調整都要讀一次，不複製
	rs, err := x.own(x.actor).List(ctx, Filter{Player: p, Actor: x.actor.ID, Action: ActionAdjust})
	if err != nil {
		return 0, fmt.Errorf("查 %s 的調整紀錄：%w", p, err)
	}
	since := x.now.Add(-x.policy.AdjustWindow)
	counted := map[CommandID]int64{}
	var used int64
	for _, r := range rs {
		if r.Actor != x.actor.ID || r.Action != ActionAdjust || r.Input.Game != g {
			continue
		}
		switch {
		case r.Outcome == OutcomeApplying && r.At.After(since):
			counted[r.Command] = abs(r.Input.Amount)
			used += counted[r.Command]
		case r.Outcome == OutcomeRefused:
			used -= counted[r.Command]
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
