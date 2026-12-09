package gameday

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// Config 是一次演練的設定。Base 是服務根（伺服器網址，掛在網址前綴底下時帶前綴）。
type Config struct {
	Base   string
	HTTP   *http.Client // nil 用 http.DefaultClient
	Plan   *Plan
	Clock  clock.Clock
	Logger *slog.Logger
	// ServerLog 開啟伺服器的 JSON 日誌：錯誤行算進判定。nil 表示不讀，結果檔寫明。
	ServerLog func() (io.ReadCloser, error)
	// Intercept 在 bot 處理每一則伺服器訊息之前呼叫，可以改寫它；回 false 就當成沒收到（整合測試注入伺服器錯誤用，正式演練是 nil）。
	Intercept func(bot string, m *pb.ServerMessage) bool
}

const (
	pingEvery     = 5 * time.Second // 伺服器 15 秒沒收到訊息就關線（platform/wsconn 的 IdleTimeout）
	maxRetries    = 3               // RATE_LIMITED、UNAVAILABLE 同一個請求最多重送幾次（game-rules §16），用完就重連
	maxReconnects = 60
	finalTries    = 5
)

var (
	errTooManyReconnects = errors.New("重連次數超過上限")
	errRejected          = errors.New("伺服器拒絕")
)

// Run 讓計畫檔裡的 bot 同時玩到 Duration，每個 bot 結束時重連一次做最後的對帳，回傳合併的結果。
func Run(ctx context.Context, cfg Config) (*Result, error) {
	cat, err := newCatalog(cfg.Plan)
	if err != nil {
		return nil, err
	}
	h := cfg.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	src := "每一局的結果（結算前後餘額、序號連號）、被拒時附帶的餘額、重連與結束時的餘額（Welcome）、" +
		"每個 bot 最近 50 局的局紀錄（History），並以結束時揭露的種子重算每一局"
	if cfg.ServerLog != nil {
		src += "；伺服器日誌的錯誤"
	} else {
		src += "；沒有讀伺服器日誌"
	}
	res := &Result{
		Schema: ResultSchema, Game: GameID, Scenario: cfg.Plan.Scenario, ScenarioSHA256: cfg.Plan.ScenarioSHA256,
		ServerSource: src, Bots: len(cfg.Plan.Bots), Populations: map[string]int{}, Errors: map[string]int{},
	}
	clk := cfg.Clock
	start := clk.Now()
	res.StartedAt = start.UTC().Format(time.RFC3339)
	deadline := start.Add(time.Duration(cfg.Plan.Duration))
	bots := make([]*bot, len(cfg.Plan.Bots))
	var wg sync.WaitGroup
	for i := range cfg.Plan.Bots {
		spec := cfg.Plan.Bots[i]
		res.Populations[spec.Population]++
		b := &bot{
			spec: spec, title: cat.titles[spec.Name], cat: cat, h: h, base: strings.TrimSuffix(cfg.Base, "/"), clk: clk,
			rng: newRNG(spec.Seed, uint64(i)), net: newRNG(spec.Seed, 0x5eed), book: newBook(spec.Name), errors: map[string]int{}, intercept: cfg.Intercept,
		}
		bots[i] = b
		wg.Go(func() { b.run(ctx, deadline) })
	}
	wg.Wait()
	var acks []time.Duration
	for _, b := range bots {
		b.book.unverified()
		res.merge(&b.book.t)
		res.Rounds += len(b.book.order)
		acks = append(acks, b.acks...)
		res.Reconnects += b.reconnects
		for k, v := range b.errors {
			res.Errors[k] += v
		}
	}
	res.Ack = latency(acks)
	if cfg.ServerLog != nil {
		if err := countServerErrors(res, cfg.ServerLog); err != nil {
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

// bot 是一個演練 bot。只有自己的 goroutine 會動它的欄位。
type bot struct {
	spec      Bot
	title     string
	cat       *catalog
	h         *http.Client
	base      string
	clk       clock.Clock
	rng       *rng // 玩法（線注、間隔）
	net       *rng // 送出延遲
	book      *book
	intercept func(bot string, m *pb.ServerMessage) bool

	token     string
	ws        *websocket.Conn
	commit    string       // 已啟用種子期的承諾
	pendSeed  string       // 待啟用的承諾
	presented string       // 最後一個已確認的局號（Hello 帶回）
	pending   *pendingSpin // 送出了、還沒拿到結果的一局；重連後以同一局號重送
	options   []int64      // Welcome 的線注選項

	nextDrop, nextAttack time.Time
	attack               int
	acks                 []time.Duration
	reconnects           int
	errors               map[string]int
}

type pendingSpin struct {
	id      string
	lineBet int64
	commit  string
	resent  bool // 重送過：回覆時間不算
}

var addrPattern = regexp.MustCompile(`(\d{1,3}\.){3}\d{1,3}:\d+|\[[0-9a-fA-F:.]+\]:\d+`)

// fail 記一個 bot 錯誤；錯誤訊息裡的位址換掉，結果檔不帶本機或機器的位址。
func (b *bot) fail(stage string, err error) {
	msg := addrPattern.ReplaceAllString(err.Error(), "<位址>")
	b.errors[stage+": "+msg]++
}

func (b *bot) run(ctx context.Context, deadline time.Time) {
	defer b.closeWS()
	var err error
	for range 3 {
		if b.token, err = login(ctx, b.h, b.base); err == nil {
			break
		}
		if !sleep(ctx, b.clk, time.Second) {
			return
		}
	}
	if err != nil {
		b.fail("login", err)
		return
	}
	now := b.clk.Now()
	b.nextDrop = now.Add(time.Duration(b.spec.Network.ReconnectEvery))
	if m := b.spec.Malicious; m != nil {
		b.nextAttack = now.Add(time.Duration(m.Every))
	}
	for i := 0; ; i++ {
		if i > maxReconnects {
			b.fail("play", errTooManyReconnects) // 沒打完的局會變成沒對到，原因要看得到
			break
		}
		if i > 0 {
			b.reconnects++
		}
		err := b.connect(ctx)
		if err == nil {
			if err = b.play(ctx, deadline); err == nil {
				break
			}
		}
		if ctx.Err() != nil {
			return
		}
		if !errors.Is(err, errConn) {
			b.fail("play", err)
			if !sleep(ctx, b.clk, time.Second) {
				return
			}
		}
		b.closeWS()
	}
	b.closeWS()
	b.final(ctx)
}

func (b *bot) closeWS() {
	if b.ws != nil {
		_ = b.ws.Close(websocket.StatusNormalClosure, "")
		b.ws = nil
	}
}

// connect 連線、Hello、處理 Welcome：第一次進場核對開戶，之後處理未確認的局（可能就是斷線前送出的那一局）再核對餘額；
// 還沒有種子期就啟用一期；手上還有沒拿到結果的局就以同一局號重送。
func (b *bot) connect(ctx context.Context) error {
	ws, err := dial(ctx, b.h, b.base)
	if err != nil {
		return err
	}
	b.ws = ws
	hello := &pb.Hello{ProtocolVersion: protocolVersion, AccessToken: b.token, TitleId: b.title, LastPresentedRoundId: b.presented}
	if err = b.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: hello}}, nil); err != nil {
		return err
	}
	m, err := b.recv(ctx, false)
	if err != nil {
		return err
	}
	w := m.GetWelcome()
	if w == nil {
		return fmt.Errorf("%w: 回 Hello 的不是 Welcome", errProtocol)
	}
	b.options = w.GetLineBetOptions()
	first := !b.book.opened
	b.book.welcome(w)
	if u := w.GetUnacked(); u != nil {
		if err := b.unseen(ctx, u); err != nil {
			return err
		}
	}
	if !first {
		b.book.balanceCheck("重連時的餘額", w.GetBalance())
	}
	b.pendSeed = w.GetSeeds().GetPending().GetCommit()
	a := w.GetSeeds().GetActive()
	b.book.seedState("進場時的種子期", a) // 第一次進場沒有種子期；之後要是 bot 啟用的那一期
	if a != nil {
		b.commit = a.GetCommit()
	} else if _, _, err := b.activate(ctx); err != nil {
		return err
	}
	if p := b.pending; p != nil {
		p.resent = true
		return b.exchange(ctx, p, false)
	}
	return nil
}

