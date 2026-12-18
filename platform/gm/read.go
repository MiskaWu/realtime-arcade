package gm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// PlayerView 是查一位玩家看到的樣子：帳本的餘額，加上稽核紀錄裡生效了的 GM 調整。
// 遊戲裡每一局的輸贏不在這裡：局紀錄是另一個動作（Service.Matches、Match，ADR-0005 決策 11）。
type PlayerView struct {
	Game        GameID
	Player      PlayerID
	NoPoints    bool // 這款沒有跨局的積分（Policy.NoPoints）：沒有餘額、也不會有調整
	Balance     int64
	Adjustments []Adjustment // 新的在前
}

// Adjustment 是一筆生效了的 GM 調整：直接生效的，或申請經核准套用的。
type Adjustment struct {
	At         time.Time  // 生效的時間（結果紀錄的時間）
	Command    CommandID  // 直接生效的調整，或核准那一道指令
	Request    RequestID  // 經過申請的才有
	Amount     int64      // 正數補發、負數扣回
	Reason     string     // 提出時寫的原因
	By         OperatorID // 提出或直接調整的人
	ApprovedBy OperatorID // 核准的人；直接生效的沒有
	TakenBy    OperatorID // 原帳號沒有完成、由別人接手時，是接手的人
	Demo       bool       // 生效那一筆是示範身分做的
}

// Player 查一位玩家在一款遊戲的餘額與生效了的 GM 調整。帳本不認得這位玩家時回 ErrNoPlayer。
func (s *Service) Player(ctx context.Context, a Actor, g GameID, p PlayerID) (PlayerView, error) {
	if err := authorize(a, ActionViewPlayer); err != nil {
		return PlayerView{}, err
	}
	if !slices.Contains(s.policy.Games, g) {
		return PlayerView{}, fmt.Errorf("不認得遊戲 %q：%w", g, ErrInvalid)
	}
	if a.Demo && slices.Contains(s.policy.NoDemo, g) {
		return PlayerView{}, fmt.Errorf("查 %s：%w", g, ErrDemoGame)
	}
	ledger, ok := s.ledgers[g]
	if !ok { // 沒有積分的遊戲：沒有帳本可查，調整一律被拒，所以只回「沒有積分」
		if !ValidID(string(p)) {
			return PlayerView{}, fmt.Errorf("玩家 %q：%w", p, ErrInvalid)
		}
		return PlayerView{Game: g, Player: p, NoPoints: true}, nil
	}
	wallet, err := PlayerAccount(p)
	if err != nil {
		return PlayerView{}, err
	}
	bal, err := ledger.Balance(ctx, wallet)
	switch {
	case errors.Is(err, ErrLedgerNoAccount):
		return PlayerView{}, fmt.Errorf("查 %s 的 %s：%w", g, p, ErrNoPlayer)
	case err != nil:
		return PlayerView{}, fmt.Errorf("查 %s 的 %s 的餘額：%w", g, p, err)
	}
	adjs, err := s.adjustments(ctx, a, g, p)
	if err != nil {
		return PlayerView{}, err
	}
	return PlayerView{Game: g, Player: p, Balance: bal, Adjustments: adjs}, nil
}

