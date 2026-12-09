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

// 驗收 G3：隨機的一串調整、核准、駁回、重送、越權與過期之後，每一步都成立：
//   - 這款遊戲帳本裡全部帳戶合計為 0（複式記帳）；玩家帳戶不為負；
//   - GM 調整帳戶恰好是稽核紀錄裡「生效」的調整金額合計的負數（帳本與紀錄對得上，沒有漏記也沒有記兩次）；
//   - 稽核紀錄只增不改：前一步的紀錄原封不動是這一步的前綴，雜湊串得起來；
//   - 拆單繞不過門檻：每一筆直接生效的調整，連同同一個帳號在 window 內對同一位玩家、同一款遊戲的其他直接生效調整，絕對值合計不超過門檻。
//
// 固定的種子之外另跑一個隨機種子，失敗時印出種子。
func TestInvariantsUnderRandomCommands(t *testing.T) {
	t.Parallel()
	var b [8]byte
	_, _ = rand.Read(b[:])
	seeds := []uint64{1, 2, 3, 42, 20261209, binary.LittleEndian.Uint64(b[:])}
	for _, seed := range seeds {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			runRandom(t, seed, 400)
		})
	}
}

var (
	players = []gm.PlayerID{"p1", "p2", "p3"}
	actors  = []gm.Actor{viewer, support, operator, operator2, approver, approver2, promoted, dual}
)

func runRandom(t *testing.T, seed uint64, steps int) {
	t.Helper()
	rng := splitmix(seed)
	e := newEnv(t)
	for _, p := range players {
		e.grant(t, p, 3*threshold)
	}
	issued := make([]gm.Command, 0, steps) // 送過的指令，拿來重送
	cumulative := 0                        // 單筆在門檻內、因為累計而成為申請的次數
	views := 0                             // 查到資料的查詢次數
	var prev []gm.Record
	for step := range steps {
		who := actors[rng.intn(len(actors))]
		cmd := randomCommand(&rng, step, issued)
		issued = append(issued, cmd)
		if rng.intn(10) == 0 {
			e.clock.advance(ttl / 3)
		}
		r, err := e.do(t, who, cmd) // 被拒是常態；不變量才是重點
		if adj, ok := cmd.(gm.Adjust); ok && err == nil && !r.Replay && r.Outcome == gm.OutcomePending && max(adj.Amount, -adj.Amount) <= threshold {
			cumulative++
		}
		if rng.intn(5) == 0 { // 夾一次查詢：查詢的紀錄不能干擾下面的不變量
			if viewRandom(t, e, who, players[rng.intn(len(players))], seed, step) {
				views++
			}
		}
		prev = checkInvariants(t, e, prev, fmt.Sprintf("種子 %d 第 %d 步（%s 送 %+v）", seed, step, who.ID, cmd))
	}
	if views == 0 {
		t.Fatalf("種子 %d：%d 步裡沒有一次查到資料，查詢的不變量等於沒測到", seed, steps)
	}
	if cumulative == 0 {
		t.Fatalf("種子 %d：%d 步裡沒有一筆因為累計而成為申請，拆單的不變量等於沒測到", seed, steps)
	}
}

// viewRandom 查一位玩家：查到的餘額要和帳本相同；除了不合規定的帳號（不寫紀錄），每次查詢剛好寫一筆紀錄。回報有沒有查到資料。
func viewRandom(t *testing.T, e *env, who gm.Actor, p gm.PlayerID, seed uint64, step int) bool {
	t.Helper()
	before := len(e.records(t))
	v, err := e.view(t, who, query(p))
	want := before + 1
	if errors.Is(err, gm.ErrInvalid) {
		want = before
	}
	if got := len(e.records(t)); got != want {
		t.Fatalf("種子 %d 第 %d 步：%s 查 %s 之後紀錄 %d 筆，要 %d 筆（%v）", seed, step, who.ID, p, got, want, err)
	}
	if err == nil && v.Balance != e.balance(t, wallet(p)) {
		t.Fatalf("種子 %d 第 %d 步：%s 查到 %s 的餘額 %d，帳本是 %d", seed, step, who.ID, p, v.Balance, e.balance(t, wallet(p)))
	}
	return err == nil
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
	if got, want := e.balance(t, gm.AdjustAccount), -appliedFromAudit(t, recs); got != want {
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

// directQuota 是 r 這一筆直接生效的調整，連同同一個帳號在它之前 window 內對同一位玩家、同一款遊戲的其他直接生效調整，絕對值的合計。
// r 不是直接生效的調整時回 0。從稽核紀錄直接算，不呼叫被測的程式。
func directQuota(recs []gm.Record, r gm.Record) int64 {
	direct := func(s gm.Record) bool { return s.Action == gm.ActionAdjust && s.Outcome == gm.OutcomeDone }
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
