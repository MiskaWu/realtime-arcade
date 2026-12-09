package gameday

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// Config 是 Run 的參數。
type Config struct {
	Base   string       // 服務根，例如 http://127.0.0.1:8080
	HTTP   *http.Client // nil 用 http.DefaultClient
	Plan   *Plan
	Clock  clock.Clock
	Logger *slog.Logger
	// ServerLog 是伺服器的 JSON 日誌（讀每局的注數對帳）；nil 表示讀不到，結果檔會寫明沒有對。
	ServerLog func() (io.ReadCloser, error)
	// SettleWait 是時間到之後，等已接受的注結算的上限（預設 60 秒：一局約 25 秒）。
	SettleWait time.Duration
}

const (
	protocolVersion = 1
	betIDLen        = 16
	pingEvery       = 5 * time.Second // 伺服器 15 秒沒收到任何訊息就關線
	maxReconnects   = 60
	minRemainingMs  = 2000 // 快照裡的下注時間剩不到這麼多毫秒就等下一局
	betDelayMinMs   = 300
	betDelayMaxMs   = 4000
	closeBadMessage = websocket.StatusCode(4003)
)

var (
	errReconnect         = errors.New("重連")
	errTooManyReconnects = errors.New("重連次數超過上限")
)

// Run 讓計畫裡的 bot 同時上桌，押到時間到、等手上的注結算完，各自重連讀最後餘額，再和伺服器日誌的每局注數對帳。
func Run(ctx context.Context, cfg Config) (*Result, error) {
	if cfg.SettleWait == 0 {
		cfg.SettleWait = 60 * time.Second
	}
	clk := cfg.Clock
	src := "每一注的回報與每次回報的餘額（BetAccepted、MyResult）、結束時帳本的餘額（重連快照）"
	if cfg.ServerLog != nil {
		src += "、伺服器日誌的每局注數"
	} else {
		src += "；沒有讀伺服器日誌"
	}
	res := &Result{
		Schema: ResultSchema, Game: GameID, Scenario: cfg.Plan.Scenario, ScenarioSHA256: cfg.Plan.ScenarioSHA256,
		ServerSource: src, Bots: len(cfg.Plan.Bots), Populations: map[string]int{}, Errors: map[string]int{},
	}
	start := clk.Now()
	res.StartedAt = start.UTC().Format(time.RFC3339)
	deadline := start.Add(time.Duration(cfg.Plan.Duration))
	cli := &botclient.Client{Base: cfg.Base, HTTP: cfg.HTTP}
	bots := make([]*bot, len(cfg.Plan.Bots))
	var wg sync.WaitGroup
	for i := range cfg.Plan.Bots {
		spec := cfg.Plan.Bots[i]
		res.Populations[spec.Population]++
		b := &bot{
			spec: spec, cli: cli, clk: clk, book: newBook(spec.Name), errors: map[string]int{},
			rng: newRNG(spec.Seed, uint64(i)),
		}
		bots[i] = b
		wg.Go(func() { b.run(ctx, deadline, deadline.Add(cfg.SettleWait)) })
	}
	wg.Wait()
	perRound := map[string]int{}
	var acks []time.Duration
	for _, b := range bots {
		b.book.unsettled()
		res.merge(&b.book.t)
		for r, n := range b.book.perRound {
			perRound[r] += n
		}
		acks = append(acks, b.acks...)
		res.Reconnects += b.reconnects
		for k, v := range b.errors {
			res.Errors[k] += v
		}
	}
	res.Ack = latency(acks)
	res.Rounds = len(perRound)
	if cfg.ServerLog != nil {
		if err := reconcileLog(res, perRound, cfg.ServerLog); err != nil {
			return res, err
		}
	}
	res.EndedAt = clk.Now().UTC().Format(time.RFC3339)
	res.finish()
	cfg.Logger.InfoContext(ctx, "演練結束", "game", GameID, "ok", res.OK, "verdict", res.Verdict)
	return res, nil
}

func (r *Result) merge(t *tally) {
	r.Rows += t.rows
	r.Mismatched += t.mismatched
	r.DiffPoints += t.diff
	r.Duplicates += t.dups
	r.MissingOnServer += t.missServer
	r.MissingOnBot += t.missBot
	r.Unverified += t.unverified
	r.GapRebases += t.gaps
	r.LostReplies += t.lost
	r.Wagered += t.wagered
	r.Returned += t.returned
	r.Malicious.Sent += t.mal.Sent
	r.Malicious.Rejected += t.mal.Rejected
	r.Malicious.Closed += t.mal.Closed
	r.Malicious.Accepted += t.mal.Accepted
	r.Malicious.Unanswered += t.mal.Unanswered
	for k, v := range t.mal.Kinds {
		if r.Malicious.Kinds == nil {
			r.Malicious.Kinds = map[string]int{}
		}
		r.Malicious.Kinds[k] += v
	}
	r.Examples = append(r.Examples, t.examples...)
}

