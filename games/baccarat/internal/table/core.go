// Package table 是百家樂的共用牌桌。規格：games/baccarat/docs/spec/table.md。
//
// core 是牌桌的規則：狀態、截止時刻、收注與結算，沒有 goroutine 也不讀時鐘，由 Table（actor）獨佔。
// 第一版的帳本在記憶體裡，扣款與結算同步完成，所以 pending 恆為 0：規格裡等帳本回覆的轉移（T-DOK、T-C3、T-VDOK…）不會發生，
// 換成真帳本時照 table.md §4.3 的矩陣補上。
package table

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// ProtocolVersion 是協定的語意版本。
const ProtocolVersion = 1

// 時間與容量參數（table.md §3）。
const (
	BetWindow     = 12 * time.Second
	DealFirstFour = 700 * time.Millisecond // 前 4 張每張
	DealThirdCard = time.Second
	DealPause     = 500 * time.Millisecond
	ResultHold    = 4 * time.Second

	closeRetryFirst = 100 * time.Millisecond
	closeRetryCap   = 2 * time.Second
	totalsEvery     = 500 * time.Millisecond // 全桌合計的廣播間隔（§8）

	Seats          = 100
	SeatsPerBlock  = 16 // 同一區塊在真人桌最多幾位玩家（§1「同一區塊的座位上限」）
	BetIDsPerRound = 64
	dedupeRounds   = 10
	historyLen     = 60 // 路單
)

// sink 送出訊息；由 actor 實作。send 給不在線上的玩家時丟掉。
type sink interface {
	send(p ledger.PlayerID, m *pb.ServerMessage)
	broadcast(m *pb.ServerMessage)
}

type coreConfig struct {
	TableID     string
	Ledger      ledger.Ledger
	NewSeed     func() fairness.Seed // 每局呼叫一次，crypto/rand
	Out         sink
	Logger      *slog.Logger
	ServerBuild string
	Stats       Stats // 營運統計的遊戲那一側；nil 表示不記
}

// betRec 是一個 bet_id 的確定結果（§5 的去重紀錄）。只留比對與回覆要的欄位，不留解碼後的整則訊息：
// 訊息可能帶未知欄位，整則留著，記憶體就跟著用戶端送的長度長（lessons L-800）。
type betRec struct {
	seq    uint64 // 第幾局
	round  string // 局號：記錄時一定是目前的局，和 core.roundID 共用同一份字串
	id     string // bet_id，和去重紀錄的鍵共用同一份字串
	area   pb.Area
	amount uint32
	reason pb.BetRejectReason // 0 表示已接受
}

func (r *betRec) pb() *pb.Bet {
	return &pb.Bet{BetId: []byte(r.id), Area: r.area, Amount: r.amount, State: pb.BetState_BET_STATE_ACCEPTED}
}

// accepted 是本局已接受的一注。
type accepted struct {
	player ledger.PlayerID
	rec    *betRec
	area   rules.Area
	closed bool
	kind   sim.Kind // 結算的種類（輸、和局退注、派彩）
	ret    int64    // 結算後拿回的積分
}

// missed 是玩家離線時結算的結果，回來時放進快照。
type missed struct {
	seq uint64
	res *pb.MyResult
}

type core struct {
	cfg     coreConfig
	players map[ledger.PlayerID]string // 連線中的玩家與顯示名稱

	phase    pb.TablePhase
	draining bool
	paused   pb.PauseReason // 上次廣播的停桌原因

	// 目前的局。
	seq         uint64
	roundID     string
	seed        *fairness.Seed // 每局一個新的陣列：訊息直接引用它，重用會讓上一局的訊息帶出下一局的種子
	commit      *[32]byte
	result      sim.Result
	dealt       *pb.Dealt
	bets        []*accepted
	closesAt    time.Time
	dealUntil   time.Time
	retryAt     time.Time
	retryWait   time.Duration
	resultUntil time.Time

	totalsAt   time.Time // 排定的合計廣播；零值表示沒有
	lastTotals time.Time

	seen map[ledger.PlayerID]map[string]*betRec
	// 本局去重紀錄的全桌額度（table.md §5 檢查 3）：開局就在座的玩家各保有 BET_IDS_PER_ROUND 筆，離開時只留用掉的；
	// 之後才進來的玩家共用剩下的。reserved + late 不超過 Seats × BetIDsPerRound，所以每局記下的筆數也不超過。
	openSeats map[ledger.PlayerID]bool // 開局就在座、之後沒離開過的玩家
	reserved  int                      // 開局就在座的玩家佔的額度
	late      int                      // 之後才進來的玩家本局記下的筆數
	missed    map[ledger.PlayerID]missed
	history   []pb.Area
}

