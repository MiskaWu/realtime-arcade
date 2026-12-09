package gm_test

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// splitmix 是測試用的決定性亂數（全 repo 禁用 math/rand）。
type splitmix uint64

func (s *splitmix) next() uint64 {
	*s += 0x9e3779b97f4a7c15
	z := uint64(*s)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (s *splitmix) intn(n int) int { return int(s.next() % uint64(n)) }

// 驗收 G3：隨機的一串調整、核准、駁回、重送、越權、過期，以及「寫稽核紀錄失敗、晚幾步才重送」之後，每一步都成立：
//   - 這款遊戲帳本裡全部帳戶合計為 0（複式記帳）；玩家帳戶不為負；
//   - GM 調整帳戶恰好是稽核紀錄說生效的合計的負數：生效的結果，加上還沒有結果、帳本已經記了的意圖（中斷在記帳與寫結果之間）；
//   - 稽核紀錄只增不改：前一步的紀錄原封不動是這一步的前綴，雜湊串得起來；
//   - 拆單繞不過門檻：每一筆決定直接生效的調整，連同同一個帳號在 window 內對同一位玩家、同一款遊戲的其他直接生效決定，絕對值合計不超過門檻。
//
// 最後把中斷的指令全部重送，不能留下沒有結果的意圖。固定的種子之外另跑一個隨機種子，失敗時印出種子。
func TestInvariantsUnderRandomCommands(t *testing.T) {
	t.Parallel()
	var b [8]byte
	_, _ = rand.Read(b[:])
	for _, seed := range fixedSeeds {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			if s := runRandom(t, seed, 400); s.cumulative == 0 || s.crashes == 0 {
				t.Fatalf("種子 %d：因為累計而成為申請 %d 次、中斷 %d 次；固定種子兩種都要有，不然那條不變量等於沒測到", seed, s.cumulative, s.crashes)
			}
		})
	}
	random := binary.LittleEndian.Uint64(b[:])
	t.Run(strconv.FormatUint(random, 10), func(t *testing.T) {
		t.Parallel()
		runRandom(t, random, 400) // 隨機種子只查不變量：有沒有抽到累計或中斷看運氣，不拿來判失敗
	})
}

// fixedSeeds 是固定的種子：每一個都抽得到「因為累計而成為申請」與「寫紀錄時中斷」。
var fixedSeeds = []uint64{1, 2, 3, 42, 20261209}

var (
	players = []gm.PlayerID{"p1", "p2", "p3"}
	actors  = []gm.Actor{viewer, support, operator, operator2, approver, approver2, promoted, dual}
)

// stats 是一次隨機執行抽到了什麼。
type stats struct {
	cumulative int // 單筆在門檻內、因為累計而成為申請的次數
	crashes    int // 寫稽核紀錄失敗的次數
}

// splitter 是拆單的人：同一個帳號對同一位玩家連續送小額調整，想繞過門檻。
type splitter struct {
	who    gm.Actor
	player gm.PlayerID
}

// sent 是一道送出去、寫紀錄時中斷的指令：之後用同一個帳號重送。
type sent struct {
	who gm.Actor
	cmd gm.Command
}

