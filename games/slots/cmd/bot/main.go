// Command bot 是老虎機的無頭 bot，走真實的 HTTPS 與 WebSocket；每個 bot 用自己記的帳核對伺服器回的餘額。
//
//	bot play --base https://host/slots --count 3 --name L6   # 部署後檢查（deploy/smoke/l6.sh）：3 個 bot 各轉一局預設款式
//	bot play --rounds 50 --line-bet 10                       # 本機：一個 bot 轉 50 局
//	MR_DRILL_KEY=… bot play --drill-id d1 --cohort a --count 4 --timeout 180s   # 部署後的演練（deploy/smoke/drill.sh）：每個 bot 把每一款各轉 20 局
//	bot gameday --plan plan.json --server-log server.log --out result.json   # 演練（tools/gameday）
//
// 每個 bot 打完印一行「一局結束」（部署後的兩支腳本以它數 bot）；有任何一個失敗，結束碼是 1。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

var (
	errUsage = errors.New("用法：bot play [旗標]，或 bot gameday --plan 計畫檔 --out 結果檔")
	errDrill = errors.New("--drill-id 與 --cohort 要一起給，演練憑證放在環境變數 MR_DRILL_KEY")
	// errNothingPlayed：要玩的款式伺服器都沒開放。
	errNothingPlayed = errors.New("要玩的款式一款都沒開放")
)

// drillRounds 是演練登入沒指定局數時每一款轉幾局：營運後台的每一款都有數字，又放得進部署後那一步的時間與統計紀錄的空間
// （TestDrillFitsItsBudgets 照 deploy/smoke/drill.sh 的輪數與 bot 數算）。
const drillRounds = 20

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger, os.Args[1:]); err != nil {
		logger.ErrorContext(context.Background(), "bot 結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

func run(logger *slog.Logger, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch args[0] {
	case "play":
		return play(ctx, logger, args[1:])
	case "gameday":
		return drill(ctx, logger, args[1:])
	}
	return errUsage
}

// leg 是一個 bot 要玩的一款。
type leg struct {
	title    string
	optional bool // 不是每個部署環境都開放（engine.md §3.2）：伺服器說沒開放就跳過，不算失敗
}

type playOptions struct {
	base, name    string
	count, rounds int // bot 數、每一款轉幾局
	lineBet       int64
	limit         time.Duration // 每個 bot 玩完的期限
	legs          []leg
	drill         *botclient.Drill // nil = 訪客登入
}

// parsePlay 讀 play 的旗標。演練登入沒指定款式時每一款都玩：營運後台一款一列，少玩一款就有一列是空的。
func parsePlay(args []string) (playOptions, error) {
	var o playOptions
	fs := flag.NewFlagSet("play", flag.ContinueOnError)
	fs.StringVar(&o.base, "base", "http://127.0.0.1:8080", "服務根：伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/slots）")
	fs.IntVar(&o.count, "count", 1, "同時玩的 bot 數")
	fs.StringVar(&o.name, "name", "Bot", "日誌裡的名稱前綴")
	fs.IntVar(&o.rounds, "rounds", 0, fmt.Sprintf("每個 bot 每一款轉幾局；0 是沒指定：訪客 1 局，演練登入 %d 局", drillRounds))
	fs.Int64Var(&o.lineBet, "line-bet", 1, "線注")
	fs.DurationVar(&o.limit, "timeout", 2*time.Minute, "每個 bot 玩完的期限")
	title := fs.String("title", "", "款式 id；沒指定時訪客玩預設款式（titles.Default），演練登入每一款都玩")
	drillID := fs.String("drill-id", "", "演練編號；給了就用演練登入（演練憑證從環境變數 MR_DRILL_KEY 讀，不放命令列）")
	cohort := fs.String("cohort", "", "bot 族群（演練登入時必填）")
	if err := fs.Parse(args); err != nil {
		return o, fmt.Errorf("play: %w", err)
	}
	if o.count < 1 || o.rounds < 0 || o.limit <= 0 {
		return o, fmt.Errorf("play: --count 至少 1、--rounds 不能是負的、--timeout 要是正的期限: %w", errUsage)
	}
	if *drillID != "" || *cohort != "" {
		key := os.Getenv("MR_DRILL_KEY")
		if *drillID == "" || *cohort == "" || key == "" {
			return o, errDrill
		}
		o.drill = &botclient.Drill{Key: key, ID: *drillID, Cohort: *cohort}
	}
	if o.rounds == 0 {
		o.rounds = 1
		if o.drill != nil {
			o.rounds = drillRounds
		}
	}
	switch {
	case *title != "":
		o.legs = []leg{{title: *title}}
	case o.drill == nil:
		o.legs = []leg{{title: titles.Default}}
	default:
		var err error
		if o.legs, err = everyTitle(); err != nil {
			return o, err
		}
	}
	return o, nil
}

// everyTitle 是全部款式，照款式資料的順序（id）。
func everyTitle() ([]leg, error) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return nil, fmt.Errorf("註冊機制: %w", err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		return nil, fmt.Errorf("載入款式: %w", err)
	}
	out := make([]leg, 0, len(cat.Titles()))
	for _, t := range cat.Titles() {
		out = append(out, leg{title: t.Model.ID, optional: !t.OpenIn(engine.StageNext) || !t.OpenIn(engine.StageProd)})
	}
	return out, nil
}

func play(ctx context.Context, logger *slog.Logger, args []string) error {
	o, err := parsePlay(args)
	if err != nil {
		return err
	}
	cli := &botclient.Client{Base: o.base}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for i := range o.count {
		wg.Go(func() {
			n := fmt.Sprintf("%s-%d", o.name, i+1)
			bctx, cancel := context.WithTimeout(ctx, o.limit)
			defer cancel()
			r, err := tour(bctx, logger, cli, n, o)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", n, err))
				return
			}
			logger.InfoContext(ctx, "一局結束", "bot", n, "titles", r.Titles, "rounds", r.Rounds, "wagered", r.Wagered, "won", r.Won)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// totals 是一個 bot 玩完各款的合計。
type totals struct {
	Titles, Rounds int
	Wagered, Won   int64
}

// tour 讓一個 bot 登入一次，依序玩 o.legs 的每一款：一個 bot 在統計裡是一位玩家，也只占一條連線。
func tour(ctx context.Context, logger *slog.Logger, cli *botclient.Client, name string, o playOptions) (totals, error) {
	var sum totals
	tok, err := cli.Login(ctx, o.drill)
	if err != nil {
		return sum, err //nolint:wrapcheck // 同模組，訊息已經說明
	}
	for _, l := range o.legs {
		r, err := cli.Play(ctx, botclient.Options{Title: l.title, Rounds: o.rounds, LineBet: o.lineBet, ClientSeed: name + "-" + ids.UUID(), Token: tok})
		if l.optional && errors.Is(err, botclient.ErrTitleClosed) {
			logger.WarnContext(ctx, "這一款沒在這個環境開放，跳過", "bot", name, "title", l.title)
			continue
		}
		if err != nil {
			return sum, fmt.Errorf("%s: %w", l.title, err)
		}
		logger.InfoContext(ctx, "一款玩完", "bot", name, "title", l.title, "rounds", r.Rounds, "wagered", r.Wagered, "won", r.Won, "balance", r.Balance)
		sum.Titles, sum.Rounds, sum.Wagered, sum.Won = sum.Titles+1, sum.Rounds+r.Rounds, sum.Wagered+r.Wagered, sum.Won+r.Won
	}
	if sum.Titles == 0 {
		return sum, errNothingPlayed
	}
	return sum, nil
}