func newCore(cfg coreConfig) *core {
	if cfg.Stats == nil {
		cfg.Stats = noStats{}
	}
	return &core{
		cfg: cfg, phase: pb.TablePhase_TABLE_PHASE_PAUSED, paused: pb.PauseReason_PAUSE_REASON_NO_PLAYERS,
		players: map[ledger.PlayerID]string{},
		seen:    map[ledger.PlayerID]map[string]*betRec{}, missed: map[ledger.PlayerID]missed{},
	}
}

// --- 時間軸 ---

// deadline 是目前狀態的截止時刻（§4.2 的「各狀態的截止時刻」）。
func (c *core) deadline() (time.Time, bool) {
	switch c.phase {
	case pb.TablePhase_TABLE_PHASE_OPEN:
		return c.closesAt, true
	case pb.TablePhase_TABLE_PHASE_DEALING:
		return c.dealUntil, true
	case pb.TablePhase_TABLE_PHASE_SETTLING:
		return c.retryAt, true
	case pb.TablePhase_TABLE_PHASE_RESULT:
		return c.resultUntil, true
	case pb.TablePhase_TABLE_PHASE_UNSPECIFIED, pb.TablePhase_TABLE_PHASE_CLOSING,
		pb.TablePhase_TABLE_PHASE_VOID, pb.TablePhase_TABLE_PHASE_PAUSED:
	}
	return time.Time{}, false
}

// nextWake 是下一個要醒來的時刻；ok 為 false 表示只等事件。
func (c *core) nextWake() (at time.Time, ok bool) {
	at, ok = c.deadline()
	if !c.totalsAt.IsZero() && (!ok || c.totalsAt.Before(at)) {
		return c.totalsAt, true
	}
	return at, ok
}

// advance 把已到期的截止時刻推進完；處理任何事件之前先呼叫（§1）。每一輪都會離開目前狀態或把截止時刻往後移，所以會停。
func (c *core) advance(ctx context.Context, now time.Time) {
	for {
		at, ok := c.deadline()
		if !ok || now.Before(at) {
			break
		}
		switch c.phase { //nolint:exhaustive // deadline 只在這四個狀態回 true
		case pb.TablePhase_TABLE_PHASE_OPEN:
			c.closeBetting(ctx, now)
		case pb.TablePhase_TABLE_PHASE_DEALING, pb.TablePhase_TABLE_PHASE_SETTLING:
			c.settle(ctx, now)
		case pb.TablePhase_TABLE_PHASE_RESULT:
			c.openOrPause(now)
		}
	}
	if !c.totalsAt.IsZero() && !now.Before(c.totalsAt) {
		c.flushTotals(now)
	}
}

// --- 狀態轉移 ---

func (c *core) openOrPause(now time.Time) {
	if c.draining || len(c.players) == 0 {
		c.pause()
		return
	}
	// 開新局（§2）：先有種子與承諾，才廣播、才收注。
	c.seq++
	c.roundID = fmt.Sprintf("%s-%d", c.cfg.TableID, c.seq)
	seed := c.cfg.NewSeed()
	commit := fairness.Commit(&seed)
	c.seed, c.commit = &seed, &commit
	c.result, c.dealt, c.bets = sim.Result{}, nil, nil
	c.retryWait = closeRetryFirst
	c.totalsAt, c.lastTotals = time.Time{}, time.Time{}
	c.closesAt = now.Add(BetWindow)
	c.phase = pb.TablePhase_TABLE_PHASE_OPEN
	c.reserveSeats()
	c.forgetOld()
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_RoundOpened{RoundOpened: &pb.RoundOpened{
		RoundId: c.roundID, SeedCommit: c.commit[:], ClosesAtMs: c.closesAt.UnixMilli(),
	}}})
}