// bot 是一個演練 bot。欄位只由自己的 goroutine 改；sent 另有鎖（送出協程寫）。
type bot struct {
	spec Bot
	cli  *botclient.Client
	clk  clock.Clock
	rng  *rng
	book *book

	token, wsURL string
	base         *url.URL
	deadline     time.Time // 過了就不再開新注，只等手上的注結算
	acks         []time.Duration
	reconnects   int
	errors       map[string]int

	// 連線內的狀態
	round       string
	open        bool
	stakes      map[rules.Area]int64 // 本局各區已押（不超過上限）
	garbageSent bool
	nextAttack  int

	mu   sync.Mutex
	sent map[string]time.Time
}

var addrPattern = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}:\d+|\[[0-9a-fA-F:.]+\]:\d+`)

func (b *bot) fail(stage string, err error) {
	msg := addrPattern.ReplaceAllString(err.Error(), "<位址>")
	if len(msg) > 160 {
		msg = strings.ToValidUTF8(msg[:160], "")
	}
	b.errors[stage+": "+msg]++
}

// run 登入、上桌押到 deadline，等結算到 hardStop，最後重連一次讀帳本的餘額。
func (b *bot) run(ctx context.Context, deadline, hardStop time.Time) {
	b.sent, b.deadline = map[string]time.Time{}, deadline
	base, err := b.cli.BaseURL()
	if err != nil {
		b.fail("login", err)
		return
	}
	b.base = base
	login, err := b.cli.Login(ctx, base, b.spec.Name)
	if err != nil {
		b.fail("login", err)
		return
	}
	b.token, b.wsURL = login.GetAccessToken(), login.GetWsUrl()
	for i := range maxReconnects + 1 {
		if i == maxReconnects {
			b.fail("play", errTooManyReconnects) // 不能默默收工：沒打完的注會變成沒對到，原因要看得到
			break
		}
		var done bool
		done, err = b.connect(ctx, func(out *sender, msgs <-chan *pb.ServerMessage, readErr <-chan error) (bool, error) {
			return b.session(out, msgs, readErr, deadline, hardStop)
		})
		if done || ctx.Err() != nil {
			break
		}
		if !errors.Is(err, errReconnect) {
			b.fail("play", err)
			if !sleep(ctx, b.clk, time.Second) {
				break
			}
		}
		b.reconnects++
	}
	// 最後一次：新連線的快照是帳本此刻的餘額（ledger.Balance），和自己的帳對。
	_, err = b.connect(ctx, func(_ *sender, msgs <-chan *pb.ServerMessage, readErr <-chan error) (bool, error) {
		for m := range msgs {
			if s := m.GetTableSnapshot(); s != nil {
				b.book.snapshot(s)
				return true, nil
			}
		}
		return false, fmt.Errorf("讀最後餘額: %w", <-readErr)
	})
	if err != nil {
		b.fail("final", err)
	}
}

// connect 建一條連線、送 Hello，交給 f 處理；f 回來後關線。
func (b *bot) connect(ctx context.Context, f func(*sender, <-chan *pb.ServerMessage, <-chan error) (bool, error)) (bool, error) {
	ws, err := b.cli.Dial(ctx, b.base, b.wsURL)
	if err != nil {
		return false, fmt.Errorf("連線: %w", err)
	}
	defer func() { _ = ws.CloseNow() }()
	ctx, cancel := context.WithCancel(ctx)
	out := newSender(ctx, ws, b.spec.Network.SendDelayMs, b.spec.Seed+uint64(b.reconnects)+1, b.clk, b.wrote)
	defer func() {
		cancel() // 先取消：送出協程可能正在延遲裡等
		out.stop()
		b.unanswered()
	}()
	hello, _ := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{
		ProtocolVersion: protocolVersion, AccessToken: b.token, ClientBuild: "gameday",
	}}})
	if err := ws.Write(ctx, websocket.MessageBinary, hello); err != nil {
		return false, fmt.Errorf("送 Hello: %w", err)
	}
	b.round, b.open, b.stakes = "", false, map[rules.Area]int64{}
	b.book.connected()
	msgs, readErr := readLoop(ctx, ws)
	return f(out, msgs, readErr)
}

// session 跑一條連線，直到收工（時間到且手上的注都結算了、或到 hardStop）、要重連，或連線出錯。
func (b *bot) session(out *sender, msgs <-chan *pb.ServerMessage, readErr <-chan error, deadline, hardStop time.Time) (bool, error) {
	ping := b.clk.NewTimer(pingEvery)
	defer ping.Stop()
	stop := b.clk.NewTimer(max(hardStop.Sub(b.clk.Now()), 0))
	defer stop.Stop()
	place := b.clk.NewTimer(time.Hour)
	place.Stop()
	defer place.Stop()
	var reconnect, attack <-chan time.Time
	if every := time.Duration(b.spec.Network.ReconnectEvery); every > 0 {
		t := b.clk.NewTimer(every/2 + time.Duration(b.rng.Int64N(int64(every))))
		defer t.Stop()
		reconnect = t.C
	}
	var attackT *time.Timer
	if b.spec.Malicious != nil {
		attackT = b.clk.NewTimer(time.Duration(b.spec.Malicious.Every))
		defer attackT.Stop()
		attack = attackT.C
	}
	for {
		select {
		case <-ping.C:
			out.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{}}}, "")
			ping.Reset(pingEvery)
		case <-stop.C:
			return true, nil
		case <-reconnect:
			return false, errReconnect
		case <-attack:
			b.attack(out)
			attackT.Reset(time.Duration(b.spec.Malicious.Every))
		case <-place.C:
			b.placeBets(out)
		case m, ok := <-msgs:
			if !ok {
				return false, b.closed(<-readErr)
			}
			b.handle(m, place)
			if !b.clk.Now().Before(deadline) && len(b.book.accepted) == 0 && len(b.book.pending) == 0 {
				return true, nil
			}
		}
	}
}

func (b *bot) closed(err error) error {
	if st := websocket.CloseStatus(err); b.garbageSent && st == closeBadMessage {
		b.garbageSent = false
		b.book.t.mal.Closed++
		return errReconnect
	}
	return fmt.Errorf("連線中斷（關線碼 %d）: %w", websocket.CloseStatus(err), err)
}

func (b *bot) handle(m *pb.ServerMessage, place *time.Timer) {
	switch p := m.GetPayload().(type) {
	case *pb.ServerMessage_TableSnapshot:
		s := p.TableSnapshot
		b.book.snapshot(s)
		if s.GetPhase() == pb.TablePhase_TABLE_PHASE_OPEN && s.GetClosesAtMs()-s.GetServerTimeMs() > minRemainingMs {
			b.opened(s.GetRoundId(), place)
			for _, bet := range s.GetMyBets() {
				b.stakes[rules.Area(bet.GetArea())] += int64(bet.GetAmount())
			}
		}
	case *pb.ServerMessage_RoundOpened:
		b.book.roundOpened(p.RoundOpened.GetRoundId(), p.RoundOpened.GetSeedCommit())
		b.opened(p.RoundOpened.GetRoundId(), place)
	case *pb.ServerMessage_BettingClosed:
		b.open = false
	case *pb.ServerMessage_BetAccepted:
		b.ack(p.BetAccepted.GetBet().GetBetId())
		b.book.betAccepted(p.BetAccepted)
	case *pb.ServerMessage_BetRejected:
		b.ack(p.BetRejected.GetBetId())
		b.book.betRejected(p.BetRejected)
	case *pb.ServerMessage_RoundResult:
		b.book.roundResult(p.RoundResult)
	case *pb.ServerMessage_MyResult:
		b.book.myResult(p.MyResult)
	case *pb.ServerMessage_Error:
		if !b.garbageSent || p.Error.GetCode() != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
			b.fail("ws", fmt.Errorf("伺服器回錯誤 %s", p.Error.GetCode())) //nolint:err113 // 只用來分類計數
		}
	}
}

// opened 記下開放下注的局，排定這一局要不要押、什麼時候押。
func (b *bot) opened(round string, place *time.Timer) {
	if round == b.round && b.open {
		return
	}
	b.round, b.open, b.stakes = round, true, map[rules.Area]int64{}
	if b.rng.IntN(100) < b.spec.Play.BetChance {
		place.Reset(time.Duration(betDelayMinMs+b.rng.IntN(betDelayMaxMs-betDelayMinMs+1)) * time.Millisecond)
	}
}

// placeBets 押這一局：注數、區、注額都照族群的參數抽；不超過各區的單局上限，餘額不夠就不押。
func (b *bot) placeBets(out *sender) {
	if !b.open || b.stopped() {
		return
	}
	pl := &b.spec.Play
	n := pl.BetsPerRound[0] + b.rng.IntN(pl.BetsPerRound[1]-pl.BetsPerRound[0]+1)
	for range n {
		area := b.pickArea()
		amount := int64(pl.StakeUnits[0]+b.rng.IntN(pl.StakeUnits[1]-pl.StakeUnits[0]+1)) * rules.Unit
		if b.stakes[area]+amount > rules.Limit(area) || amount > b.book.balance {
			continue
		}
		b.stakes[area] += amount
		b.bet(out, &betRec{round: b.round, area: pb.Area(area), amount: uint32(amount)})
	}
}

func (b *bot) stopped() bool { return !b.clk.Now().Before(b.deadline) }

func (b *bot) pickArea() rules.Area {
	x := b.rng.IntN(100)
	names := make([]string, 0, len(areaNames))
	for n := range b.spec.Play.Areas {
		names = append(names, n)
	}
	slices.Sort(names) // map 的走訪順序不固定：排序後同一個種子才抽到同一區
	for _, n := range names {
		if x < b.spec.Play.Areas[n] {
			return areaNames[n]
		}
		x -= b.spec.Play.Areas[n]
	}
	return rules.AreaBanker
}

func (b *bot) bet(out *sender, r *betRec) {
	if r.id == nil {
		r.id = make([]byte, betIDLen)
		_, _ = rand.Read(r.id) // crypto/rand.Read 不會失敗（Go 1.24 起）
	}
	b.book.sent(r)
	out.send(&pb.ClientMessage{Payload: &pb.ClientMessage_PlaceBet{PlaceBet: &pb.PlaceBet{
		RoundId: r.round, BetId: r.id, Area: r.area, Amount: r.amount,
	}}}, key(r.id))
}

// attack 送下一種不合法輸入（輪流），只在開放下注時送：其他時候伺服器一律回晚到，分不出是不是驗到了那一項。
func (b *bot) attack(out *sender) {
	atk := b.spec.Play.Attacks
	if len(atk) == 0 || !b.open || b.round == "" || b.stopped() {
		return
	}
	kind := atk[b.nextAttack%len(atk)]
	b.nextAttack++
	switch kind {
	case AttackBadAmount:
		b.bet(out, &betRec{round: b.round, area: pb.Area_AREA_PLAYER, amount: rules.Unit + 10, attack: kind})
	case AttackOverLimit:
		b.bet(out, &betRec{round: b.round, area: pb.Area_AREA_TIE, amount: uint32(rules.Limit(rules.AreaTie) + rules.Unit), attack: kind})
	case AttackBadArea:
		b.bet(out, &betRec{round: b.round, area: pb.Area(7), amount: rules.Unit, attack: kind})
	case AttackWrongRound:
		b.bet(out, &betRec{round: "x-" + b.round, area: pb.Area_AREA_PLAYER, amount: rules.Unit, attack: kind})
	case AttackDupBetID:
		last := b.book.lastBet[b.round]
		if last == nil || last.attack != "" {
			return
		}
		b.bet(out, &betRec{id: last.id, round: last.round, area: last.area, amount: last.amount, attack: kind})
	case AttackGarbage:
		b.garbageSent = true
		out.raw([]byte{0xff, 0xff, 0xff, 0xff})
	}
	b.book.t.mal.Sent++
	if b.book.t.mal.Kinds == nil {
		b.book.t.mal.Kinds = map[string]int{}
	}
	b.book.t.mal.Kinds[string(kind)]++
}

// unanswered 在連線結束時結清：沒有回覆的惡意輸入，以及送出亂碼卻沒換到關線的。
func (b *bot) unanswered() {
	for k, p := range b.book.pending {
		if p.attack != "" {
			b.book.t.mal.Unanswered++
			delete(b.book.pending, k)
		}
	}
	if b.garbageSent {
		b.book.t.mal.Unanswered++
		b.garbageSent = false
	}
}

func (b *bot) wrote(id string, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sent[id] = at
}

func (b *bot) ack(id []byte) {
	b.mu.Lock()
	at, ok := b.sent[key(id)]
	delete(b.sent, key(id))
	b.mu.Unlock()
	if ok {
		b.acks = append(b.acks, b.clk.Now().Sub(at))
	}
}

func readLoop(ctx context.Context, ws *websocket.Conn) (<-chan *pb.ServerMessage, <-chan error) {
	msgs := make(chan *pb.ServerMessage, 64)
	readErr := make(chan error, 1)
	go func() { // 只有一個退出點：先回報原因、再關佇列
		var err error
		defer func() {
			readErr <- err
			close(msgs)
		}()
		for {
			var b []byte
			if _, b, err = ws.Read(ctx); err != nil {
				return
			}
			var m pb.ServerMessage
			if err = proto.Unmarshal(b, &m); err != nil {
				err = fmt.Errorf("解下行訊息: %w", err)
				return
			}
			select {
			case msgs <- &m:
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