// unseen 處理伺服器說還沒確認的局（book.unacked），最後補送確認。
func (b *bot) unseen(ctx context.Context, u *pb.Round) error {
	if b.book.unacked(u, b.pending) {
		b.pending = nil
	}
	return b.ack(ctx, u.GetRoundId())
}

// activate 以新的隨機玩家種子啟用待啟用的種子，回傳揭露的舊伺服器種子與它的承諾（第一次啟用時是空字串）。
// 送出前先在帳本記下期望的承諾與玩家種子（回覆遺失時，重連的 Welcome 要靠它核對）；待啟用的種子換新時，
// 照新的承諾重送要換一個新的玩家種子：伺服器看過的玩家種子不配另一個待啟用種子（game-rules §2.3 第 1 點）。
// 伺服器回的已啟用種子期由帳本核對（book.seedState），對不上記差異、不中止。
func (b *bot) activate(ctx context.Context) (revealed, old string, err error) {
	newSeed := func() string { return strings.ReplaceAll(ids.UUID(), "-", "") } // 32 個十六進位字元，和前端預設的格式相同（game-rules §16）
	seed := newSeed()
	msg := &pb.ClientMessage{Payload: &pb.ClientMessage_ActivateSeed{ActivateSeed: &pb.ActivateSeed{ClientSeed: seed, ExpectedCommit: b.pendSeed}}}
	for try := 0; ; try++ {
		b.book.asked(b.pendSeed, seed)
		if err := b.send(ctx, msg, nil); err != nil {
			return "", "", err
		}
		m, err := b.recv(ctx, false)
		if err != nil {
			return "", "", err
		}
		if rej := m.GetRejected(); rej != nil {
			if p := rej.GetSeeds().GetPending().GetCommit(); rej.GetCode() == pb.RejectCode_REJECT_CODE_SEED_COMMIT_MISMATCH && p != "" && p != b.pendSeed && try < maxRetries {
				b.pendSeed, seed = p, newSeed() // 待啟用的種子換新了：照新的承諾、用新的玩家種子再送一次
				msg.GetActivateSeed().ExpectedCommit, msg.GetActivateSeed().ClientSeed = p, seed
				continue
			}
			if (rej.GetCode() == pb.RejectCode_REJECT_CODE_RATE_LIMITED || rej.GetCode() == pb.RejectCode_REJECT_CODE_UNAVAILABLE) && try < maxRetries {
				if !sleep(ctx, b.clk, backoff(rej, try)) {
					return "", "", canceled(ctx)
				}
				continue
			}
			return "", "", fmt.Errorf("%w: 啟用種子期 %s", errRejected, rej.GetCode())
		}
		sa := m.GetSeedActivated()
		if sa == nil {
			return "", "", fmt.Errorf("%w: 回 ActivateSeed 的不是 SeedActivated", errProtocol)
		}
		a := sa.GetSeeds().GetActive()
		b.book.seedState("啟用", a)
		old = b.commit
		b.commit, b.pendSeed = a.GetCommit(), sa.GetSeeds().GetPending().GetCommit()
		return sa.GetRevealedServerSeed(), old, nil
	}
}

