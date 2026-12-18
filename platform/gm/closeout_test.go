package gm_test

import (
	"errors"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// moved 讓遊戲換到另一個開機編號：之後收寫入的與讀得到的位子標記都是 a/boot-2，帶 a/boot-1 的重送一律回換了位子。
func moved(pl *pinnedLedger) {
	pl.set(func(l *pinnedLedger) { l.live, l.next, l.postErr, l.lost = "a/boot-2", "a/boot-2", nil, false })
}

// danglingOf 是 a 看到的、指令 id 那一筆懸著的意圖。
func danglingOf(t *testing.T, e *env, a gm.Actor, id gm.CommandID) gm.DanglingIntent {
	t.Helper()
	ds, err := e.svc.Dangling(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Command == id {
			return d
		}
	}
	t.Fatalf("懸著的意圖 %+v 裡沒有 %s", ds, id)
	return gm.DanglingIntent{}
}

// 驗收 g-gm-closeout CO2、CO3：第一次送出時帳記上了、回應丟了，之後遊戲重開過，重送與接手都完成不了。
// 核准人查過遊戲那邊的帳、寫「已生效」結案：服務先重送一次（遊戲回換了位子），才照查到的寫結果，不再記帳。
// 結果紀錄記結案的人與備註，對帳把它算進生效合計。
func TestCloseOutApplied(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	pl.set(func(l *pinnedLedger) { l.lost = true })
	if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, errDisk) {
		t.Fatalf("回應丟了，錯誤 %v", err)
	}
	moved(pl)
	if _, err := e.do(t, operator, adjust("c1", "p1", 300)); !errors.Is(err, gm.ErrTargetChanged) {
		t.Fatalf("重開之後重送，錯誤 %v，要 ErrTargetChanged", err)
	}
	if d := danglingOf(t, e, approver, "c1"); !d.Moved {
		t.Errorf("懸著的意圖 %+v，要標出遊戲換了位子", d)
	}
	_, before := pl.snapshot()
	note := "查了百家樂的帳，交易 gm/c1 在"
	res, err := e.svc.CloseOut(t.Context(), approver, gm.CloseOut{Command: "c1", Found: gm.FoundApplied, Note: note})
	if err != nil || res.Outcome != gm.OutcomeDone || res.Replay {
		t.Fatalf("結案 %+v、%v，要生效", res, err)
	}
	if _, after := pl.snapshot(); len(after) != len(before)+1 || after[len(after)-1].Pin != "a/boot-1" {
		t.Errorf("結案前要照意圖重送一次（帶第一次的標記），送了 %d 次", len(after)-len(before))
	}
	consistent(t, e)
	if got := e.balance(t, wallet("p1")); got != 1_300 {
		t.Errorf("玩家 %d，要 1300：帳只在第一次記過", got)
	}
	rs := e.records(t)
	intent, last := rs[0], rs[len(rs)-1]
	if last.Actor != approver.ID || last.Command != "c1" || last.Note != note || last.Input != intent.Input || last.EffectKey != intent.EffectKey {
		t.Errorf("結果紀錄 %+v，要記結案的人與備註，編號與內容照原本的", last)
	}
	if again, err := e.svc.CloseOut(t.Context(), approver2, gm.CloseOut{Command: "c1", Found: gm.FoundNotApplied, Note: "再按一次"}); err != nil || !again.Replay || again.Outcome != gm.OutcomeDone {
		t.Errorf("再結一次 %+v、%v，要回同一個結果", again, err)
	}
	if r := e.mustDo(t, operator, adjust("c1", "p1", 300)); !r.Replay || r.Outcome != gm.OutcomeDone {
		t.Errorf("原帳號重送 %+v，要回結案寫下的結果", r)
	}
}

// 驗收 g-gm-closeout CO3、CO4：核准的意圖在遊戲重開後才送出，帳沒有記上。另一位核准人查過、寫「沒生效」結案：
// 結果是被拒（not_applied），申請變成套用失敗，帳本不動。寫下意圖的人自己不能結案，不是核准角色也不能。
func TestCloseOutNotApplied(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.mustDo(t, support, adjust("r", "p1", 2*threshold))
	pl.set(func(l *pinnedLedger) { l.live = "a/boot-2" }) // 取完標記之後，那個位子重開了
	if _, err := e.do(t, approver, gm.Approve{ID: "ok", Request: "r", Note: "已確認"}); !errors.Is(err, gm.ErrTargetChanged) {
		t.Fatalf("核准時換了位子，錯誤 %v", err)
	}
	if d := danglingOf(t, e, approver, "ok"); d.Moved {
		t.Errorf("讀得到的標記還是 a/boot-1，不算換了位子：%+v", d)
	}
	moved(pl)
	if d := danglingOf(t, e, approver2, "ok"); !d.Moved {
		t.Errorf("懸著的核准 %+v，要標出遊戲換了位子", d)
	}
	co := gm.CloseOut{Command: "ok", Found: gm.FoundNotApplied, Note: "百家樂的帳上沒有 gm/r"}
	if _, err := e.svc.CloseOut(t.Context(), approver, co); !errors.Is(err, gm.ErrOwnIntent) {
		t.Errorf("寫下意圖的人自己結案：%v，要 ErrOwnIntent", err)
	}
	if _, err := e.svc.CloseOut(t.Context(), operator, co); !errors.Is(err, gm.ErrForbidden) {
		t.Errorf("營運結案：%v，要 ErrForbidden", err)
	}
	res, err := e.svc.CloseOut(t.Context(), approver2, co)
	if !errors.Is(err, gm.ErrNotApplied) || res.Outcome != gm.OutcomeRefused || res.Code != "not_applied" || res.Request != "r" {
		t.Fatalf("結案 %+v、%v，要被拒、not_applied", res, err)
	}
	consistent(t, e)
	if got := e.balance(t, wallet("p1")); got != 0 {
		t.Errorf("玩家 %d，帳本不該動", got)
	}
	r := e.request(t, "r")
	if r.State != gm.StateFailed || r.DecidedBy != approver.ID || r.TakenBy != approver2.ID {
		t.Errorf("申請 %+v，要套用失敗、%s 核准、%s 結案", r, approver.ID, approver2.ID)
	}
	if again, err := e.svc.CloseOut(t.Context(), approver2, co); !errors.Is(err, gm.ErrNotApplied) || !again.Replay {
		t.Errorf("再結一次 %+v、%v，要回同一個結果", again, err)
	}
}

