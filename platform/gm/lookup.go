package gm

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"time"
)

// 局紀錄查詢（ADR-0005 決策 11）：沒有跨局積分的遊戲（搶記憶體）只接查詢。局紀錄是真人的遊玩紀錄，所以查詢是
// 另一個動作 match.view（只給客服與營運），每次查詢先寫一筆稽核紀錄、原因必填，寫不進去就不查；結果不進稽核。

// MatchID 是一局的局號。
type MatchID string

// MatchRecords 是一款遊戲的局紀錄：唯讀，只回被查的那位玩家自己座位的資料。
// 遊戲那邊的上限（範圍、筆數、頻率）由遊戲自己擋（ADR-0006 決策 6），超過時回 ErrInvalid 或 ErrMatchesBusy。
type MatchRecords interface {
	// Matches 列一頁局（新的在前）；Next 不是空的時，帶著它（MatchRange.Before）再查一次是更舊的一頁。
	Matches(ctx context.Context, p PlayerID, r MatchRange) (MatchPage, error)
	// Match 是一局裡這位玩家座位的明細；這位玩家沒坐這一局回 ErrMatchNotFound。
	Match(ctx context.Context, p PlayerID, m MatchID) (MatchDetail, error)
}

// MatchRange 是清單的範圍：台北時區的起訖日（YYYY-MM-DD，含頭尾；兩個都空是遊戲的預設範圍）與上一頁給的游標。
type MatchRange struct {
	From, To, Before string
}

// MatchSummary 是清單上的一局：這位玩家那個座位在局結束時的樣子。
type MatchSummary struct {
	Match        MatchID
	EndedAt      time.Time
	RulesVersion int64
	Seat         int64
	Score        int64
	Chips        int64 // 期末籌碼
	Wagered      int64 // 押注總額
	PaidOut      int64 // 派彩總額
}

// MatchPage 是一頁局；Next 空的是沒有更舊的。
type MatchPage struct {
	Matches []MatchSummary
	Next    string
}

// MatchDetail 是一局的明細：清單那一列，加這個座位的每一筆結算與退款（依序號）。
type MatchDetail struct {
	MatchSummary
	Settlements []Settlement
	Refunds     []Refund
}

// Settlement 是一筆開火的結算。
type Settlement struct {
	Seq    int64 // 用戶端的序號
	AtMs   int64 // Unix 毫秒
	Bet    int64
	Payout int64
	Target string // 目標種類的代號
	Build  string // 用戶端的版本
}

// Refund 是一筆退款。
type Refund struct {
	Seq    int64
	AtMs   int64
	Amount int64
	Build  string
}

// MatchQuery 是一次查詢：清單給範圍（From、To，下一頁另給 Before），明細給局號（Match），兩種不混用。原因必填。
type MatchQuery struct {
	Game   GameID
	Player PlayerID
	Reason string
	From   string
	To     string
	Before string
	Match  MatchID
}

// 查詢範圍的規定，和遊戲那邊（搶記憶體 protocol.md §9）相同；GM 先擋，不合的不寫紀錄、不問遊戲。
const (
	MaxRangeDays = 7  // 含頭尾
	MaxAgeDays   = 90 // 起日不早於今天往前幾天
)

// taipei 是查詢的日期所在的時區（台灣沒有日光節約，固定 +8，不依賴主機的時區資料）。
var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// cursorPattern 是游標的格式：遊戲給的不透明字串，GM 只驗字元與長度（放進查詢字串不用跳脫）。
var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// ValidCursor 回答遊戲給的游標合不合格式（1 到 128 個英數字或 _.:-）。
func ValidCursor(s string) bool { return cursorPattern.MatchString(s) }

// Matches 查一位玩家的一頁局（清單）。見 lookup。
func (s *Service) Matches(ctx context.Context, a Actor, q MatchQuery) (MatchPage, error) {
	if q.Match != "" {
		return MatchPage{}, fmt.Errorf("清單不帶局號：%w", ErrInvalid)
	}
	src, err := s.lookup(ctx, a, q)
	if err != nil {
		return MatchPage{}, err
	}
	page, err := src.Matches(ctx, q.Player, MatchRange{From: q.From, To: q.To, Before: q.Before})
	if err != nil {
		return MatchPage{}, fmt.Errorf("查 %s 的 %s 的局：%w", q.Game, q.Player, err)
	}
	return page, nil
}

// Match 查一位玩家在一局的明細。見 lookup。
func (s *Service) Match(ctx context.Context, a Actor, q MatchQuery) (MatchDetail, error) {
	if q.Match == "" || q.From != "" || q.To != "" || q.Before != "" {
		return MatchDetail{}, fmt.Errorf("明細只帶局號：%w", ErrInvalid)
	}
	src, err := s.lookup(ctx, a, q)
	if err != nil {
		return MatchDetail{}, err
	}
	d, err := src.Match(ctx, q.Player, q.Match)
	if err != nil {
		return MatchDetail{}, fmt.Errorf("查 %s 的 %s 在局 %s：%w", q.Game, q.Player, q.Match, err)
	}
	return d, nil
}

