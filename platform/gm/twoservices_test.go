package gm_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/filestore"
)

// cutIn 在第 skip+1 次附加之前，讓別人先做一件事：換版時另一份服務剛好插在「判斷」與「寫入」之間。
type cutIn struct {
	gm.Audit
	skip   int
	before func()
	always bool // 每一次都插隊
}

func (c *cutIn) Append(ctx context.Context, r gm.Record) (gm.Record, error) {
	if c.skip > 0 {
		c.skip--
	} else if do := c.before; do != nil {
		if !c.always {
			c.before = nil
		}
		do()
	}
	return c.Audit.Append(ctx, r)
}

// openLog 開一次稽核紀錄的檔案。
func openLog(t *testing.T, path string) *filestore.Audit {
	t.Helper()
	a, err := filestore.Open(t.Context(), path, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

// twoServices 是換版時同時在跑的兩份服務：各開一次同一個稽核檔，接同一款遊戲的帳。e.svc 是慢的那一份，它的附加經過 cut；
// 回傳的是另一份。
func twoServices(t *testing.T) (e *env, cut *cutIn, other *gm.Service) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	cut = &cutIn{Audit: openLog(t, path)}
	e = newEnvWith(t, policy(), func(gm.Audit) gm.Audit { return cut })
	other, err := gm.New(policy(), gm.Deps{Ledgers: e.deps(), Audit: openLog(t, path), DemoAudit: e.demo, Clock: e.clock})
	if err != nil {
		t.Fatal(err)
	}
	return e, cut, other
}

// 換版時兩位核准人在兩份服務上同時決定同一筆申請：只有先寫進去的那一位算數，另一位得到「已經決定過了」。
// 兩個都寫進去的話，申請會收到狀態機不允許的事件，之後整份申請清單都讀不出來（ErrCorrupt）。
func TestTwoServicesDecideTheSameRequest(t *testing.T) {
	t.Parallel()
	for name, late := range map[string]gm.Command{
		"晚到的是核准": gm.Approve{ID: "late", Request: "big"},
		"晚到的是駁回": gm.Reject{ID: "late", Request: "big", Note: "不行"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, cut, other := twoServices(t)
			e.mustDo(t, operator, adjust("big", "p1", 2*threshold))
			cut.before = func() {
				if r, err := other.Do(t.Context(), approver2, gm.Approve{ID: "first", Request: "big"}); err != nil || r.Outcome != gm.OutcomeDone {
					t.Errorf("先到的核准 %+v、%v", r, err)
				}
			}
			e.wantErr(t, approver, late, gm.ErrNotPending)
			if r := e.request(t, "big"); r.State != gm.StateApproved || r.DecidedBy != approver2.ID {
				t.Errorf("申請 %s、決定的人 %s，要由先到的 %s 核准", r.State, r.DecidedBy, approver2.ID)
			}
			if got := e.balance(t, wallet("p1")); got != 2*threshold {
				t.Errorf("玩家 %d，要 %d", got, 2*threshold)
			}
		})
	}
}

// 同一個帳號在兩份服務上同時各送一筆門檻內的調整，合計超過門檻：晚寫進去的那一筆要成為申請，不能兩筆都直接生效。
func TestTwoServicesShareTheQuota(t *testing.T) {
	t.Parallel()
	e, cut, other := twoServices(t)
	part := threshold*2/3 + 1
	cut.before = func() {
		if r, err := other.Do(t.Context(), support, adjust("first", "p1", part)); err != nil || r.Outcome != gm.OutcomeDone {
			t.Errorf("先到的調整 %+v、%v", r, err)
		}
	}
	if r := e.mustDo(t, support, adjust("late", "p1", part)); r.Outcome != gm.OutcomePending {
		t.Errorf("晚到的調整 %+v，要成為申請", r)
	}
	if got := e.balance(t, wallet("p1")); got != part {
		t.Errorf("玩家 %d，要 %d", got, part)
	}
}