// forgetOld 丟掉保留範圍以前的去重紀錄與沒人來看的結果。
func (c *core) forgetOld() {
	for p, recs := range c.seen {
		for id, rec := range recs {
			if rec.seq+dedupeRounds < c.seq {
				delete(recs, id)
			}
		}
		if len(recs) == 0 {
			delete(c.seen, p)
		}
	}
	for p, m := range c.missed {
		if m.seq+dedupeRounds < c.seq {
			delete(c.missed, p)
		}
	}
}

// closeBetting：下注截止 → 已截止 → 發牌。第一版沒有處理中的扣款，所以立刻發牌。
func (c *core) closeBetting(ctx context.Context, now time.Time) {
	c.phase = pb.TablePhase_TABLE_PHASE_CLOSING
	if !c.totalsAt.IsZero() {
		c.flushTotals(now)
	}
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_BettingClosed{BettingClosed: &pb.BettingClosed{RoundId: c.roundID}}})
	if err := c.cfg.Ledger.CloseEscrow(ctx, ledger.RoundID(c.roundID)); err != nil {
		// 只是多一道防線（收注已經停了），不影響這局。
		c.cfg.Logger.ErrorContext(ctx, "關閉託管失敗", "round_id", c.roundID, "err", err)
	}
	// 在這之前不呼叫 sim.Deal：收注與作廢都不可能依據牌（game-rules §7.1 前提 4）。
	cards := sim.Deal(c.seed)
	c.result = sim.Resolve(cards)
	c.phase = pb.TablePhase_TABLE_PHASE_DEALING
	dealt := dealtCards(cards, c.result, now)
	c.dealUntil = time.UnixMilli(dealt[len(dealt)-1].GetRevealAtMs()).Add(DealPause)
	c.dealt = &pb.Dealt{
		RoundId: c.roundID, Cards: dealt, Winner: pb.Area(c.result.Outcome),
		PlayerPoints: uint32(c.result.PlayerPoint), BankerPoints: uint32(c.result.BankerPoint), DealUntilMs: c.dealUntil.UnixMilli(),
	}
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_Dealt{Dealt: c.dealt}})
}

// dealtCards 是依翻牌順序的牌（game-rules §3）：閒、莊、閒、莊，再來是補牌。
func dealtCards(cards [rules.Positions]sim.Card, res sim.Result, start time.Time) []*pb.DealtCard {
	side := [rules.Positions]pb.Area{
		pb.Area_AREA_PLAYER, pb.Area_AREA_BANKER, pb.Area_AREA_PLAYER, pb.Area_AREA_BANKER,
		pb.Area_AREA_BANKER, pb.Area_AREA_BANKER,
	}
	if res.PlayerDrew {
		side[rules.InitialCards] = pb.Area_AREA_PLAYER
	}
	out := make([]*pb.DealtCard, res.Used)
	at := start
	for i := range out {
		if i < rules.InitialCards {
			at = at.Add(DealFirstFour)
		} else {
			at = at.Add(DealThirdCard)
		}
		out[i] = &pb.DealtCard{Card: uint32(cards[i]), Side: side[i], RevealAtMs: at.UnixMilli()}
	}
	return out
}

// settle 結算本局每一筆還沒了結的注；同一個交易鍵只生效一次，所以沒成功的可以一直重送。全部了結才進結果。
func (c *core) settle(ctx context.Context, now time.Time) {
	c.phase = pb.TablePhase_TABLE_PHASE_SETTLING
	open := 0
	for _, b := range c.bets {
		if b.closed {
			continue
		}
		if err := c.closeBet(ctx, b); err != nil {
			c.cfg.Logger.ErrorContext(ctx, "結算一注失敗，稍後重試", "round_id", c.roundID, "err", err)
			open++
		}
	}
	if open > 0 { // 發牌之後不作廢，一直重試（§2）
		c.retryAt = now.Add(c.retryWait)
		c.retryWait = min(2*c.retryWait, closeRetryCap)
		return
	}
	c.showResult(ctx, now)
}