// play 照族群的間隔轉到期限；惡意族群到了間隔就插一次不合法輸入。期限到了而且手上沒有待決的局才回 nil。
func (b *bot) play(ctx context.Context, deadline time.Time) error {
	gap := b.spec.Play.GapMs
	for {
		now := b.clk.Now()
		if !now.Before(deadline) {
			return nil
		}
		d := min(time.Duration(b.rng.between(gap[0], gap[1]))*time.Millisecond, deadline.Sub(now))
		if err := b.idle(ctx, d); err != nil {
			return err
		}
		if !b.clk.Now().Before(deadline) {
			return nil
		}
		unseen := false
		if m := b.spec.Malicious; m != nil && !b.clk.Now().Before(b.nextAttack) {
			kind := b.spec.Play.Attacks[b.attack%len(b.spec.Play.Attacks)]
			b.attack++
			b.nextAttack = b.clk.Now().Add(time.Duration(m.Every))
			if kind != AttackUnseen {
				if err := b.attackOnce(ctx, kind); err != nil {
					return err
				}
				continue
			}
			unseen = true
		}
		lb, ok := b.pickLineBet()
		if !ok {
			continue // 積分不夠任何一個線注：不轉，照樣等到期限（連線靠 Ping 維持）
		}
		if err := b.spin(ctx, lb, unseen); err != nil {
			return err
		}
	}
}

// pickLineBet 從族群的線注裡抽一個；付不起就往下找付得起的，一個都付不起回 false。
func (b *bot) pickLineBet() (int64, bool) {
	bets := b.spec.Play.LineBets
	i := b.rng.IntN(len(bets))
	sorted := slices.Sorted(slices.Values(bets))
	want := bets[i]
	for j := len(sorted) - 1; j >= 0; j-- {
		if sorted[j] <= want && sorted[j]*b.book.units <= b.book.balance {
			return sorted[j], true
		}
	}
	return 0, false
}

