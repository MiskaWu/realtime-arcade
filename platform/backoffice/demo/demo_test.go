package demo_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/demo"
)

// 部署出去的示範站要有數字可看，而且整頁走示範模式：三款都在，至少兩款公開中，有超出容許帶的列可以跳。
func TestSetupPublishesDemoNumbers(t *testing.T) {
	now := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	games, clients := demo.Setup(now)
	tr, err := backoffice.OpenTracker(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	v := backoffice.NewRefresher(games, clients, tr).Build(context.Background(), now)
	if !v.Demo {
		t.Error("示範資料的頁面要走示範模式")
	}
	if len(v.Games) != 3 {
		t.Fatalf("應該有三款遊戲，得到 %d", len(v.Games))
	}
	ok, out := 0, 0
	for _, g := range v.Games {
		if g.Status != backoffice.StatusOK {
			continue
		}
		ok++
		for _, d := range g.Ranges[backoffice.RangeAll].Drills {
			for _, r := range d.RTP {
				if r.Verdict == backoffice.VerdictOutside {
					out++
				}
			}
		}
	}
	if ok < 2 || out == 0 {
		t.Errorf("示範資料應該至少兩款公開中、有一列超出，得到 %d 款公開、%d 列超出", ok, out)
	}
}

// 呼叫兩次互不影響（每次都是新的替身，不共用全域狀態）。
func TestSetupIndependentCalls(t *testing.T) {
	now := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	_, a := demo.Setup(now)
	_, b := demo.Setup(now)
	if a["slots"] == b["slots"] {
		t.Error("兩次 Setup 不應該共用同一個替身")
	}
}
