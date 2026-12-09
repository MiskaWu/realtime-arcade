// Command bot 是百家樂的無頭 bot：訪客登入、押一注、等到結算，走真實的 HTTPS 與 WebSocket。
//
//	bot play --base https://host/baccarat --count 3 --name L6   # 3 個 bot 同時上桌，各打完一局
//	bot gameday --plan plan.json --server-log server.log --out result.json   # 演練（tools/gameday）
//
// 每個 bot 打完印一行「一局結束」（L6 冒煙以此計數）；押注的那一局作廢也算失敗。任何一個失敗，結束碼就不是 0。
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

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

var errUsage = errors.New("用法：bot play [--base 網址] [--count 數量] [--name 名稱前綴]，或 bot gameday --plan 計畫檔 --out 結果檔")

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

func play(ctx context.Context, logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("play", flag.ContinueOnError)
	base := fs.String("base", "http://127.0.0.1:8080", "服務根：伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/baccarat）")
	count := fs.Int("count", 1, "同時上桌的 bot 數")
	name := fs.String("name", "Bot", "顯示名稱前綴")
	amount := fs.Uint("amount", rules.Unit, "每注積分：押注單位的正整數倍，不超過閒、莊的上限")
	limit := fs.Duration("timeout", 2*time.Minute, "每個 bot 打完一局的期限")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("play: %w", err)
	}
	maxStake := uint(min(rules.Limit(rules.AreaPlayer), rules.Limit(rules.AreaBanker)))
	if *count < 1 || *amount == 0 || *amount%rules.Unit != 0 || *amount > maxStake {
		return fmt.Errorf("play: --count 至少 1；--amount 要是 %d 的倍數、不超過 %d: %w", rules.Unit, maxStake, errUsage)
	}
	cli := &botclient.Client{Base: *base}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for i := range *count {
		wg.Go(func() {
			n := fmt.Sprintf("%s-%d", *name, i+1)
			area := pb.Area_AREA_BANKER
			if i%2 == 1 {
				area = pb.Area_AREA_PLAYER
			}
			bctx, cancel := context.WithTimeout(ctx, *limit)
			defer cancel()
			res, err := cli.PlayOne(bctx, n, area, uint32(*amount))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", n, err))
				return
			}
			logger.InfoContext(ctx, "一局結束", "bot", n, "round_id", res.RoundID, "area", res.Area, "amount", res.Amount,
				"winner", res.Winner, "before", res.Before, "after", res.After)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}
