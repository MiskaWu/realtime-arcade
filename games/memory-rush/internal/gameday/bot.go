package gameday

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// SeatReader 是對帳要讀的伺服器帳：落庫的座位（store.Postgres、store.Memory 都實作）。
type SeatReader interface {
	SeatsByPlayers(ctx context.Context, playerIDs []string) ([]store.PlayerSeat, error)
}

// Config 是 Run 的參數。
type Config struct {
	Base     string       // 服務根，例如 http://127.0.0.1:8080
	HTTP     *http.Client // nil 用 http.DefaultClient
	DialHTTP *http.Client // WebSocket 握手用；nil 用預設
	Plan     *Plan
	Seats    SeatReader
	Clock    clock.Clock
	Logger   *slog.Logger
	// PersistWait 是演練結束後等伺服器把最後幾局落庫的上限（預設 30 秒）。
	PersistWait time.Duration
	// ServerLog 是伺服器的 JSON 日誌；不是 nil 時，裡面的錯誤（ERROR）照訊息分類計數，有就不算通過。
	ServerLog func() (io.ReadCloser, error)
	// Intercept 不是 nil 時，bot 收到的每則訊息先交給它（測試用來注入伺服器的錯，確認對帳會紅）。
	Intercept func(bot string, msg *pb.ServerMessage)
}

// 局內的保險：一局最多重連幾次、登入重試幾次。
const (
	maxReconnects    = 30
	maxLoginAttempts = 4
	loginBackoff     = 500 * time.Millisecond
	pingEvery        = 2 * time.Second
)

// errReconnect 是 bot 自己決定斷線重連（網路不穩族群）或惡意輸入被關線，不算錯誤。
var (
	errReconnect         = errors.New("重連")
	errTooManyReconnects = errors.New("一局的重連次數超過上限")
)

// Run 讓計畫裡的 bot 同時上線，打到時間到（打完手上那一局才停），再和伺服器的帳對帳。
func Run(ctx context.Context, cfg Config) (*Result, error) {
	if cfg.PersistWait == 0 {
		cfg.PersistWait = 30 * time.Second
	}
	clk := cfg.Clock
	res := &Result{
		Schema: ResultSchema, Game: GameID, Scenario: cfg.Plan.Scenario, ScenarioSHA256: cfg.Plan.ScenarioSHA256,
		ServerSource: "PostgreSQL match_players（伺服器落庫的每局每座位）", Bots: len(cfg.Plan.Bots),
		Populations: map[string]int{}, Errors: map[string]int{},
	}
	start := clk.Now()
	res.StartedAt = start.UTC().Format(time.RFC3339)
	deadline := start.Add(time.Duration(cfg.Plan.Duration))
	cli := &botclient.Client{Base: cfg.Base, HTTP: cfg.HTTP, DialHTTP: cfg.DialHTTP}
	bots := make([]*bot, len(cfg.Plan.Bots))
	var wg sync.WaitGroup
	for i := range cfg.Plan.Bots {
		spec := cfg.Plan.Bots[i]
		res.Populations[spec.Population]++
		b := &bot{spec: spec, cli: cli, clk: clk, rng: newRNG(spec.Seed, uint64(i)), errors: map[string]int{}, intercept: cfg.Intercept}
		bots[i] = b
		wg.Go(func() { b.run(ctx, deadline) })
	}
	wg.Wait()

	var (
		recs    []SeatRecord
		players []string
		acks    []time.Duration
	)
	for _, b := range bots {
		recs = append(recs, b.records...)
		if b.playerID != "" {
			players = append(players, b.playerID)
		}
		acks = append(acks, b.acks...)
		res.Reconnects += b.reconnects
		res.Malicious.Sent += b.mal.Sent
		res.Malicious.Rejected += b.mal.Rejected
		res.Malicious.Closed += b.mal.Closed
		res.Malicious.Accepted += b.mal.Accepted
		res.Malicious.Unanswered += b.mal.Unanswered
		for k, v := range b.mal.Kinds {
			if res.Malicious.Kinds == nil {
				res.Malicious.Kinds = map[string]int{}
			}
			res.Malicious.Kinds[k] += v
		}
		for k, v := range b.errors {
			res.Errors[k] += v
		}
	}
	res.Ack = latency(acks)
	server, err := waitPersisted(ctx, cfg, recs, players)
	if err != nil {
		return res, err
	}
	Reconcile(res, recs, server)
	if cfg.ServerLog != nil {
		res.ServerSource += "；伺服器日誌的錯誤"
		if err := countServerErrors(res, cfg.ServerLog); err != nil {
			return res, err
		}
	}
	res.EndedAt = clk.Now().UTC().Format(time.RFC3339)
	res.finish()
	cfg.Logger.InfoContext(ctx, "演練結束", "game", GameID, "ok", res.OK, "verdict", res.Verdict)
	return res, nil
}