// 同一道指令同時送到兩份服務（逾時重送落在另一份）：帳只記一次，兩邊都回同一個結果。
// 插隊在寫意圖之前，與記完帳、寫結果之前。
func TestTwoServicesRunTheSameCommand(t *testing.T) {
	t.Parallel()
	for _, cp := range crashPoints {
		t.Run(cp.name, func(t *testing.T) {
			t.Parallel()
			e, cut, other := twoServices(t)
			var first gm.Result
			cut.skip, cut.before = cp.skip, func() {
				var err error
				if first, err = other.Do(t.Context(), support, adjust("c", "p1", 10)); err != nil {
					t.Errorf("另一份：%v", err)
				}
			}
			r := e.mustDo(t, support, adjust("c", "p1", 10))
			first.Replay = true
			if r != first {
				t.Errorf("這一份回 %+v，要和另一份寫下的一樣、標成重送 %+v", r, first)
			}
			if got := e.balance(t, wallet("p1")); got != 10 {
				t.Errorf("玩家 %d，要 10", got)
			}
		})
	}
}

// 一直有人插隊：試了上限次數就放棄、回可以重送的錯，什麼都沒寫；之後用同一個編號重送照常。
func TestRejudgeGivesUp(t *testing.T) {
	t.Parallel()
	e, cut, other := twoServices(t)
	n := 0
	cut.always, cut.before = true, func() {
		n++
		if _, err := other.Do(t.Context(), operator2, adjust(fmt.Sprintf("x%d", n), "p2", 2*threshold)); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := e.do(t, support, adjust("c", "p1", 10)); !errors.Is(err, gm.ErrStale) || r.Outcome != "" {
		t.Fatalf("一直被插隊：%+v、%v，要 ErrStale、沒有結果", r, err)
	}
	cut.before = nil
	if r := e.mustDo(t, support, adjust("c", "p1", 10)); r.Outcome != gm.OutcomeDone || r.Replay {
		t.Errorf("沒有人插隊之後重送 %+v，要是第一次生效", r)
	}
}

// 兩份服務真的同時跑：十筆申請，兩位核准人在兩份上搶著決定；每一筆恰好一個人決定，帳、紀錄、申請清單都對得上。
func TestTwoServicesRace(t *testing.T) {
	t.Parallel()
	e, _, other := twoServices(t)
	const n = 10
	for i := range n {
		e.mustDo(t, operator, adjust(fmt.Sprintf("big%d", i), "p1", 2*threshold))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := map[gm.RequestID]int{}
	for who, svc := range map[string]*gm.Service{"a": e.svc, "b": other} {
		actor := map[string]gm.Actor{"a": approver, "b": approver2}[who]
		for i := range n {
			wg.Go(func() {
				id := gm.RequestID(fmt.Sprintf("big%d", i))
				r, err := svc.Do(t.Context(), actor, gm.Approve{ID: gm.CommandID(fmt.Sprintf("%s%d", who, i)), Request: id})
				switch {
				case err == nil && r.Outcome == gm.OutcomeDone:
					mu.Lock()
					defer mu.Unlock()
					done[id]++
				case !errors.Is(err, gm.ErrNotPending):
					t.Errorf("%s 核准 %s：%+v、%v", who, id, r, err)
				}
			})
		}
	}
	wg.Wait()
	for i := range n {
		if id := gm.RequestID(fmt.Sprintf("big%d", i)); done[id] != 1 {
			t.Errorf("%s 被核准 %d 次，要 1 次", id, done[id])
		}
	}
	if got := e.balance(t, wallet("p1")); got != n*2*threshold {
		t.Errorf("玩家 %d，要 %d", got, n*2*threshold)
	}
	rs, err := other.Requests(t.Context(), approver)
	if err != nil || len(rs) != n {
		t.Errorf("申請清單 %d 筆、%v，要 %d 筆", len(rs), err, n)
	}
}