// spin 開一局。網路不穩族群到了時間就在送出之後、讀到結果之前斷線，重連後由 connect 以同一局號重送。
func (b *bot) spin(ctx context.Context, lineBet int64, unseen bool) error {
	p := &pendingSpin{id: ids.UUID(), lineBet: lineBet, commit: b.commit}
	b.pending = p
	if every := time.Duration(b.spec.Network.ReconnectEvery); every > 0 && !b.clk.Now().Before(b.nextDrop) {
		b.nextDrop = b.clk.Now().Add(every)
		if err := b.send(ctx, b.spinMsg(p.id, p.lineBet, p.commit), nil); err != nil {
			return err
		}
		_ = b.ws.CloseNow()
		return fmt.Errorf("%w: 送出一局之後主動斷線（網路不穩）", errConn)
	}
	return b.exchange(ctx, p, unseen)
}

func (b *bot) spinMsg(id string, lineBet int64, commit string) *pb.ClientMessage {
	return &pb.ClientMessage{Payload: &pb.ClientMessage_Spin{Spin: &pb.Spin{RoundId: id, TitleId: b.title, LineBet: lineBet, ExpectedCommit: commit}}}
}

// exchange 送出待決的局並處理回覆：拿到結果就記帳、確認；可重送的拒絕照 §16 等一下以同一局號重送；
// 有未確認的局就先處理它再重送；積分不足要和自己的帳對得上；其他拒絕在演練裡不該出現，記成錯誤。
func (b *bot) exchange(ctx context.Context, p *pendingSpin, unseen bool) error {
	for try := 0; ; try++ {
		if err := b.send(ctx, b.spinMsg(p.id, p.lineBet, p.commit), nil); err != nil {
			return err
		}
		sent := b.clk.Now() // 寫出之後才起算：網路不穩族群自己加的上行延遲不算進回覆時間（和另兩款相同）
		m, err := b.recv(ctx, false)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				// 連線沒斷、等到上限也沒有結果：伺服器沒回（重連後照常以同一局號重送或從未確認的局補上）
				b.book.t.lost++
				b.book.example(p.id, "連線沒斷，等不到這一局的結果", 0, 0)
			}
			return err
		}
		if !p.resent && try == 0 {
			b.acks = append(b.acks, b.clk.Now().Sub(sent))
		}
		if r := m.GetSpinResult(); r != nil {
			rd := r.GetRound()
			if rd.GetRoundId() != p.id {
				return fmt.Errorf("%w: 回的局號不是送出的", errProtocol)
			}
			b.book.settle(p.id, p.lineBet, p.commit, rd)
			b.pending = nil
			if unseen {
				if err := b.attackUnseen(ctx, p); err != nil {
					return err
				}
			}
			return b.ack(ctx, p.id)
		}
		rej := m.GetRejected()
		if rej == nil {
			return fmt.Errorf("%w: 回 Spin 的不是 SpinResult 或 Rejected", errProtocol)
		}
		switch rej.GetCode() {
		case pb.RejectCode_REJECT_CODE_RATE_LIMITED, pb.RejectCode_REJECT_CODE_UNAVAILABLE:
			if try >= maxRetries {
				return fmt.Errorf("%w: %s 重送 %d 次仍被拒，重連", errConn, rej.GetCode(), try)
			}
			p.resent = true
			if !sleep(ctx, b.clk, backoff(rej, try)) {
				return canceled(ctx)
			}
		case pb.RejectCode_REJECT_CODE_UNSEEN_RESULTS:
			if err := b.unseen(ctx, rej.GetUnseen()); err != nil {
				return err
			}
			p.resent = true
		case pb.RejectCode_REJECT_CODE_INSUFFICIENT_CREDITS:
			b.pending = nil
			b.book.balanceCheck("積分不足時附帶的餘額", rej.GetBalance())
			if bet := p.lineBet * b.book.units; bet <= b.book.balance {
				b.book.mismatch(p.id, "自己記的餘額付得起，伺服器卻回積分不足", bet, rej.GetBalance())
			}
			return nil
		case pb.RejectCode_REJECT_CODE_UNSPECIFIED, pb.RejectCode_REJECT_CODE_INVALID_REQUEST, pb.RejectCode_REJECT_CODE_ROUND_ID_CONFLICT,
			pb.RejectCode_REJECT_CODE_TITLE_UNAVAILABLE, pb.RejectCode_REJECT_CODE_SEED_COMMIT_MISMATCH,
			pb.RejectCode_REJECT_CODE_SEED_EXHAUSTED, pb.RejectCode_REJECT_CODE_VERSION_CHANGED:
			return b.refused(p, rej)
		default: // 之後新增的拒絕碼：當成不可重送
			return b.refused(p, rej)
		}
	}
}

