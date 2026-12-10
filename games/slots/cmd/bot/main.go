// Command bot 是老虎機的無頭 bot，走真實的 HTTPS 與 WebSocket；每個 bot 用自己記的帳核對伺服器回的餘額。
//
//	bot play --base https://host/slots --count 3 --name L6   # 部署後檢查（deploy/smoke/l6.sh）：3 個 bot 各轉一局
//	bot play --rounds 50 --line-bet 10                       # 本機：一個 bot 轉 50 局
//	MR_DRILL_KEY=… bot play --drill-id d1 --cohort a --count 5   # 演練登入：統計依演練與族群分得出這些 bot
//	bot gameday --plan plan.json --server-log server.log --out result.json   # 演練（tools/gameday）
//
// 每個 bot 打完印一行「一局結束」；有任何一個失敗，結束碼是 1。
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

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

var (
	errUsage   = errors.New("用法：bot play [旗標]，或 bot gameday --plan 計畫檔 --out 結果檔")
	errNoTitle = errors.New("內建的款式資料沒有任何款式")
	errDrill   = errors.New("--drill-id 與 --cohort 要一起給，演練憑證放在環境變數 MR_DRILL_KEY")
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger, os.Args[1:]); err != nil {
		logger.ErrorContext(context.Background(), "bot 結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

func run(logger *slog.Logger, args []string) error {
	if len(args) > 0 && args[0] == "gameday" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return drill(ctx, logger, args[1:])
	}
	if len(args) == 0 || args[0] != "play" {
		return errUsage
	}
	fs := flag.NewFlagSet("play", flag.ContinueOnError)
	base := fs.String("base", "http://127.0.0.1:8080", "服務根：伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/slots）")
	count := fs.Int("count", 1, "同時玩的 bot 數")
	name := fs.String("name", "Bot", "日誌裡的名稱前綴")
	rounds := fs.Int("rounds", 1, "每個 bot 轉幾局")
	lineBet := fs.Int64("line-bet", 1, "線注")
	title := fs.String("title", "", "款式 id；空字串用內建款式資料的第一款")
	drillID := fs.String("drill-id", "", "演練編號；給了就用演練登入（演練憑證從環境變數 MR_DRILL_KEY 讀，不放命令列）")
	cohort := fs.String("cohort", "", "bot 族群（演練登入時必填）")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("play: %w", err)
	}
	var login *botclient.Drill
	if *drillID != "" || *cohort != "" {
		key := os.Getenv("MR_DRILL_KEY")
		if *drillID == "" || *cohort == "" || key == "" {
			return errDrill
		}
		login = &botclient.Drill{Key: key, ID: *drillID, Cohort: *cohort}
	}
	if *title == "" {
		id, err := firstTitle()
		if err != nil {
			return err
		}
		*title = id
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cli := &botclient.Client{Base: *base}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for i := range *count {
		wg.Go(func() {
			n := fmt.Sprintf("%s-%d", *name, i+1)
			r, err := cli.Play(ctx, botclient.Options{Title: *title, Rounds: *rounds, LineBet: *lineBet, ClientSeed: n + "-" + ids.UUID(), Drill: login})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", n, err))
				return
			}
			logger.InfoContext(ctx, "一局結束", "bot", n, "rounds", r.Rounds, "wagered", r.Wagered, "won", r.Won, "balance", r.Balance)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// firstTitle 從內建的款式資料取第一款的 id：款式名稱只來自資料，程式裡不寫死。
func firstTitle() (string, error) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return "", fmt.Errorf("註冊機制: %w", err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		return "", fmt.Errorf("載入款式: %w", err)
	}
	ts := cat.Titles()
	if len(ts) == 0 {
		return "", errNoTitle
	}
	return ts[0].Model.ID, nil
}