// waitPersisted 等到每一局打完的帳都落庫（伺服器在局終後非同步寫入），或到 PersistWait 為止，回傳伺服器的列。
func waitPersisted(ctx context.Context, cfg Config, recs []SeatRecord, players []string) ([]store.PlayerSeat, error) {
	if len(players) == 0 {
		return nil, nil
	}
	want := map[seatKey]bool{}
	for _, r := range recs {
		if r.Complete {
			want[seatKey{r.PlayerID, r.MatchID}] = true
		}
	}
	until := cfg.Clock.Now().Add(cfg.PersistWait)
	for {
		rows, err := cfg.Seats.SeatsByPlayers(ctx, players)
		if err != nil {
			return nil, fmt.Errorf("讀伺服器的座位: %w", err)
		}
		have := 0
		for _, s := range rows {
			if want[seatKey{s.PlayerID, s.MatchID}] {
				have++
			}
		}
		if have >= len(want) || !cfg.Clock.Now().Before(until) {
			return rows, nil
		}
		if !sleep(ctx, cfg.Clock, 500*time.Millisecond) {
			return rows, nil
		}
	}
}

// bot 是一個演練 bot：登入一次，一局接一局打到時間到。欄位只由自己的 goroutine 改。
type bot struct {
	spec Bot
	cli  *botclient.Client
	clk  clock.Clock
	rng  *rng

	playerID   string
	records    []SeatRecord
	acks       []time.Duration
	reconnects int
	mal        MaliciousStats
	errors     map[string]int
	intercept  func(bot string, msg *pb.ServerMessage)
}

