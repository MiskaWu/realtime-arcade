package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// 示範資料：啟動時用 platform/gm 的服務與記憶體替身跑一段固定的操作，稽核紀錄就是服務真的寫出來的（雜湊鏈由 memstore 串）。
// 玩家與帳號都是虛構的；帳本是記憶體替身，沒有接任何遊戲。時間固定，每次啟動的內容一模一樣。

const demoGame gm.GameID = "baccarat"

// demoActor 是示範用的 GM 帳號；name 是頁面上顯示的名字。
type demoActor struct {
	gm.Actor
	name string
}

var (
	demoViewer   = demoActor{gm.Actor{ID: "demo-an", Roles: []gm.Role{gm.RoleViewer}}, "小安"}
	demoSupport  = demoActor{gm.Actor{ID: "demo-zhe", Roles: []gm.Role{gm.RoleSupport}}, "阿哲"}
	demoOperator = demoActor{gm.Actor{ID: "demo-mia", Roles: []gm.Role{gm.RoleOperator}}, "Mia"}
	demoApprover = demoActor{gm.Actor{ID: "demo-zhou", Roles: []gm.Role{gm.RoleApprover}}, "老周"}
)

// demoStart 是示範操作開始的時刻（台北時間 2026-12-10 10:00）。
var demoStart = time.Date(2026, 12, 10, 2, 0, 0, 0, time.UTC)

// taipei 是頁面顯示時間用的時區；用固定時差，不依賴執行環境的時區資料庫。
var taipei = time.FixedZone("UTC+8", 8*60*60)

// demoStep 是一步示範操作：在開始後 at 的時刻，由 who 送出 cmd。
type demoStep struct {
	at  time.Duration
	who demoActor
	cmd gm.Command
}

var demoSteps = []demoStep{
	{2 * time.Minute, demoSupport, gm.Adjust{ID: "demo-1", Game: demoGame, Player: "p-1024", Amount: 300, Reason: "斷線那局沒有結算，補回押注"}},
	{15 * time.Minute, demoViewer, gm.Adjust{ID: "demo-2", Game: demoGame, Player: "p-1024", Amount: 50, Reason: "想順手補一點"}},
	{40 * time.Minute, demoOperator, gm.Adjust{ID: "demo-3", Game: demoGame, Player: "p-2048", Amount: 5000, Reason: "週末活動獎勵，名單見活動頁"}},
	{58 * time.Minute, demoOperator, gm.Approve{ID: "demo-4", Request: "demo-3", Note: "營運想直接核准自己提的申請"}},
	{65 * time.Minute, demoApprover, gm.Approve{ID: "demo-5", Request: "demo-3", Note: "已對過活動名單"}},
	{3*time.Hour + 20*time.Minute, demoSupport, gm.Adjust{ID: "demo-6", Game: demoGame, Player: "p-4096", Amount: -2000, Reason: "重複派彩，收回多給的部分"}},
	{3*time.Hour + 45*time.Minute, demoApprover, gm.Reject{ID: "demo-7", Request: "demo-6", Note: "先查清楚是哪一局再提"}},
	{4*time.Hour + 10*time.Minute, demoSupport, gm.Adjust{ID: "demo-8", Game: demoGame, Player: "p-4096", Amount: -900, Reason: "收回重複派彩的那一局"}},
}

// demoBalances 是示範玩家一開始的積分。
var demoBalances = map[gm.PlayerID]int64{"p-1024": 1200, "p-2048": 800, "p-4096": 500}

// demoView 是頁面要的資料：稽核紀錄與帳號的顯示名字。
type demoView struct {
	records []gm.Record
	names   map[gm.OperatorID]string
}

// fixedClock 是示範用的時鐘：每一步之前撥到那一步的時刻。
type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }

// seedDemo 跑一遍示範操作，回稽核紀錄。被拒的指令也會寫進紀錄，那是示範的一部分，不是失敗。
func seedDemo(ctx context.Context) (*demoView, error) {
	ledger := memstore.NewLedger()
	for p, n := range demoBalances {
		if err := ledger.Grant(ctx, p, n); err != nil {
			return nil, fmt.Errorf("示範玩家 %s 的積分: %w", p, err)
		}
	}
	audit := memstore.NewAudit()
	clock := &fixedClock{t: demoStart}
	svc, err := gm.New(gm.Policy{
		Games:           []gm.GameID{demoGame},
		AdjustThreshold: 1_000,
		AdjustWindow:    24 * time.Hour,
		AdjustLimit:     100_000,
		RequestTTL:      24 * time.Hour,
		Writes:          true, // 只寫進這份記憶體替身；頁面上沒有任何寫入的路徑。例外登記在 platform/gm/writes_guard_test.go
	}, gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{demoGame: ledger}, Audit: audit, Clock: clock})
	if err != nil {
		return nil, fmt.Errorf("示範服務: %w", err)
	}
	names := map[gm.OperatorID]string{}
	for _, s := range demoSteps {
		names[s.who.ID] = s.who.name
		clock.t = demoStart.Add(s.at)
		if _, derr := svc.Do(ctx, s.who.Actor, s.cmd); derr != nil && !refusedOnPurpose(derr) {
			return nil, fmt.Errorf("示範操作: %w", derr)
		}
	}
	records, err := audit.List(ctx, gm.Filter{})
	if err != nil {
		return nil, fmt.Errorf("列示範紀錄: %w", err)
	}
	return &demoView{records: records, names: names}, nil
}

// refusedOnPurpose 是示範裡刻意安排的被拒：沒有權限（含營運想核准自己提的申請：營運角色本來就不能核准）、餘額不足。
func refusedOnPurpose(err error) bool {
	return errors.Is(err, gm.ErrForbidden) || errors.Is(err, gm.ErrInsufficient)
}