func (c *core) closeBet(ctx context.Context, b *accepted) error {
	st, err := sim.Settle(b.area, int64(b.rec.amount), c.result.Outcome)
	if err != nil {
		return fmt.Errorf("settle: %w", err)
	}
	if err := c.cfg.Ledger.CloseBet(ctx, ledger.Close{
		Ref: ledger.Ref{Player: b.player, Bet: betKey(b.rec.id)}, Round: ledger.RoundID(c.roundID), Settlement: st,
	}); err != nil {
		return fmt.Errorf("close bet: %w", err)
	}
	b.closed, b.kind, b.ret = true, st.Kind, st.Return()
	return nil
}

func (c *core) showResult(ctx context.Context, now time.Time) {
	c.phase = pb.TablePhase_TABLE_PHASE_RESULT
	c.resultUntil = now.Add(ResultHold)
	if c.draining {
		c.resultUntil = now
	}
	winner := pb.Area(c.result.Outcome)
	c.history = append(c.history, winner)
	if len(c.history) > historyLen {
		c.history = slices.Clone(c.history[len(c.history)-historyLen:])
	}
	if len(c.bets) > 0 { // 營運統計：一手的注都歸發完牌的時刻（RULES.md「營運統計」）
		c.cfg.Stats.Settled(c.roundID, c.dealUntil, c.settledBets())
	}
	// 局紀錄：第一版只進日誌（種子此時公開，之後可以重算這一局）。
	c.cfg.Logger.InfoContext(ctx, "一局結束", "round_id", c.roundID, "winner", winner.String(), "bets", len(c.bets),
		"seed", hex.EncodeToString(c.seed[:]), "commit", hex.EncodeToString(c.commit[:]))
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_RoundResult{RoundResult: &pb.RoundResult{
		RoundId: c.roundID, Seed: c.seed[:], Winner: winner, ResultUntilMs: c.resultUntil.UnixMilli(), Paid: c.paid(),
	}}})
	told := map[ledger.PlayerID]bool{}
	for _, b := range c.bets {
		if told[b.player] {
			continue
		}
		told[b.player] = true
		res := c.myResult(ctx, b.player)
		if _, on := c.players[b.player]; !on {
			c.missed[b.player] = missed{seq: c.seq, res: res}
			continue
		}
		c.cfg.Out.send(b.player, &pb.ServerMessage{Payload: &pb.ServerMessage_MyResult{MyResult: res}})
	}
}

// myResult 是這位玩家本局的結果；本局沒有他的注時回 nil。
func (c *core) myResult(ctx context.Context, p ledger.PlayerID) *pb.MyResult {
	res := &pb.MyResult{RoundId: c.roundID, Seed: c.seed[:], Winner: pb.Area(c.result.Outcome), Balance: c.balance(ctx, p)}
	for _, b := range c.bets {
		if b.player == p {
			res.Returns = append(res.Returns, &pb.BetReturn{
				BetId: []byte(b.rec.id), Area: b.rec.area, Amount: b.rec.amount, Returned: uint32(b.ret),
			})
		}
	}
	if len(res.GetReturns()) == 0 {
		return nil
	}
	return res
}

func (c *core) pause() {
	c.phase = pb.TablePhase_TABLE_PHASE_PAUSED
	c.paused = pb.PauseReason_PAUSE_REASON_UNSPECIFIED // 剛進停桌，一定廣播一次
	c.announcePause()
}

// announcePause 在停桌原因改變時廣播（§4.2 第 6 條）。
func (c *core) announcePause() {
	reason := pb.PauseReason_PAUSE_REASON_NO_PLAYERS
	if c.draining {
		reason = pb.PauseReason_PAUSE_REASON_DRAINING
	}
	if c.phase != pb.TablePhase_TABLE_PHASE_PAUSED || reason == c.paused {
		return
	}
	c.paused = reason
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_TablePaused{TablePaused: &pb.TablePaused{Reason: reason}}})
}