func runRandom(t *testing.T, seed uint64, steps int) stats {
	t.Helper()
	rng := splitmix(seed)
	flaky := &flakyAudit{}
	e := newEnvWith(t, policy(), func(a gm.Audit) gm.Audit { flaky.Audit = a; return flaky })
	for _, p := range players {
		e.grant(t, p, 3*threshold)
	}
	issued := make([]gm.Command, 0, steps) // 送過的指令，拿來重送
	var crashed []sent                     // 中斷、還沒重送的指令
	var split *splitter                    // 上一筆小額調整的帳號與玩家
	var s stats
	var prev []gm.Record
	for step := range steps {
		where := func(what string) string { return fmt.Sprintf("種子 %d 第 %d 步（%s）", seed, step, what) }
		if len(crashed) > 0 && rng.intn(3) == 0 { // 晚幾步才重送中斷的指令，中間已經插了別的指令
			i := rng.intn(len(crashed))
			c := crashed[i]
			crashed = append(crashed[:i], crashed[i+1:]...)
			if _, err := e.do(t, c.who, c.cmd); errors.Is(err, errDisk) {
				t.Fatalf("%s：重送時沒有注入故障，卻回 %v", where("重送"), err)
			}
			prev = checkInvariants(t, e, prev, where(fmt.Sprintf("%s 重送 %+v", c.who.ID, c.cmd)))
		}
		who := actors[rng.intn(len(actors))]
		cmd := randomCommand(&rng, step, issued)
		small, isSmall := cmd.(gm.Adjust)
		isSmall = isSmall && max(small.Amount, -small.Amount) < threshold/2
		if isSmall && split != nil && rng.intn(2) == 0 { // 一半的小額調整接著上一筆拆單：同一個帳號、同一位玩家
			who, small.Player = split.who, split.player
			cmd = small
		}
		issued = append(issued, cmd)
		if rng.intn(10) == 0 {
			e.clock.advance(ttl / 3)
		}
		if rng.intn(8) == 0 { // 第 1 次或第 2 次寫紀錄失敗：寫意圖時、或記完帳寫結果時
			flaky.set(rng.intn(2), 1)
		}
		r, err := e.do(t, who, cmd) // 被拒是常態；不變量才是重點
		flaky.set(0, 0)
		if errors.Is(err, errDisk) {
			s.crashes++
			crashed = append(crashed, sent{who, cmd})
		}
		if adj, ok := cmd.(gm.Adjust); ok && err == nil && !r.Replay && r.Outcome == gm.OutcomePending && max(adj.Amount, -adj.Amount) <= threshold {
			s.cumulative++
		}
		if isSmall && err == nil && !r.Replay && r.Outcome == gm.OutcomeDone { // 直接生效的小額調整才有人接著拆單
			split = &splitter{who, small.Player}
		}
		prev = checkInvariants(t, e, prev, where(fmt.Sprintf("%s 送 %+v", who.ID, cmd)))
	}
	for _, c := range crashed {
		if _, err := e.do(t, c.who, c.cmd); errors.Is(err, errDisk) {
			t.Fatalf("種子 %d 最後重送 %+v：%v", seed, c.cmd, err)
		}
	}
	recs := checkInvariants(t, e, prev, fmt.Sprintf("種子 %d 全部重送之後", seed))
	if d := dangling(recs); len(d) > 0 {
		t.Fatalf("種子 %d：全部重送之後還有 %d 筆沒有結果的意圖：%+v", seed, len(d), d)
	}
	return s
}

func randomCommand(rng *splitmix, step int, issued []gm.Command) gm.Command {
	id := gm.CommandID(fmt.Sprintf("c%d", step))
	switch k := rng.intn(10); {
	case k < 2 && len(issued) > 0: // 重送一道之前的指令
		return issued[rng.intn(len(issued))]
	case k < 6:
		span := 4 * threshold // 一半的調整在 ±2 倍門檻內，一半是門檻三分之一以內的小額（拆單）
		if rng.intn(2) == 0 {
			span = 2 * threshold / 3
		}
		amount := int64(rng.intn(int(span))) - span/2
		if amount == 0 {
			amount = 1
		}
		return gm.Adjust{ID: id, Game: game, Player: players[rng.intn(len(players))], Amount: amount, Reason: "隨機"}
	case k < 9:
		return gm.Approve{ID: id, Request: pickRequest(rng, step)}
	default:
		return gm.Reject{ID: id, Request: pickRequest(rng, step), Note: "隨機"}
	}
}

// pickRequest 挑一個之前的指令編號當申請編號；有的是申請、有的不是、有的已經決定過。
func pickRequest(rng *splitmix, step int) gm.RequestID {
	if step == 0 {
		return "c0"
	}
	return gm.RequestID(fmt.Sprintf("c%d", rng.intn(step)))
}