// adjustments 是 a 看得到的、這位玩家在這款遊戲生效了的調整，新的在前。
func (s *Service) adjustments(ctx context.Context, a Actor, g GameID, p PlayerID) ([]Adjustment, error) {
	var out []Adjustment
	for _, log := range s.seen(a) {
		// 只取要的：申請的進展（核准要對照它套用的申請）與這位玩家的直接調整；查這位玩家的局紀錄也帶著玩家，不讀。
		// 列整份會連查詢與登入一起複製：兩份三類都滿時，開一次頁面配置約 180 MiB，只取要的約 17 MiB（實測，見 MaxRecords 的說明）。
		reqRecs, err := log.List(ctx, Filter{Requests: true})
		if err != nil {
			return nil, fmt.Errorf("讀稽核紀錄：%w", err)
		}
		reqs, _, err := foldRequests(reqRecs)
		if err != nil {
			return nil, err
		}
		mine, err := log.List(ctx, Filter{Player: p, Action: ActionAdjust})
		if err != nil {
			return nil, fmt.Errorf("讀稽核紀錄：%w", err)
		}
		// 照寫進紀錄的先後排好：同一刻生效的調整，後寫的排在前面。提出申請的那一筆兩邊都有，它不是生效的調整，重複了不影響結果
		rs := slices.Concat(reqRecs, mine)
		slices.SortStableFunc(rs, func(x, y Record) int { return cmp.Compare(x.Seq, y.Seq) })
		by := map[CommandID]OperatorID{} // 每道指令是誰下的：第一筆紀錄的帳號（結果可能是接手的人寫的）
		for _, r := range rs {
			if _, seen := by[r.Command]; !seen {
				by[r.Command] = r.Actor
			}
		}
		for _, r := range slices.Backward(rs) {
			if in, adj, ok := effective(r, by[r.Command], reqs); ok && in.Game == g && in.Player == p {
				out = append(out, adj)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y Adjustment) int { return y.At.Compare(x.At) })
	return out, nil
}

// effective 從一筆紀錄讀出它生效的調整與提出時的內容：直接生效的調整讀它自己，核准讀它套用的那筆申請。
// 其他紀錄（被拒、成為申請、意圖、駁回）沒有生效的調整。by 是下這道指令的人。
func effective(r Record, by OperatorID, reqs map[RequestID]*Request) (Input, Adjustment, bool) {
	if r.Outcome != OutcomeDone {
		return Input{}, Adjustment{}, false
	}
	var taken OperatorID
	if r.Actor != by {
		taken = r.Actor
	}
	if r.Action == ActionAdjust {
		return r.Input, Adjustment{At: r.At, Command: r.Command, Amount: r.Input.Amount, Reason: r.Input.Reason, By: by, TakenBy: taken, Demo: r.Demo}, true
	}
	req, ok := reqs[r.Request]
	if r.Action != ActionApprove || !ok || req.Action != ActionAdjust {
		return Input{}, Adjustment{}, false
	}
	return req.Input, Adjustment{
		At: r.At, Command: r.Command, Request: req.ID, Amount: req.Input.Amount, Reason: req.Input.Reason,
		By: req.Requester, ApprovedBy: by, TakenBy: taken, Demo: r.Demo,
	}, true
}

// AuditLog 依序列出 Seq 大於 after 的稽核紀錄，最多 limit 筆（0 是不限）。示範與正式是兩份、各自編號，各看各的那一份：
// 示範身分做過什麼，用示範身分看。
func (s *Service) AuditLog(ctx context.Context, a Actor, after uint64, limit int) ([]Record, error) {
	if err := authorize(a, ActionViewAudit); err != nil {
		return nil, err
	}
	if limit < 0 {
		return nil, fmt.Errorf("筆數 %d：%w", limit, ErrInvalid)
	}
	rs, err := s.own(a).List(ctx, Filter{After: after, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("讀稽核紀錄：%w", err)
	}
	return rs, nil
}

// DanglingIntent 是一筆懸著的意圖，連同完成它會記的帳。看的人只讀這一份就知道給誰多少，不必再從申請清單對：
// 兩份分開讀，對不上時只能猜（lessons L-1320）。
type DanglingIntent struct {
	Record
	Applies   Input      // 完成時記的帳：直接調整是意圖自己的內容，核准是它核准的那筆申請提出時的內容
	Requester OperatorID // 核准的那筆申請是誰提出的；直接調整是空的
	// Moved 為真時遊戲換了位子或重開過：遊戲現在的位子標記和意圖帶的不同，重送與接手都只會拿到 ErrTargetChanged，
	// 要人查過遊戲那邊的帳後結案（CloseOut）。讀不到現在的標記時當成不知道，是 false。
	Moved bool
}

// Dangling 列出懸著的意圖：決定要記帳、但還沒有結果的紀錄（記帳結果不明，或寫結果時中斷），帶著完成時會記的帳。
// 提出它的帳號用同一個編號重送就會完成，帳號停用了就由核准人接手（TakeOver）；這裡只讀，不替任何人完成（審查 S-2）。
func (s *Service) Dangling(ctx context.Context, a Actor) ([]DanglingIntent, error) {
	if err := authorize(a, ActionViewAudit); err != nil {
		return nil, err
	}
	var out []DanglingIntent
	for _, log := range s.seen(a) {
		rs, err := log.List(ctx, Filter{Dangling: true}) // 只取懸著的：列整份會每一筆都複製一份
		if err != nil {
			return nil, fmt.Errorf("讀稽核紀錄：%w", err)
		}
		var reqs map[RequestID]*Request // 有懸著的核准才讀申請：讀申請要把申請的進展列一遍
		pins := map[GameID]string{}     // 遊戲現在的位子標記，每款只問一次；讀不到是空的
		for _, r := range rs {
			d := DanglingIntent{Record: r, Applies: r.Input}
			if r.Action == ActionApprove {
				if reqs == nil {
					// 照寫下它的那一份看得到的申請找（seen 只看是不是示範），和它重送、被接手時套用的是同一筆
					if reqs, _, err = s.requests(ctx, Actor{Demo: r.Demo}); err != nil {
						return nil, err
					}
				}
				req, err := approved(r, reqs)
				if err != nil {
					return nil, err
				}
				d.Applies, d.Requester = req.Input, req.Requester
			}
			d.Moved = s.moved(ctx, d.Applies.Game, d.Pin, pins)
			out = append(out, d)
		}
	}
	return out, nil
}

// moved 回答遊戲現在的位子標記是不是已經和意圖帶的 pin 不同（ADR-0005 決策 3）：不同就表示重送只會拿到 ErrTargetChanged。
// 意圖沒帶標記（帳本不分位子）、帳本不是 Pinner、或讀不到現在的標記，都當成不知道，回 false。pins 記著問過的，每款只問一次。
func (s *Service) moved(ctx context.Context, g GameID, pin string, pins map[GameID]string) bool {
	if pin == "" {
		return false
	}
	now, asked := pins[g]
	if !asked {
		if p, ok := s.ledgers[g].(Pinner); ok {
			if v, err := p.Pin(ctx); err == nil {
				now = v
			}
		}
		pins[g] = now
	}
	return now != "" && now != pin
}