// drain 開始排空（§10）：還沒有注的局作廢，其他的打完，之後不再開局。
func (c *core) drain(ctx context.Context, now time.Time) {
	c.advance(ctx, now)
	c.draining = true
	switch c.phase { //nolint:exhaustive // 其他狀態照常打完（T-DR）
	case pb.TablePhase_TABLE_PHASE_OPEN:
		if len(c.bets) > 0 {
			return
		}
		c.phase = pb.TablePhase_TABLE_PHASE_VOID
		c.cfg.Stats.Voided(c.roundID, now)
		c.cfg.Logger.InfoContext(ctx, "一局作廢", "round_id", c.roundID, "reason", "draining",
			"seed", hex.EncodeToString(c.seed[:]), "commit", hex.EncodeToString(c.commit[:]))
		c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_RoundVoided{RoundVoided: &pb.RoundVoided{
			RoundId: c.roundID, Reason: pb.VoidReason_VOID_REASON_DRAINING, Seed: c.seed[:],
		}}})
		c.pause()
	case pb.TablePhase_TABLE_PHASE_RESULT:
		c.pause()
	case pb.TablePhase_TABLE_PHASE_PAUSED:
		c.announcePause()
	}
}

// drained 回報排空是否完成。
func (c *core) drained() bool { return c.draining && c.phase == pb.TablePhase_TABLE_PHASE_PAUSED }

// --- 玩家進出 ---

// join 加入一位玩家（重連也是），第一則送快照；停桌中且可以開局就開新局。
// 呼叫端要先 advance 再登記連線，否則到期的廣播會搶在快照之前。
// join 讓一位玩家坐上牌桌並送快照。入座和帳本的入座是同一件事：第一次見到的玩家在這裡發積分，
// 坐著的期間記憶體帳本不會移除他（game-rules §6）。帳本拒絕時什麼都沒變。
func (c *core) join(ctx context.Context, now time.Time, p ledger.PlayerID, name string) error {
	if err := c.cfg.Ledger.Seat(ctx, p); err != nil {
		return fmt.Errorf("入座：%w", err)
	}
	c.advance(ctx, now)
	c.players[p] = name
	c.cfg.Out.send(p, &pb.ServerMessage{Payload: &pb.ServerMessage_TableSnapshot{TableSnapshot: c.snapshot(ctx, now, p)}})
	if c.phase == pb.TablePhase_TABLE_PHASE_PAUSED && !c.draining {
		c.openOrPause(now)
	}
	return nil
}

// leave 讓一位玩家離開牌桌；他的注照常處理。開局就在座的玩家離開時，全桌額度只留他這局用掉的（見 reserveSeats）。
func (c *core) leave(ctx context.Context, p ledger.PlayerID) {
	if _, ok := c.players[p]; !ok {
		return
	}
	delete(c.players, p)
	if c.openSeats[p] {
		delete(c.openSeats, p)
		c.reserved -= BetIDsPerRound - c.idsThisRound(p)
	}
	if err := c.cfg.Ledger.Unseat(ctx, p); err != nil {
		c.cfg.Logger.ErrorContext(ctx, "離座失敗", "err", err)
	}
}

// reserveSeats 在開局時替在座的玩家各保留 BET_IDS_PER_ROUND 筆全桌額度：之後別人同一局進進出出把額度用完，
// 擋下的只有開局之後才進來的人（table.md §5 檢查 3）。
func (c *core) reserveSeats() {
	c.openSeats = make(map[ledger.PlayerID]bool, len(c.players))
	for p := range c.players {
		c.openSeats[p] = true
	}
	c.reserved, c.late = len(c.players)*BetIDsPerRound, 0
}

