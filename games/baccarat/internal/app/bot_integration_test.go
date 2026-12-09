//go:build integration

package app

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// L6 的 bot 從前綴底下登入、押一注、等到結算；三個同時上桌，每個的積分照輸贏變動。
func TestBotPlaysOneRoundUnderPathPrefix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		cli := &botclient.Client{Base: r.srv.URL + prefix, HTTP: r.srv.Client()}
		var wg sync.WaitGroup
		for i, area := range []pb.Area{pb.Area_AREA_BANKER, pb.Area_AREA_PLAYER, pb.Area_AREA_BANKER} {
			wg.Go(func() {
				res, err := cli.PlayOne(t.Context(), fmt.Sprintf("L6-%d", i+1), area, 20)
				if err != nil {
					t.Errorf("bot %d：%v", i+1, err)
					return
				}
				if res.RoundID == "" || res.Voided || res.Winner == pb.Area_AREA_UNSPECIFIED {
					t.Errorf("bot %d 的結果不完整：%+v", i+1, res)
					return
				}
				if want := expectAfter(res); res.After != want {
					t.Errorf("bot %d：押 %s 20、開 %s，結算後 %d，應為 %d", i+1, area, res.Winner, res.After, want)
				}
			})
		}
		wg.Wait()
	})
}

// expectAfter 照 game-rules.md 的賠率算押 20 之後的積分：閒 1 賠 1、莊 1 賠 0.95、開和時閒莊退回本金。
func expectAfter(res *botclient.Result) uint64 {
	switch {
	case res.Winner == pb.Area_AREA_TIE:
		return res.Before
	case res.Winner != res.Area:
		return res.Before - 20
	case res.Area == pb.Area_AREA_BANKER:
		return res.Before + 19
	default:
		return res.Before + 20
	}
}
