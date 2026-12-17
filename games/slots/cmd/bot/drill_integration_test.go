//go:build integration

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// serve 起完整的伺服器，開演練登入，掛在 /slots/ 前綴底下（和部署時剝掉前綴的反向代理相同）。
func serve(t *testing.T, drillKey string) (string, *app.App) {
	t.Helper()
	a, err := app.New(config.Config{
		JWTSecret: []byte("drill-integration-secret-0123456789abcdef"), GuestPerMin: 1000, ShutdownTimeout: 5 * time.Second, Build: "l3-build",
		Conn:      config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}, // 真人與 bot 都從同一個位址連
		DrillKeys: [][]byte{[]byte(drillKey)},
	}, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/slots/", http.StripPrefix("/slots", a.Handler()))
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		srv.Close()
	})
	return srv.URL + "/slots", a
}

// roundsByTitle 依款式查 [from, 現在] 的結算局數，只看 kind 那種玩家、演練編號是 drillID 的列（真人的演練編號是空的）。
// 營運後台看的就是演練編號不是空的 bot 列。
func roundsByTitle(t *testing.T, a *app.App, from time.Time, kind ops.PlayerKind, drillID string) map[string]uint64 {
	t.Helper()
	res, err := a.StatsBackend().Query(t.Context(), &ops.QueryStatsRequest{
		InterfaceVersion: 1, Bucket: ops.Bucket_BUCKET_ALL, GroupBy: []ops.Dimension{ops.Dimension_DIMENSION_BET_TYPE, ops.Dimension_DIMENSION_DRILL_ID},
		Filter:     &ops.DimensionFilter{PlayerKind: kind},
		FromUnixMs: from.Truncate(time.Minute).UnixMilli(), ToUnixMs: clock.Real{}.Now().Truncate(time.Minute).Add(time.Minute).UnixMilli(),
	}, opsmetrics.Exclusion{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]uint64{}
	for _, r := range res.GetEconomyRows() {
		if got := r.GetDimensions().GetDrillId(); got != drillID {
			t.Errorf("%v 的列帶演練編號 %q，要 %q", kind, got, drillID)
		}
		out[r.GetDimensions().GetBetType()] += r.GetValues().GetSettlements()
	}
	return out
}

// 驗收 c-slots-drill-bot DB2、DB4：照部署後腳本帶的那組參數跑一輪。
//   - 營運後台的查法查得到每一款，每一款的局數都是 bot 數 × 每款局數；腳本靠「一局結束」的行數數 bot，所以一個 bot 剛好一行。
//   - 真人不受影響：演練前玩過的真人，每一款的餘額不變；演練中同時在玩的真人，每一局的餘額都和自己記的帳相同（bot 用戶端逐局核對）；
//     真人的統計只有真人自己的局數。
func TestDrillRunCoversEveryTitleAndLeavesHumansAlone(t *testing.T) {
	key := strings.Repeat("d", 32)
	t.Setenv("MR_DRILL_KEY", key)
	base, a := serve(t, key)
	from := clock.Real{}.Now()
	dirs, err := titles.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	cli := &botclient.Client{Base: base}
	human := func(tok string, rounds int) (map[string]int64, error) {
		out := map[string]int64{}
		for _, d := range dirs {
			r, err := cli.Play(t.Context(), botclient.Options{Title: d.Name(), Rounds: rounds, LineBet: 1, ClientSeed: "human", Token: tok})
			if err != nil {
				return nil, err
			}
			out[d.Name()] = r.Balance
		}
		return out, nil
	}
	login := func() string {
		tok, err := cli.Login(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	earlier, during := login(), login()
	const earlierRounds, duringRounds = 3, 6
	before, err := human(earlier, earlierRounds)
	if err != nil {
		t.Fatal(err)
	}

	alongside := make(chan error, 1)
	go func() {
		_, err := human(during, duringRounds)
		alongside <- err
	}()
	var log bytes.Buffer
	s := readScript(t)
	if err := play(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), s.args(t, base, "a")[1:]); err != nil {
		t.Fatalf("演練：%v\n%s", err, log.String())
	}
	if err := <-alongside; err != nil {
		t.Fatalf("演練中同時在玩的真人：%v", err)
	}
	if n := strings.Count(log.String(), "一局結束"); n != s.bots {
		t.Errorf("%d 個 bot 印了 %d 行「一局結束」\n%s", s.bots, n, log.String())
	}

	bots := roundsByTitle(t, a, from, ops.PlayerKind_PLAYER_KIND_BOT, scriptDrillID)
	humans := roundsByTitle(t, a, from, ops.PlayerKind_PLAYER_KIND_HUMAN, "")
	for _, d := range dirs {
		if got, want := bots[d.Name()], uint64(s.bots*drillRounds); got != want {
			t.Errorf("%s：營運後台看到 %d 局，要 %d", d.Name(), got, want)
		}
		if got := humans[d.Name()]; got != earlierRounds+duringRounds {
			t.Errorf("%s：真人的統計有 %d 局，真人只玩了 %d 局", d.Name(), got, earlierRounds+duringRounds)
		}
	}
	after, err := human(earlier, 0) // 只進場看餘額，不轉
	if err != nil {
		t.Fatal(err)
	}
	for title, want := range before {
		if after[title] != want {
			t.Errorf("%s：演練之後真人的餘額 %d，演練之前 %d", title, after[title], want)
		}
	}
}

// 驗收 c-slots-drill-bot DB2：只在一個部署環境開放的款式，伺服器說沒開放就跳過、照常玩其他款；每個環境都開放的款式說沒開放就是失敗，不默默少一款。
func TestDrillSkipsOnlyTitlesNotOpenEverywhere(t *testing.T) {
	base, _ := serve(t, strings.Repeat("d", 32))
	cli := &botclient.Client{Base: base}
	quiet := slog.New(slog.DiscardHandler)
	open := leg{title: titles.Default}
	for _, c := range []struct {
		name   string
		legs   []leg
		rounds int
		err    error
	}{
		{"只在預備站開放的款式沒開", []leg{{title: "no-such-title", optional: true}, open}, 1, nil},
		{"每個環境都開放的款式沒開", []leg{{title: "no-such-title"}, open}, 0, botclient.ErrTitleClosed},
		{"一款都沒玩到", []leg{{title: "no-such-title", optional: true}}, 0, errNothingPlayed},
	} {
		r, err := tour(t.Context(), quiet, cli, "bot-1", playOptions{legs: c.legs, rounds: 1, lineBet: 1})
		if !errors.Is(err, c.err) || err == nil && r.Rounds != c.rounds {
			t.Errorf("%s：%+v, %v；要 %d 局、%v", c.name, r, err, c.rounds, c.err)
		}
	}
}