func (c *core) snapshot(ctx context.Context, now time.Time, p ledger.PlayerID) *pb.TableSnapshot {
	s := &pb.TableSnapshot{
		ProtocolVersion: ProtocolVersion, ServerTimeMs: now.UnixMilli(), TableId: c.cfg.TableID, Phase: c.phase,
		History: c.history, Balance: c.balance(ctx, p), ServerBuild: c.cfg.ServerBuild, DisplayName: c.players[p],
	}
	s.LastResult = c.unseenResult(ctx, p)
	if c.phase == pb.TablePhase_TABLE_PHASE_PAUSED {
		s.PauseReason = c.paused
		return s
	}
	s.RoundId, s.SeedCommit, s.ClosesAtMs = c.roundID, c.commit[:], c.closesAt.UnixMilli()
	s.Dealt, s.Totals = c.dealt, c.totals()
	for _, b := range c.bets {
		if b.player == p {
			s.MyBets = append(s.MyBets, b.rec.pb())
		}
	}
	if c.phase == pb.TablePhase_TABLE_PHASE_RESULT {
		s.ResultUntilMs = c.resultUntil.UnixMilli()
	}
	return s
}

// unseenResult 是快照的 last_result：這位玩家有注、還沒看過的最近一局結果（protocol.md §5.2）。快照附哪一局只在這裡決定，
// 原本兩處各寫一次，結果展示中重連時本局的空結果蓋掉了離線那局（lessons L-803）。
// 結果展示中、本局自己有注時附本局；否則附離線時結算、還沒附過的那局。離線那局不論從哪一支附出去都算附過、要刪：
// 本局結算時他離線、又在同一局的結果展示中回來，附的本局就是離線那局，不刪的話之後每次重連都會再附一次（lessons L-803）。
// 離線那局比本局舊、本局又有注的情況不會發生：本局押得進去，表示他開局後在線上，那時的快照已經附過離線那局。
func (c *core) unseenResult(ctx context.Context, p ledger.PlayerID) *pb.MyResult {
	if c.phase == pb.TablePhase_TABLE_PHASE_RESULT {
		if r := c.myResult(ctx, p); r != nil {
			if m, ok := c.missed[p]; ok && m.seq == c.seq {
				delete(c.missed, p)
			}
			return r
		}
	}
	m, ok := c.missed[p]
	if !ok {
		return nil
	}
	delete(c.missed, p)
	return m.res
}

// balance 讀餘額；讀不到時記錯誤並回 0（記憶體帳本不會發生）。
func (c *core) balance(ctx context.Context, p ledger.PlayerID) uint64 {
	b, err := c.cfg.Ledger.Balance(ctx, p)
	if err != nil {
		c.cfg.Logger.ErrorContext(ctx, "讀餘額失敗", "err", err)
	}
	return uint64(max(b, 0))
}

// --- 下注（§5）---

func (c *core) bet(ctx context.Context, now time.Time, p ledger.PlayerID, cmd *pb.PlaceBet) {
	c.advance(ctx, now)
	id := string(cmd.GetBetId())
	if rec, ok := c.seen[p][id]; ok { // 1. 去重排在局號與狀態之前
		if rec.round != cmd.GetRoundId() || rec.area != cmd.GetArea() || rec.amount != cmd.GetAmount() {
			c.reject(p, cmd, pb.BetRejectReason_BET_REJECT_REASON_BET_ID_CONFLICT, false)
			return
		}
		c.reply(ctx, p, rec, true)
		return
	}
	if c.roundID == "" || cmd.GetRoundId() != c.roundID { // 2
		c.reject(p, cmd, pb.BetRejectReason_BET_REJECT_REASON_ROUND_MISMATCH, false)
		return
	}
	if c.idsThisRound(p) >= BetIDsPerRound { // 3
		c.reject(p, cmd, pb.BetRejectReason_BET_REJECT_REASON_TOO_MANY_BETS, false)
		return
	}
	// 3 的全桌那一半：離開就空出座位，同一局可以換人，所以每局記下的筆數要另外設上限，
	// 去重紀錄才會照 §5 停在 (DEDUPE_ROUNDS + 1) × TABLE_SEATS × BET_IDS_PER_ROUND 筆。開局就在座的玩家不受影響。
	if !c.openSeats[p] && c.reserved+c.late >= Seats*BetIDsPerRound {
		c.reject(p, cmd, pb.BetRejectReason_BET_REJECT_REASON_BUSY, false)
		return
	}
	area, reason := c.check(p, cmd) // 4–7
	if reason == 0 {
		var final bool
		if reason, final = c.debit(ctx, p, cmd, area); !final { // 9：沒有確定結果，不記入去重紀錄
			c.reject(p, cmd, reason, false)
			return
		}
	}
	rec := &betRec{seq: c.seq, round: c.roundID, id: id, area: cmd.GetArea(), amount: cmd.GetAmount(), reason: reason}
	if c.seen[p] == nil {
		c.seen[p] = map[string]*betRec{}
	}
	c.seen[p][id] = rec
	if !c.openSeats[p] {
		c.late++
	}
	if reason == 0 {
		c.bets = append(c.bets, &accepted{player: p, rec: rec, area: area})
		c.cfg.Stats.Accepted(c.roundID, p, betKey(id), now)
		if c.totalsAt.IsZero() {
			c.totalsAt = now
			if next := c.lastTotals.Add(totalsEvery); next.After(now) {
				c.totalsAt = next
			}
		}
	}
	c.reply(ctx, p, rec, false)
}

