// Command bot 是無頭 bot 用戶端，走真實的 HTTPS 與 WebSocket（backend.md §1）。
//
//	bot play --count 3                        # 3 個 bot 同時配對，各打一局（每個 bot 的期限 --timeout，預設 2 分鐘）
//	bot loadtest --step-rooms 25 --duration 5m --out games/memory-rush/perf/results
//	bot gameday --plan plan.json --out result.json   # 演練：照計畫上桌，結束時和資料庫逐筆對帳（tools/gameday）
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/loadtest"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

var errUsage = errors.New("用法：bot play|loadtest|gameday [旗標]")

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
	case "loadtest":
		return load(ctx, logger, args[1:])
	case "gameday":
		return drill(ctx, logger, args[1:])
	}
	return errUsage
}

func play(ctx context.Context, logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("play", flag.ContinueOnError)
	base := fs.String("base", "http://127.0.0.1:8080", "服務根：伺服器網址，掛在網址前綴底下時帶前綴（例如 https://host/memory-rush）")
	count := fs.Int("count", 1, "同時配對的 bot 數")
	name := fs.String("name", "Bot", "顯示名稱前綴")
	limit := fs.Duration("timeout", 2*time.Minute, "每個 bot 打完一局的期限（部署後的演練 deploy/smoke/drill.sh 會帶）")
	drillID := fs.String("drill-id", "", "演練編號；給了就用演練憑證登入（環境變數 MR_DRILL_KEY），統計算成這個演練的 bot、只和同一個演練同房")
	cohort := fs.String("cohort", "", "bot 族群（和 --drill-id 一起給）")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("play: %w", err)
	}
	if *limit <= 0 {
		return fmt.Errorf("play: --timeout 要是正的期限: %w", errUsage)
	}
	cli := &botclient.Client{Base: *base}
	login, err := loginFunc(cli, *drillID, *cohort, os.Getenv("MR_DRILL_KEY"))
	if err != nil {
		return fmt.Errorf("play: %w", err)
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for i := range *count {
		wg.Go(func() {
			n := fmt.Sprintf("%s-%d", *name, i+1)
			bctx, cancel := context.WithTimeout(ctx, *limit)
			defer cancel()
			st, err := playOne(bctx, cli, login, n, uint64(i+1))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", n, err))
				return
			}
			for _, r := range st.Result.GetResults() {
				if r.GetSeat() == uint32(st.Seat) {
					logger.InfoContext(ctx, "一局結束", "bot", n, "seat", st.Seat, "rank", r.GetRank(), "score", r.GetScore(),
						"fired", st.Fired, "accepted", st.Accepted, "match_id", st.Result.GetMatchId())
				}
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// errDrillFlags：--drill-id、--cohort 要一起給，而且要有 MR_DRILL_KEY。
var errDrillFlags = errors.New("--drill-id 與 --cohort 要一起給，演練憑證放在環境變數 MR_DRILL_KEY")

// loginFunc 選登入方式：沒給演練就是訪客（真人），給了就用演練憑證（憑證不放在命令列，免得出現在行程清單）。
func loginFunc(cli *botclient.Client, drillID, cohort, key string) (func(context.Context, string) (*pb.GuestLoginResponse, error), error) {
	switch {
	case drillID == "" && cohort == "":
		return cli.Login, nil
	case drillID == "" || cohort == "" || key == "":
		return nil, errDrillFlags
	}
	return func(ctx context.Context, name string) (*pb.GuestLoginResponse, error) {
		return cli.DrillLogin(ctx, name, drillID, cohort, key)
	}, nil
}

func playOne(ctx context.Context, cli *botclient.Client, loginAs func(context.Context, string) (*pb.GuestLoginResponse, error), name string, seed uint64) (*botclient.Stats, error) {
	login, err := loginAs(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	join, err := cli.Join(ctx, login.GetAccessToken())
	if err != nil {
		return nil, fmt.Errorf("join: %w", err)
	}
	return cli.Play(ctx, join, botclient.Options{Bot: botai.Default, Seed: seed}) //nolint:wrapcheck // 同模組
}

func load(ctx context.Context, logger *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("loadtest", flag.ContinueOnError)
	cfg := loadtest.Config{Logger: logger, Command: "bot loadtest " + strings.Join(args, " ")}
	fs.StringVar(&cfg.Base, "base", "http://127.0.0.1:8080", "服務根：伺服器公開埠，掛在網址前綴底下時帶前綴")
	fs.StringVar(&cfg.Admin, "admin", "http://127.0.0.1:9090", "管理埠")
	fs.IntVar(&cfg.StepRooms, "step-rooms", 25, "每一階加幾房")
	fs.DurationVar(&cfg.StepEvery, "step-every", 100*time.Second, "每一階的長度")
	fs.DurationVar(&cfg.Warmup, "warmup", 15*time.Second, "每一階開始量之前的暖身")
	fs.DurationVar(&cfg.Duration, "duration", 5*time.Minute, "總長上限")
	fs.DurationVar(&cfg.MaxTickP99, "max-tick-p99", 10*time.Millisecond, "tick p99 超過就停")
	fs.StringVar(&cfg.Commit, "commit", "", "受測的 commit")
	out := fs.String("out", "games/memory-rush/perf/results", "結果檔目錄")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("loadtest: %w", err)
	}
	res, err := loadtest.Run(ctx, cfg)
	if err != nil {
		return fmt.Errorf("loadtest: %w", err)
	}
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	if err := os.MkdirAll(*out, 0o750); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	commit := cfg.Commit
	if commit == "" {
		commit = "unknown"
	}
	path := filepath.Join(*out, fmt.Sprintf("%s-%s.json", time.Now().Format("2006-01-02T1504"), commit)) //nolint:forbidigo // 結果檔名
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	logger.InfoContext(ctx, "結果已寫入", "path", path, "max_rooms_ok", res.MaxRoomsOK, "stop", res.StopReason)
	return nil
}
