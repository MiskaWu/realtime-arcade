package gm_test

import (
	"reflect"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 示範身分對正式紀錄的編號一律當成不存在：用正式那一份已有的編號，和用一個沒用過的編號得到一樣的結果；
// 正式的那一份不動，兩筆調整各記各的帳。
func TestDemoTreatsRealIDsAsUnused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, operator, adjust("x", "p1", 10))
	before := e.records(t)
	used := e.mustDo(t, demoOperator, adjust("x", "p1", 10))
	fresh := e.mustDo(t, demoOperator, adjust("y", "p1", 10))
	if used.Outcome != gm.OutcomeDone || used.Replay || used.Outcome != fresh.Outcome || used.Replay != fresh.Replay {
		t.Errorf("用了正式已有的編號 %+v，沒用過的編號 %+v，要一樣", used, fresh)
	}
	if after := e.records(t); !reflect.DeepEqual(after, before) {
		t.Errorf("正式的那一份被動到：%+v", after)
	}
	wallet, _ := gm.PlayerAccount("p1")
	if got := e.balance(t, wallet); got != 30 {
		t.Errorf("p1 的餘額 %d，要 30（正式一筆、示範兩筆，各記各的）", got)
	}
	// 正式帳號看得到示範那一份，所以反過來照舊是編號衝突。
	e.wantErr(t, operator, adjust("y", "p1", 10), gm.ErrKeyConflict)
}

// 兩份紀錄裡有同一個申請編號（示範身分用了正式已有的編號提出）：正式帳號看到、決定的都是正式那一筆，清單裡只出現一次；
// 示範身分看到的是自己那一筆。
func TestSameRequestIDInBothLogs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.mustDo(t, support, adjust("big", "p1", threshold+1))
	e.mustDo(t, demoSupport, gm.Adjust{ID: "big", Game: "slots", Player: "p2", Amount: threshold + 2, Reason: "示範補發"})
	for _, c := range []struct {
		who  gm.Actor
		want gm.Actor
	}{{approver, support}, {demoApprover, demoSupport}} {
		rs, err := e.svc.Requests(t.Context(), c.who)
		if err != nil {
			t.Fatal(err)
		}
		var got []gm.Request
		for _, r := range rs {
			if r.ID == "big" {
				got = append(got, r)
			}
		}
		if len(got) != 1 || got[0].Requester != c.want.ID || got[0].Demo != c.want.Demo {
			t.Errorf("%s 看到的申請 big：%+v，要只有 %s 提出的那一筆", c.who.ID, got, c.want.ID)
		}
	}
	e.mustDo(t, approver, gm.Approve{ID: "a", Request: "big", Note: "已確認"})
	p1, _ := gm.PlayerAccount("p1")
	if got := e.balance(t, p1); got != threshold+1 {
		t.Errorf("核准之後 p1 的餘額 %d，要 %d（核准的是正式那一筆）", got, threshold+1)
	}
}