func (c *core) idsThisRound(p ledger.PlayerID) int {
	n := 0
	for _, rec := range c.seen[p] {
		if rec.seq == c.seq {
			n++
		}
	}
	return n
}

// check 是檢查 4～7：狀態、區、積分、上限。通過回 0。
func (c *core) check(p ledger.PlayerID, cmd *pb.PlaceBet) (rules.Area, pb.BetRejectReason) {
	switch c.phase {
	case pb.TablePhase_TABLE_PHASE_OPEN:
	case pb.TablePhase_TABLE_PHASE_VOID:
		return 0, pb.BetRejectReason_BET_REJECT_REASON_ROUND_VOID
	case pb.TablePhase_TABLE_PHASE_PAUSED:
		return 0, pb.BetRejectReason_BET_REJECT_REASON_TABLE_PAUSED
	case pb.TablePhase_TABLE_PHASE_UNSPECIFIED, pb.TablePhase_TABLE_PHASE_CLOSING, pb.TablePhase_TABLE_PHASE_DEALING,
		pb.TablePhase_TABLE_PHASE_SETTLING, pb.TablePhase_TABLE_PHASE_RESULT:
		return 0, pb.BetRejectReason_BET_REJECT_REASON_LATE
	}
	area, ok := areas[cmd.GetArea()]
	if !ok {
		return 0, pb.BetRejectReason_BET_REJECT_REASON_BAD_AREA
	}
	amount := int64(cmd.GetAmount())
	if amount <= 0 || amount%rules.Unit != 0 {
		return 0, pb.BetRejectReason_BET_REJECT_REASON_BAD_AMOUNT
	}
	for _, b := range c.bets {
		if b.player == p && b.area == area {
			amount += int64(b.rec.amount)
		}
	}
	if amount > rules.Limit(area) {
		return 0, pb.BetRejectReason_BET_REJECT_REASON_OVER_LIMIT
	}
	return area, 0
}

// areas 把協定的區對到規則的區；未知的值不在表裡。
var areas = map[pb.Area]rules.Area{
	pb.Area_AREA_PLAYER: rules.AreaPlayer, pb.Area_AREA_BANKER: rules.AreaBanker, pb.Area_AREA_TIE: rules.AreaTie,
}