// lookup 是查詢共用的前半段，照順序：權限表（ErrForbidden）、認得的遊戲、示範身分不能查接上遊戲的局（ErrDemoGame）、
// 內容的規定（ErrInvalid）、這款有沒有接上局紀錄（ErrNoLookup），都過了才寫一筆稽核紀錄，寫不進去就不查。
// 擋下的都沒有寫紀錄、沒有問遊戲。查詢不是指令：編號由服務產生，不重送；遊戲那邊之後失敗或逾時，紀錄照樣留著。
func (s *Service) lookup(ctx context.Context, a Actor, q MatchQuery) (MatchRecords, error) {
	if err := authorize(a, ActionViewMatches); err != nil {
		return nil, err
	}
	if !slices.Contains(s.policy.Games, q.Game) {
		return nil, fmt.Errorf("不認得遊戲 %q：%w", q.Game, ErrInvalid)
	}
	if a.Demo && slices.Contains(s.policy.NoDemo, q.Game) {
		return nil, fmt.Errorf("查 %s 的局：%w", q.Game, ErrDemoGame)
	}
	now := s.clock.Now().UTC().Truncate(time.Microsecond)
	if err := q.check(now); err != nil {
		return nil, err
	}
	src, ok := s.matches[q.Game]
	if !ok {
		return nil, fmt.Errorf("%s 沒有接上局紀錄：%w", q.Game, ErrNoLookup)
	}
	in := Input{Game: q.Game, Player: q.Player, Reason: q.Reason, From: q.From, To: q.To, Before: q.Before, Match: q.Match}
	rec := Record{At: now, Actor: a.ID, Roles: a.Roles, Demo: a.Demo, Command: newID("lookup"), Action: ActionViewMatches, Input: in, Outcome: OutcomeDone}
	if _, err := s.own(a).Append(ctx, rec); err != nil {
		return nil, fmt.Errorf("寫查詢的稽核紀錄：%w", err)
	}
	return src, nil
}

// newID 是服務自己產生的紀錄編號。用亂數：稽核紀錄留過重新啟動、換版時兩份服務同時寫，流水號都會重複。
func newID(kind string) CommandID { return CommandID(kind + ":" + rand.Text()) }

// check 驗查詢的內容：玩家、局號、原因（同決策 8）、日期（兩個都給或都不給、合格式、起不晚於訖、含頭尾不超過 MaxRangeDays 天、
// 訖不晚於台北的今天、起不早於今天往前 MaxAgeDays 天）與游標。
func (q MatchQuery) check(now time.Time) error {
	switch {
	case !ValidID(string(q.Player)):
		return fmt.Errorf("玩家 %q：%w", q.Player, ErrInvalid)
	case q.Match != "" && !ValidID(string(q.Match)):
		return fmt.Errorf("局號 %q：%w", q.Match, ErrInvalid)
	case q.Before != "" && !ValidCursor(q.Before):
		return fmt.Errorf("游標 %q：%w", q.Before, ErrInvalid)
	case (q.From == "") != (q.To == ""):
		return fmt.Errorf("起訖日 %q、%q 要兩個都給或都不給：%w", q.From, q.To, ErrInvalid)
	}
	if err := checkText(q.Reason, true); err != nil {
		return err
	}
	if q.From == "" {
		return nil
	}
	from, ferr := time.ParseInLocation(time.DateOnly, q.From, taipei)
	to, terr := time.ParseInLocation(time.DateOnly, q.To, taipei)
	if ferr != nil || terr != nil {
		return fmt.Errorf("起訖日 %q、%q 要是 YYYY-MM-DD：%w", q.From, q.To, ErrInvalid)
	}
	t := now.In(taipei)
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, taipei)
	switch {
	case from.After(to):
		return fmt.Errorf("起日 %s 晚於訖日 %s：%w", q.From, q.To, ErrInvalid)
	case to.Sub(from) >= MaxRangeDays*24*time.Hour:
		return fmt.Errorf("%s 到 %s 超過 %d 天：%w", q.From, q.To, MaxRangeDays, ErrInvalid)
	case to.After(today):
		return fmt.Errorf("訖日 %s 晚於今天 %s：%w", q.To, today.Format(time.DateOnly), ErrInvalid)
	case from.Before(today.AddDate(0, 0, -MaxAgeDays)):
		return fmt.Errorf("起日 %s 早於 %d 天前：%w", q.From, MaxAgeDays, ErrInvalid)
	}
	return nil
}