// 驗收 g-gm-closeout CO2：先重送一次。遊戲沒換位子、重送完成時照常寫結果，不收人查到的；遊戲連不上（不是換了位子）
// 就不結，意圖留著，晚點再結。
func TestCloseOutResendsFirst(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	e.grant(t, "p1", 1_000)
	pl.set(func(l *pinnedLedger) { l.postErr = errDisk })
	for _, id := range []string{"c1", "c2"} {
		if _, err := e.do(t, operator, adjust(id, "p1", 100)); !errors.Is(err, errDisk) {
			t.Fatalf("遊戲連不上，錯誤 %v", err)
		}
	}
	if d := danglingOf(t, e, approver, "c1"); d.Moved {
		t.Errorf("位子沒變，不算換了位子：%+v", d)
	}
	if _, err := e.svc.CloseOut(t.Context(), approver, gm.CloseOut{Command: "c2", Found: gm.FoundNotApplied, Note: "查不到"}); !errors.Is(err, errDisk) || errors.Is(err, gm.ErrTargetChanged) {
		t.Errorf("遊戲連不上時結案：%v，要原本的錯、不結", err)
	}
	if d := danglingOf(t, e, approver, "c2"); d.Command != "c2" {
		t.Errorf("連不上時意圖要留著：%+v", d)
	}
	pl.set(func(l *pinnedLedger) { l.postErr = nil })
	res, err := e.svc.CloseOut(t.Context(), approver, gm.CloseOut{Command: "c1", Found: gm.FoundNotApplied, Note: "以為沒記上"})
	if err != nil || res.Outcome != gm.OutcomeDone {
		t.Fatalf("重送完成時 %+v、%v，要照常生效", res, err)
	}
	if rs := e.records(t); rs[len(rs)-1].Note != "" {
		t.Errorf("重送完成的結果不該帶結案的備註：%+v", rs[len(rs)-1])
	}
	pl.set(func(l *pinnedLedger) { l.pinErr = errDisk })
	if d := danglingOf(t, e, approver, "c2"); d.Moved {
		t.Errorf("讀不到遊戲現在的位子，不算換了位子：%+v", d)
	}
}

// 驗收 g-gm-closeout CO1：結案只給核准角色，備註必填，查到的結果只有兩種，編號要是懸著的意圖。
func TestCloseOutIsChecked(t *testing.T) {
	t.Parallel()
	e, pl := newPinnedEnv(t)
	pl.set(func(l *pinnedLedger) { l.postErr = errDisk })
	if _, err := e.do(t, operator, adjust("c1", "p1", 100)); !errors.Is(err, errDisk) {
		t.Fatal(err)
	}
	ok := gm.CloseOut{Command: "c1", Found: gm.FoundApplied, Note: "查過"}
	for name, c := range map[string]struct {
		a    gm.Actor
		co   gm.CloseOut
		want error
	}{
		"客服":      {support, ok, gm.ErrForbidden},
		"營運":      {operator, ok, gm.ErrForbidden},
		"備註空白":    {approver, gm.CloseOut{Command: "c1", Found: gm.FoundApplied, Note: "  "}, gm.ErrInvalid},
		"查到的結果不明": {approver, gm.CloseOut{Command: "c1", Found: "maybe", Note: "查過"}, gm.ErrInvalid},
		"編號不合格式":  {approver, gm.CloseOut{Command: "a/b", Found: gm.FoundApplied, Note: "查過"}, gm.ErrInvalid},
		"沒有這個意圖":  {approver, gm.CloseOut{Command: "nope", Found: gm.FoundApplied, Note: "查過"}, gm.ErrNoIntent},
	} {
		if _, err := e.svc.CloseOut(t.Context(), c.a, c.co); !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
		}
	}
	if d := danglingOf(t, e, approver, "c1"); d.Command != "c1" {
		t.Errorf("被擋的結案不該動意圖：%+v", d)
	}
}
