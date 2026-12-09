package gm

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// PlayerQuery 是查一位玩家：哪款遊戲、哪位玩家，帳本明細從哪個序號之後、一頁幾筆。
type PlayerQuery struct {
	Game   GameID
	Player PlayerID
	After  int64 // 帳本明細只列序號大於它的；第一頁是 0
	Limit  int   // 帳本明細一頁幾筆，1 到 MaxPage
}

// PlayerView 是查玩家看到的：餘額、帳本明細的一頁（序號遞增）、最近的局（新的在前，最多 MaxRounds 局）。
type PlayerView struct {
	Balance int64
	Lines   []Line
	Rounds  []Round
	Seq     uint64 // 這次查詢的稽核紀錄序號
}

// ViewPlayer 查一位玩家在某款遊戲的帳與局。每次查詢寫一筆稽核紀錄（動作 player.view，沒有指令編號）：
//
//  1. 帳號、角色、遊戲、玩家、分頁參數不合規定回 ErrInvalid，不寫紀錄、不讀資料。
//  2. 權限表不允許回 ErrForbidden，寫一筆被拒的紀錄。
//  3. 先寫紀錄再讀資料：紀錄寫不進去就不回任何資料；讀資料失敗時紀錄已經在（記的是「查了」，不保證畫面拿到資料）。
//
// 查詢不是寫入，正式環境關閉寫入時照樣能查、照樣寫紀錄。驗算連結不能放進頁面的（SafeLink）清成空的。
func (s *Service) ViewPlayer(ctx context.Context, a Actor, q PlayerQuery) (PlayerView, error) {
	if !ValidID(string(a.ID)) {
		return PlayerView{}, fmt.Errorf("帳號 %q：%w", a.ID, ErrInvalid)
	}
	if err := CheckRoles(a.Roles); err != nil {
		return PlayerView{}, fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrInvalid, err)
	}
	wallet, err := s.checkQuery(q)
	if err != nil {
		return PlayerView{}, err
	}
	rec := Record{
		At: s.clock.Now().UTC().Truncate(time.Microsecond), Actor: a.ID, Roles: slices.Clone(a.Roles),
		Action: ActionViewPlayer, Input: Input{Game: q.Game, Player: q.Player}, Outcome: OutcomeDone,
	}
	allowed := Allowed(a.Roles, ActionViewPlayer)
	if !allowed {
		code, _ := codeOf(ErrForbidden)
		rec.Outcome, rec.Code = OutcomeRefused, code
	}
	rec, err = s.audit.Append(ctx, rec)
	if err != nil {
		return PlayerView{}, fmt.Errorf("寫查玩家 %s 的稽核紀錄：%w", q.Player, err)
	}
	if !allowed {
		return PlayerView{}, fmt.Errorf("%s 查玩家：%w", a.ID, ErrForbidden)
	}
	v, err := s.readPlayer(ctx, q, wallet)
	if err != nil {
		return PlayerView{}, err
	}
	v.Seq = rec.Seq
	return v, nil
}

// checkQuery 檢查查詢的內容，回玩家的錢包帳戶。
func (s *Service) checkQuery(q PlayerQuery) (Account, error) {
	if !slices.Contains(s.policy.Games, q.Game) {
		return "", fmt.Errorf("遊戲 %q：%w", q.Game, ErrInvalid)
	}
	wallet, err := PlayerAccount(q.Player)
	if err != nil {
		return "", err
	}
	if err := CheckPage(q.After, q.Limit); err != nil {
		return "", fmt.Errorf("%w：%w", ErrInvalid, err)
	}
	return wallet, nil
}

// readPlayer 讀玩家的餘額、明細與最近的局；任何一項讀不到就整個回錯誤。
func (s *Service) readPlayer(ctx context.Context, q PlayerQuery, wallet Account) (PlayerView, error) {
	l := s.ledgers[q.Game]
	balance, err := l.Balance(ctx, wallet)
	if err != nil {
		return PlayerView{}, fmt.Errorf("查 %s 的餘額：%w", wallet, err)
	}
	lines, err := l.History(ctx, wallet, q.After, q.Limit)
	if err != nil {
		return PlayerView{}, fmt.Errorf("查 %s 的明細：%w", wallet, err)
	}
	rounds, err := s.rounds[q.Game].Recent(ctx, q.Player, MaxRounds)
	if err != nil {
		return PlayerView{}, fmt.Errorf("查 %s 在 %s 的局：%w", q.Player, q.Game, err)
	}
	for i := range rounds {
		if !SafeLink(rounds[i].Verify) {
			rounds[i].Verify = ""
		}
	}
	return PlayerView{Balance: balance, Lines: lines, Rounds: rounds}, nil
}