// debit 向帳本扣款。final 為 false 表示沒有確定結果，這則訊息當作沒被處理。
func (c *core) debit(ctx context.Context, p ledger.PlayerID, cmd *pb.PlaceBet, area rules.Area) (reason pb.BetRejectReason, final bool) {
	err := c.cfg.Ledger.PlaceBet(ctx, ledger.Bet{
		Ref: ledger.Ref{Player: p, Bet: betKey(string(cmd.GetBetId()))}, Round: ledger.RoundID(c.roundID), Area: area, Stake: int64(cmd.GetAmount()),
	})
	switch {
	case err == nil:
		return 0, true
	case errors.Is(err, ledger.ErrInsufficient):
		return pb.BetRejectReason_BET_REJECT_REASON_INSUFFICIENT_BALANCE, true
	case errors.Is(err, ledger.ErrEscrowClosed):
		return pb.BetRejectReason_BET_REJECT_REASON_LATE, true
	case errors.Is(err, ledger.ErrKeyConflict): // 重用了保留範圍以前的 bet_id；帳本是最後一道去重
		return pb.BetRejectReason_BET_REJECT_REASON_BET_ID_CONFLICT, false
	case errors.Is(err, ledger.ErrFull): // 記憶體帳本到了上界、沒有記錄：當作沒被處理，稍後可以再送
		return pb.BetRejectReason_BET_REJECT_REASON_BUSY, false
	default:
		c.cfg.Logger.ErrorContext(ctx, "扣款失敗", "round_id", c.roundID, "err", err)
		return pb.BetRejectReason_BET_REJECT_REASON_BUSY, false
	}
}

func (c *core) reply(ctx context.Context, p ledger.PlayerID, rec *betRec, resent bool) {
	if rec.reason != 0 {
		c.cfg.Out.send(p, rejectedMsg(rec.round, []byte(rec.id), rec.reason, resent))
		return
	}
	c.cfg.Out.send(p, &pb.ServerMessage{Payload: &pb.ServerMessage_BetAccepted{BetAccepted: &pb.BetAccepted{
		RoundId: rec.round, Bet: rec.pb(), Balance: c.balance(ctx, p), Resent: resent,
	}}})
}

func (c *core) reject(p ledger.PlayerID, cmd *pb.PlaceBet, reason pb.BetRejectReason, resent bool) {
	c.cfg.Out.send(p, rejected(cmd, reason, resent))
}

func rejected(cmd *pb.PlaceBet, reason pb.BetRejectReason, resent bool) *pb.ServerMessage {
	return rejectedMsg(cmd.GetRoundId(), cmd.GetBetId(), reason, resent)
}

func rejectedMsg(round string, id []byte, reason pb.BetRejectReason, resent bool) *pb.ServerMessage {
	return &pb.ServerMessage{Payload: &pb.ServerMessage_BetRejected{BetRejected: &pb.BetRejected{
		RoundId: round, BetId: id, Reason: reason, Resent: resent,
	}}}
}

// betKey 是帳本用的 bet_id：16 進位，不會有帳本分段用的「/」。
func betKey(id string) ledger.BetID { return ledger.BetID(hex.EncodeToString([]byte(id))) }

// --- 全桌合計 ---

func (c *core) flushTotals(now time.Time) {
	c.totalsAt, c.lastTotals = time.Time{}, now
	c.cfg.Out.broadcast(&pb.ServerMessage{Payload: &pb.ServerMessage_TableTotals{TableTotals: &pb.TableTotals{
		RoundId: c.roundID, Totals: c.totals(),
	}}})
}

// totals 是各區的押注合計與人數；paid 是各區拿回的積分合計。沒有注的區不列。
func (c *core) totals() []*pb.AreaTotal {
	return c.perArea(func(b *accepted) uint64 { return uint64(b.rec.amount) })
}

func (c *core) paid() []*pb.AreaTotal {
	return c.perArea(func(b *accepted) uint64 { return uint64(b.ret) })
}

func (c *core) perArea(amount func(*accepted) uint64) []*pb.AreaTotal {
	var out []*pb.AreaTotal
	for _, area := range []pb.Area{pb.Area_AREA_PLAYER, pb.Area_AREA_BANKER, pb.Area_AREA_TIE} {
		t := &pb.AreaTotal{Area: area}
		who := map[ledger.PlayerID]bool{}
		for _, b := range c.bets {
			if b.rec.area == area {
				t.Amount += amount(b)
				who[b.player] = true
			}
		}
		if len(who) > 0 {
			t.Players = uint32(len(who))
			out = append(out, t)
		}
	}
	return out
}