// addrPattern 是錯誤訊息裡的位址與埠號：每條連線不同，不拿掉的話同一種錯誤會拆成很多類。
var addrPattern = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}:\d+|\[[0-9a-fA-F:.]+\]:\d+`)

func (b *bot) fail(stage string, err error) {
	msg := addrPattern.ReplaceAllString(err.Error(), "<位址>")
	if len(msg) > 160 {
		msg = strings.ToValidUTF8(msg[:160], "")
	}
	b.errors[stage+": "+msg]++
}

func (b *bot) run(ctx context.Context, deadline time.Time) {
	login, err := b.login(ctx)
	if err != nil {
		if ctx.Err() == nil {
			b.fail("login", err)
		}
		return
	}
	b.playerID = login.GetPlayerId()
	for n := uint64(0); b.clk.Now().Before(deadline) && ctx.Err() == nil; n++ {
		join, err := b.cli.Join(ctx, login.GetAccessToken())
		if err != nil {
			if ctx.Err() == nil {
				b.fail("join", err)
				sleep(ctx, b.clk, time.Second)
			}
			continue
		}
		rec, err := b.play(ctx, join, n)
		b.records = append(b.records, *rec)
		if err != nil && ctx.Err() == nil {
			b.fail("play", err)
		}
	}
}

// login 照 protocol.md §6 重試伺服器忙（503）與內部錯誤（500）；限流不重試，演練設定錯了要看得到。
func (b *bot) login(ctx context.Context) (*pb.GuestLoginResponse, error) {
	for attempt := 1; ; attempt++ {
		resp, err := b.cli.Login(ctx, b.spec.Name)
		var apiErr *botclient.APIError
		if err == nil || !errors.As(err, &apiErr) || attempt >= maxLoginAttempts ||
			apiErr.Status != http.StatusServiceUnavailable && apiErr.Status != http.StatusInternalServerError {
			return resp, err //nolint:wrapcheck // 原樣回報，結果檔依錯誤字串分類
		}
		if !sleep(ctx, b.clk, max(apiErr.RetryAfter, loginBackoff)) {
			return nil, ctx.Err() //nolint:wrapcheck // 演練結束
		}
	}
}

// play 打完一局：斷線（自己斷的、被關的）就以同一張房間票重連，直到收到 RoundResult。
func (b *bot) play(ctx context.Context, join *pb.JoinMatchResponse, n uint64) (*SeatRecord, error) {
	seat := uint8(join.GetSeat())
	m := &match{
		bot: b, seat: seat, mirror: botclient.NewMirror(),
		ai:      botai.New(seat, b.spec.Seed^(n+1)*0x9e3779b97f4a7c15, botai.Config{MinGap: b.spec.Play.MinGap, MaxGap: b.spec.Play.MaxGap, Bet: b.spec.Play.Bet, Jitter: botai.Default.Jitter}),
		bullets: map[uint32]uint64{}, attacks: map[uint32]int{}, sent: map[uint32]time.Time{},
		rec: &SeatRecord{Bot: b.spec.Name, Population: b.spec.Population, PlayerID: b.playerID, MatchID: join.GetMatchId(), Seat: seat},
	}
	m.mirror.View.Seat = seat
	for range maxReconnects {
		ws, err := b.cli.Dial(ctx, join)
		if err != nil {
			return m.rec, fmt.Errorf("連線: %w", err)
		}
		done, err := m.session(ctx, ws)
		_ = ws.CloseNow()
		m.unanswered()
		if done {
			return m.rec, nil
		}
		if !errors.Is(err, errReconnect) {
			return m.rec, err
		}
		b.reconnects++
	}
	return m.rec, fmt.Errorf("%w（%d 次）", errTooManyReconnects, maxReconnects)
}

// match 是一局的狀態：鏡像給 botai 用，帳（chips、wagered、paidOut、bullets）只由自己座位的事件推進。
type match struct {
	bot    *bot
	seat   uint8
	mirror *botclient.Mirror
	ai     *botai.Bot
	rec    *SeatRecord

	seen                   bool // 收過快照
	fresh                  bool // 這條連線還沒收過快照
	chips, wagered, paidOt uint64
	bullets                map[uint32]uint64 // 自己在飛的子彈 → 押注
	maxSeq, lastAcked      uint32
	attacks                map[uint32]int // 惡意開火的序號 → 還沒有回覆的則數
	nextAttack             int
	garbageSent            bool

	mu   sync.Mutex
	sent map[uint32]time.Time // 開火序號 → 實際寫出的時刻（送出延遲之後）
}

// session 跑一條連線：回 true 表示收到 RoundResult 且伺服器正常關線；回 errReconnect 表示要重連。
func (m *match) session(ctx context.Context, ws *websocket.Conn) (bool, error) {
	b := m.bot
	ctx, cancel := context.WithCancel(ctx)
	out := newSender(ctx, ws, b.spec.Network.SendDelayMs, b.spec.Seed+uint64(b.reconnects)+1, b.clk, m.wrote)
	defer func() {
		cancel() // 先取消：送出協程可能正在延遲裡等
		out.stop()
	}()
	m.connected()
	msgs, readErr := readLoop(ctx, ws)
	ping := b.clk.NewTicker(pingEvery)
	defer ping.Stop()
	var reconnect, attack <-chan time.Time
	if every := time.Duration(b.spec.Network.ReconnectEvery); every > 0 {
		t := b.clk.NewTimer(every/2 + time.Duration(b.rng.Int64N(int64(every)))) // 0.5–1.5 倍，bot 之間錯開
		defer t.Stop()
		reconnect = t.C
	}
	if b.spec.Malicious != nil {
		t := b.clk.NewTicker(time.Duration(b.spec.Malicious.Every))
		defer t.Stop()
		attack = t.C
	}
	for {
		select {
		case <-ping.C:
			out.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}}, 0)
		case <-reconnect:
			if !m.rec.Complete {
				return false, errReconnect
			}
		case <-attack:
			m.attack(out)
		case msg, ok := <-msgs:
			if !ok {
				return m.closed(<-readErr)
			}
			if b.intercept != nil {
				b.intercept(b.spec.Name, msg)
			}
			m.handle(msg, out)
		}
	}
}

// closed 判斷連線結束的原因：局終後的正常關線是打完；惡意輸入被關線、慢用戶端被踢都重連。
func (m *match) closed(err error) (bool, error) {
	st := websocket.CloseStatus(err)
	switch {
	case m.rec.Complete && st == websocket.StatusNormalClosure:
		return true, nil
	case m.garbageSent && st == closeBadMessage:
		m.garbageSent = false
		m.bot.mal.Closed++
		return false, errReconnect
	case st == closeSlowConsumer:
		return false, errReconnect
	}
	return false, fmt.Errorf("連線在局終前結束（關線碼 %d）: %w", st, err)
}

// 關線碼（protocol.md §6）。
const (
	closeBadMessage   websocket.StatusCode = 4003
	closeSlowConsumer websocket.StatusCode = 4008
)

func (m *match) handle(msg *pb.ServerMessage, out *sender) {
	switch p := msg.GetPayload().(type) {
	case *pb.ServerMessage_Snapshot:
		m.mirror.ApplySnapshot(p.Snapshot)
		m.ai.SetSeq(m.mirror.View.LastClientSeq)
		m.rebase(p.Snapshot)
	case *pb.ServerMessage_Frame:
		m.mirror.ApplyFrame(p.Frame)
		for _, e := range p.Frame.GetEvents() {
			m.apply(e)
		}
		if m.seen && !m.rec.Complete {
			if f, ok := m.ai.Decide(&m.mirror.View); ok {
				m.maxSeq = max(m.maxSeq, f.ClientSeq)
				out.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{ClientSeq: f.ClientSeq, Angle: f.Angle, Bet: f.Bet}}}, f.ClientSeq)
			}
		}
	case *pb.ServerMessage_FireRejected:
		seq := p.FireRejected.GetClientSeq()
		m.ack(seq)
		if m.attacks[seq] > 0 {
			m.attacks[seq]--
			m.bot.mal.Rejected++
		}
	case *pb.ServerMessage_RoundResult:
		m.finish(p.RoundResult)
	case *pb.ServerMessage_Error:
		// 亂碼換來的 INVALID_ARGUMENT 是預期的（伺服器先送錯誤再關線，protocol.md §6），其他的才是 bot 錯誤。
		if !m.garbageSent || p.Error.GetCode() != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
			m.bot.fail("ws", fmt.Errorf("伺服器回錯誤 %s", p.Error.GetCode())) //nolint:err113 // 只用來分類計數
		}
	}
}

// apply 用自己座位的事件推進帳（game-rules §10）：開火扣籌碼、命中計押注與派彩、逾時退回押注。
func (m *match) apply(e *pb.Event) {
	switch k := e.GetKind().(type) {
	case *pb.Event_BulletFired:
		f := k.BulletFired
		if uint8(f.GetSeat()) != m.seat {
			return
		}
		m.chips -= uint64(f.GetBet())
		m.rec.Fired += uint64(f.GetBet())
		m.bullets[f.GetBulletId()] = uint64(f.GetBet())
		m.lastAcked = max(m.lastAcked, f.GetClientSeq())
		m.ack(f.GetClientSeq())
		if m.attacks[f.GetClientSeq()] > 0 {
			m.attacks[f.GetClientSeq()]--
			m.bot.mal.Accepted++
		}
	case *pb.Event_Hit:
		h := k.Hit
		if bet, ok := m.bullets[h.GetBulletId()]; ok {
			m.wagered += bet
			m.paidOt += h.GetPayout()
			m.chips += h.GetPayout()
			delete(m.bullets, h.GetBulletId())
		}
	case *pb.Event_BulletExpired:
		if bet, ok := m.bullets[k.BulletExpired.GetBulletId()]; ok {
			m.chips += bet
			m.rec.Refunded += bet
			delete(m.bullets, k.BulletExpired.GetBulletId())
		}
	}
}

// rebase 在收到快照時核對自己的帳（netcode §2、§5）。快照有三種：
//   - 第一條連線的第一則：要是開局的帳（籌碼 StartingChips、押注 0、派彩 0、沒有子彈）。
//   - 同一條連線上的定期快照：緊接在同一 tick 的 Frame 之後送，只照事件記帳的 bot 一定和它相同。
//     這兩種有差都是對不上：記差額與例子（snapshot_rebases，算進對不上的列），再改用快照的數字，下一則才是獨立的比對。
//   - 重連後新連線的第一則：斷線期間漏看的事件只能從這裡補。和自己的帳不同時改用快照的數字，記一次補帳（gap_rebases）。
//
// 快照沒有自己的座位也算對不上（三種都是）：沒有數字可比，帳不動。
//
// 每一則都改用伺服器數字的話，bot 的帳最多一秒就被伺服器取代，對帳就變成伺服器和伺服器比（lessons L-1100）。
func (m *match) rebase(s *pb.Snapshot) {
	// 先決定這一則的角色再看內容：重連後的第一則不管有沒有自己的座位，都用掉了補帳的機會，
	// 否則缺座位的那一則之後，下一則定期快照會被當成重連那一則、差異被補帳吸收。
	reconnect := m.fresh && m.seen
	m.fresh = false
	var me *pb.PlayerState
	for _, p := range s.GetPlayers() {
		if uint8(p.GetSeat()) == m.seat {
			me = p
		}
	}
	if me == nil {
		m.rec.SnapshotChecks++
		m.rec.SnapshotRebases++
		m.rec.Examples = append(m.rec.Examples, Mismatch{
			Bot: m.rec.Bot, Key: fmt.Sprintf("%s/座位 %d/tick %d", m.rec.MatchID, m.seat, s.GetTick()), BotV: int64(m.chips),
			What: "快照沒有自己的座位",
		})
		return
	}
	snapBullets := map[uint32]uint64{}
	for _, bl := range s.GetBullets() {
		if uint8(bl.GetSeat()) == m.seat {
			snapBullets[bl.GetId()] = uint64(bl.GetBet())
		}
	}
	what := "同一條連線的快照和 bot 照事件記的帳不同"
	if !m.seen {
		m.seen = true
		m.chips, m.wagered, m.paidOt, m.bullets = rules.StartingChips, 0, 0, map[uint32]uint64{}
		what = "開局的快照不是開局的帳"
	}
	if !reconnect {
		m.rec.SnapshotChecks++
	}
	d := absDiff(m.chips, me.GetChips()) + absDiff(m.wagered, me.GetWagered()) + absDiff(m.paidOt, me.GetPaidOut()) + bulletDiff(m.bullets, snapBullets)
	if d == 0 {
		return
	}
	if reconnect {
		m.rec.ReconnectRebases++
	} else {
		m.rec.SnapshotRebases++
		m.rec.SnapshotDiff += d
		m.rec.Examples = append(m.rec.Examples, Mismatch{
			Bot: m.rec.Bot, Key: fmt.Sprintf("%s/座位 %d/tick %d", m.rec.MatchID, m.seat, s.GetTick()), BotV: int64(m.chips), Server: int64(me.GetChips()),
			What: fmt.Sprintf("%s：bot 籌碼 %d 押注 %d 派彩 %d 在途 %d；快照 %d %d %d %d", what,
				m.chips, m.wagered, m.paidOt, sum(m.bullets), me.GetChips(), me.GetWagered(), me.GetPaidOut(), sum(snapBullets)),
		})
	}
	m.chips, m.wagered, m.paidOt, m.bullets = me.GetChips(), me.GetWagered(), me.GetPaidOut(), snapBullets
}

// bulletDiff 是兩邊在途子彈押注的差：同一顆子彈押注不同、或只有一邊有，都算進差額。
func bulletDiff(a, b map[uint32]uint64) uint64 {
	var d uint64
	for id, bet := range a {
		d += absDiff(bet, b[id])
	}
	for id, bet := range b {
		if _, ok := a[id]; !ok {
			d += bet
		}
	}
	return d
}

func sum(bullets map[uint32]uint64) uint64 {
	var n uint64
	for _, bet := range bullets {
		n += bet
	}
	return n
}

// connected 標記新的一條連線：下一則快照是這條連線的第一則。
func (m *match) connected() { m.fresh = true }

func (m *match) finish(r *pb.RoundResult) {
	for _, p := range r.GetResults() {
		if uint8(p.GetSeat()) == m.seat {
			m.rec.ResultChips = p.GetChips()
		}
	}
	m.rec.Chips, m.rec.Wagered, m.rec.PaidOut, m.rec.InFlight = m.chips, m.wagered, m.paidOt, sum(m.bullets)
	m.rec.Complete = true
}

// attack 送下一種不合法輸入（輪流）。只在局進行中送：其他時候伺服器一律回 NOT_PLAYING，分不出是不是驗到了那一項。
func (m *match) attack(out *sender) {
	atk := m.bot.spec.Play.Attacks
	if len(atk) == 0 || !m.seen || m.rec.Complete || !view.Playing(m.mirror.View.Phase) {
		return
	}
	kind := atk[m.nextAttack%len(atk)]
	m.nextAttack++
	lo, _ := view.AngleRange(m.seat)
	fire := func(seq, angle, bet uint32) {
		m.attacks[seq]++
		out.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Fire{Fire: &pb.Fire{ClientSeq: seq, Angle: angle, Bet: bet}}}, 0)
	}
	switch kind {
	case AttackInvalidBet:
		fire(m.freshSeq(), lo, 3)
	case AttackBadAngle:
		fire(m.freshSeq(), view.AngleUnits+7, m.bot.spec.Play.Bet)
	case AttackStaleSeq:
		if m.lastAcked == 0 {
			return
		}
		fire(m.lastAcked, lo, m.bot.spec.Play.Bet)
	case AttackGarbage:
		m.garbageSent = true
		out.raw([]byte{0xff, 0xff, 0xff, 0xff})
	}
	m.bot.mal.Sent++
	if m.bot.mal.Kinds == nil {
		m.bot.mal.Kinds = map[string]int{}
	}
	m.bot.mal.Kinds[string(kind)]++
}

// unanswered 在連線結束時結清還沒收到回覆的惡意開火：沒被接受（沒看到 BulletFired），也沒看到拒絕。
// 亂碼送出後連線卻是正常結束（伺服器先打完了這一局），也算沒有回覆。
func (m *match) unanswered() {
	for seq, n := range m.attacks {
		m.bot.mal.Unanswered += n
		delete(m.attacks, seq)
	}
	if m.garbageSent {
		m.bot.mal.Unanswered++
		m.garbageSent = false
	}
}

// freshSeq 取一個沒用過的序號，並讓 botai 從它之後接續（序號必須嚴格遞增）。
func (m *match) freshSeq() uint32 {
	m.maxSeq++
	m.ai.SetSeq(m.maxSeq)
	return m.maxSeq
}

// wrote 記下開火實際寫出的時刻（由送出協程呼叫）。
func (m *match) wrote(seq uint32, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[seq] = at
}

// ack 記錄開火到伺服器回覆的時間。
func (m *match) ack(seq uint32) {
	m.mu.Lock()
	at, ok := m.sent[seq]
	delete(m.sent, seq)
	m.mu.Unlock()
	if ok {
		m.bot.acks = append(m.bot.acks, m.bot.clk.Now().Sub(at))
	}
}

func readLoop(ctx context.Context, ws *websocket.Conn) (<-chan *pb.ServerMessage, <-chan error) {
	msgs := make(chan *pb.ServerMessage, 64)
	readErr := make(chan error, 1)
	// 讀取協程只有一個退出點：先回報原因、再關佇列（lessons L-016）。
	go func() {
		var err error
		defer func() {
			readErr <- err
			close(msgs)
		}()
		for {
			var m *pb.ServerMessage
			if m, err = botclient.Read(ctx, ws); err != nil {
				return
			}
			select {
			case msgs <- m:
			case <-ctx.Done():
				err = ctx.Err()
				return
			}
		}
	}()
	return msgs, readErr
}

func sleep(ctx context.Context, clk clock.Clock, d time.Duration) bool {
	t := clk.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