func checkInvariants(t *testing.T, e *env, prev []gm.Record, where string) []gm.Record {
	t.Helper()
	sum := e.balance(t, gm.AdjustAccount) + e.balance(t, memstore.GrantAccount)
	for _, p := range players {
		v := e.balance(t, wallet(p))
		if v < 0 {
			t.Fatalf("%s：玩家 %s 變成 %d", where, p, v)
		}
		sum += v
	}
	if sum != 0 {
		t.Fatalf("%s：帳本合計 %d，不是 0", where, sum)
	}
	recs := e.records(t)
	if len(recs) < len(prev) || (len(prev) > 0 && !reflect.DeepEqual(recs[:len(prev)], prev)) {
		t.Fatalf("%s：之前的稽核紀錄被改了", where)
	}
	if err := gm.VerifyChain(recs); err != nil {
		t.Fatalf("%s：%v", where, err)
	}
	for _, r := range recs[len(prev):] {
		if used := directQuota(recs, r); used > threshold {
			t.Fatalf("%s：%s 在 %s 內對 %s 直接生效的調整合計 %d，超過門檻 %d", where, r.Actor, window, r.Input.Player, used, threshold)
		}
	}
	if got, want := e.balance(t, gm.AdjustAccount), -effective(t, e, recs); got != want {
		t.Fatalf("%s：GM 調整帳戶 %d，稽核紀錄說應該是 %d", where, got, want)
	}
	reqs, err := e.svc.Requests(t.Context(), approver)
	if err != nil {
		t.Fatalf("%s：列申請：%v", where, err)
	}
	for _, r := range reqs {
		if r.State == gm.StateApproved && r.DecidedBy == r.Requester {
			t.Fatalf("%s：申請 %s 由提出的人自己核准", where, r.ID)
		}
	}
	return recs
}

// appliedFromAudit 從稽核紀錄算出生效的調整合計：直接生效的調整加上核准且套用的申請。和帳本是兩條獨立的路。
func appliedFromAudit(t *testing.T, recs []gm.Record) int64 {
	t.Helper()
	created := map[gm.RequestID]int64{}
	var total int64
	for _, r := range recs {
		switch {
		case r.Action == gm.ActionAdjust && r.Outcome == gm.OutcomeDone:
			total += r.Input.Amount
		case r.Event == gm.EventCreated:
			created[r.Request] = r.Input.Amount
		case r.Event == gm.EventApproved:
			amt, ok := created[r.Request]
			if !ok {
				t.Fatalf("核准了沒有提出過的申請 %s", r.Request)
			}
			total += amt
		}
	}
	return total
}

// directQuota 是 r 這一筆決定直接生效的調整，連同同一個帳號在它之前 window 內對同一位玩家、同一款遊戲的其他直接生效決定，絕對值的合計。
// 「決定直接生效」是調整的意圖紀錄、而且結果不是被拒（帳本拒絕的不算）；r 不是這種紀錄時回 0。從稽核紀錄直接算，不呼叫被測的程式。
func directQuota(recs []gm.Record, r gm.Record) int64 {
	refused := map[gm.CommandID]bool{}
	for _, s := range recs {
		if s.Action == gm.ActionAdjust && s.Outcome == gm.OutcomeRefused {
			refused[s.Command] = true
		}
	}
	direct := func(s gm.Record) bool {
		return s.Action == gm.ActionAdjust && s.Outcome == gm.OutcomeApplying && !refused[s.Command]
	}
	if !direct(r) {
		return 0
	}
	var used int64
	for _, s := range recs {
		if direct(s) && s.Actor == r.Actor && s.Input.Game == r.Input.Game && s.Input.Player == r.Input.Player &&
			!s.At.After(r.At) && s.At.After(r.At.Add(-window)) {
			used += max(s.Input.Amount, -s.Input.Amount)
		}
	}
	return used
}

// dangling 是還沒有結果的意圖紀錄：中斷在寫意圖之後、寫結果之前，等同一個編號重送。
func dangling(recs []gm.Record) []gm.Record {
	last := map[gm.CommandID]gm.Record{}
	for _, r := range recs {
		last[r.Command] = r
	}
	var out []gm.Record
	for _, r := range recs {
		if r.Outcome == gm.OutcomeApplying && last[r.Command].Seq == r.Seq {
			out = append(out, r)
		}
	}
	return out
}

// effective 是稽核紀錄說 GM 調整帳戶應該付出的合計：生效的結果（appliedFromAudit），加上還沒有結果、帳本已經記了的意圖。
// 後者是中斷在記帳與寫結果之間的指令：帳已經記了，重送時補寫結果。
func effective(t *testing.T, e *env, recs []gm.Record) int64 {
	t.Helper()
	total := appliedFromAudit(t, recs)
	created := map[gm.RequestID]gm.Input{}
	for _, r := range recs {
		if r.Event == gm.EventCreated {
			created[r.Request] = r.Input
		}
	}
	for _, r := range dangling(recs) {
		in := r.Input // 直接生效的調整：意圖帶著內容；核准：內容是提出申請時的
		if r.Action == gm.ActionApprove {
			in = created[r.Request]
		}
		if e.ledgers[in.Game].Applied(r.EffectKey) {
			total += in.Amount
		}
	}
	return total
}