// refused 處理不可重送的拒絕：伺服器沒有這一局，積分不變（game-rules §11.3）。演練裡不該出現，記成錯誤。
func (b *bot) refused(p *pendingSpin, rej *pb.Rejected) error {
	b.pending = nil
	if rej.GetSeeds() != nil {
		b.book.balanceCheck("被拒時附帶的餘額", rej.GetBalance())
	}
	return fmt.Errorf("%w: 局 %s 被拒 %s", errRejected, p.id, rej.GetCode())
}

// backoff 是可重送的拒絕之後等多久：RATE_LIMITED 照附帶的時間，UNAVAILABLE 是 1、2、4 秒（game-rules §16）。
func backoff(rej *pb.Rejected, try int) time.Duration {
	if ms := rej.GetRetryAfterMs(); ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return time.Second << min(try, 2)
}

func (b *bot) ack(ctx context.Context, id string) error {
	if err := b.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_Ack{Ack: &pb.Ack{RoundId: id}}}, nil); err != nil {
		return err
	}
	b.presented = id
	return nil
}

// idle 等 d；每 pingEvery 送一次 Ping 讓連線不因閒置被關。
func (b *bot) idle(ctx context.Context, d time.Duration) error {
	for d > 0 {
		step := min(d, pingEvery)
		if !sleep(ctx, b.clk, step) {
			return canceled(ctx)
		}
		d -= step
		if step == pingEvery {
			ping := &pb.ClientMessage{Payload: &pb.ClientMessage_Ping{Ping: &pb.Ping{ClientTimeMs: uint64(b.clk.Now().UnixMilli())}}}
			if err := b.send(ctx, ping, nil); err != nil {
				return err
			}
			if _, err := b.recv(ctx, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// send 寫一則訊息；網路不穩族群在每則之前隨機等一段時間（上行延遲與抖動）。
func (b *bot) send(ctx context.Context, m *pb.ClientMessage, raw []byte) error {
	if lo, hi := b.spec.Network.SendDelayMs[0], b.spec.Network.SendDelayMs[1]; hi > 0 {
		if !sleep(ctx, b.clk, time.Duration(b.net.between(lo, hi))*time.Millisecond) {
			return canceled(ctx)
		}
	}
	return write(ctx, b.ws, m, raw)
}

// final 期限到了之後重連一次：核對餘額、讀最近的局紀錄逐筆對，再換一次種子讓伺服器揭露這一期的種子、驗算每一局。
func (b *bot) final(ctx context.Context) {
	if !b.book.opened {
		return // 從沒進場（登入或第一次連線就失敗），錯誤已經記了
	}
	var err error
	for try := range finalTries {
		if try > 0 && !sleep(ctx, b.clk, time.Second) {
			return
		}
		if err = b.finalOnce(ctx); err == nil {
			return
		}
		b.closeWS()
	}
	b.fail("final", err)
}

func (b *bot) finalOnce(ctx context.Context) error {
	defer b.closeWS()
	if err := b.connect(ctx); err != nil {
		return err
	}
	if err := b.send(ctx, &pb.ClientMessage{Payload: &pb.ClientMessage_History{History: &pb.History{Limit: historyLimit}}}, nil); err != nil {
		return err
	}
	m, err := b.recv(ctx, false)
	if err != nil {
		return err
	}
	page := m.GetHistoryPage()
	if page == nil {
		return fmt.Errorf("%w: 回 History 的不是 HistoryPage", errProtocol)
	}
	b.book.history(page.GetEntries(), b.cat)
	revealed, old, err := b.activate(ctx)
	if err != nil {
		return err
	}
	b.book.verify(old, revealed, b.cat)
	return nil
}

// canceled 是演練被中止（ctx 結束）。
func canceled(ctx context.Context) error { return fmt.Errorf("演練中止: %w", ctx.Err()) }

// sleep 等 d；ctx 結束回 false。
func sleep(ctx context.Context, clk clock.Clock, d time.Duration) bool {
	if d <= 0 {
		return canceled(ctx) == nil
	}
	t := clk.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// recv 讀下一則回覆（read），交給 Intercept 看過；被 Intercept 丟掉的當成沒收到、繼續等下一則。
func (b *bot) recv(ctx context.Context, wantPong bool) (*pb.ServerMessage, error) {
	for {
		m, err := read(ctx, b.ws, wantPong)
		if err != nil || b.intercept == nil || b.intercept(b.spec.Name, m) {
			return m, err
		}
	}
}
