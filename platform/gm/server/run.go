// Package server 是 GM 後台的伺服器：讀設定、組 GM 服務、掛頁面、開監聽。部署包每個服務編自己的 platform/<id>/cmd/server，
// GM 有兩個服務（ADR-0007 第 4 題乙，驗收 b-gm-demo-service）：gm（platform/gm/cmd/server）與只跑示範的 gm-demo（platform/gm-demo/cmd/server），
// 兩個 main 都只呼叫這裡的 Run，各帶自己的跑法（Copy）。每一份都是同一個 GM 服務（platform/gm/internal/app）：
// API 在 /v1/，頁面（示範身分入口或帶到示範那一份的按鈕、帳號＋金鑰登入、工作台；主控台腳本 static/console.js）掛在同一個埠。
// MR_GM_MODE 決定這一份收哪一種身分（沒設是只正式），MR_STAGE（和營運後台同一個變數）決定收不收真的東西（ADR-0005 決策 5）：
//
//   - 預備環境（next；本機開發也用它）：收部署注入的正式帳號；設定了遊戲的 GM 監聽就經 svclink 接它的真帳。
//   - 正式環境（沒設，或 prod）：還不收正式帳號、不接遊戲（ADR-0007 C2 才拿掉）；給了就起不來。
//
// 網址前綴照模式（api.Mode.Base）：示範那一份 /gm-demo/，其餘 /gm/；edge 剝掉前綴再轉進來。健康檢查是根路徑的 /readyz、/healthz。
// 設定一律從 MR_ 前綴的環境變數讀（internal/app.Load），任何一項不合規定就起不來。
//
//	MR_ADDR=127.0.0.1:18091 go run ./platform/gm/cmd/server
//	然後開 http://127.0.0.1:18091/gm/ ；API 是 http://127.0.0.1:18091/v1/info
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// Copy 是一個進入點跑哪一份 GM（ADR-0007 第 4 題乙）：部署包每個服務編自己的進入點，進入點選一份。
type Copy struct {
	demoOnly bool
}

// GM 是服務 gm 的跑法：模式照 MR_GM_MODE，沒設是只正式。
func GM() Copy { return Copy{} }

// Demo 是服務 gm-demo 的跑法：只跑示範。MR_GM_MODE 只能沒設或寫 demo，寫別的就起不來：
// 示範那一份不收正式帳號與鑰匙，進入點把它釘死，不靠部署單元記得寫對。
func Demo() Copy { return Copy{demoOnly: true} }

// errNotDemo 是示範的進入點被設成別的模式。
var errNotDemo = errors.New("示範的進入點只跑 demo")

// env 是這一份讀設定用的 lookup：示範的進入點把 MR_GM_MODE 換成 demo（設了別的值就報錯），其他照原樣。
func (c Copy) env(lookup func(string) (string, bool)) (func(string) (string, bool), error) {
	if !c.demoOnly {
		return lookup, nil
	}
	if v, ok := lookup("MR_GM_MODE"); ok && v != "" && v != string(api.ModeDemo) {
		return nil, fmt.Errorf("MR_GM_MODE=%q：%w", v, errNotDemo)
	}
	return func(k string) (string, bool) {
		if k == "MR_GM_MODE" {
			return string(api.ModeDemo), true
		}
		return lookup(k)
	}, nil
}

// Run 照 c 的跑法讀環境變數（lookup）起 GM 服務，直到收到停止訊號；設定不合規定或監聽不了就回錯誤，結束碼由進入點決定。
func Run(c Copy, logger *slog.Logger, lookup func(string) (string, bool)) error {
	return run(c, logger, lookup)
}

// realClock 是唯一的真實時鐘。
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() } //nolint:forbidigo // 唯一的真實時鐘

// service 是組好的 GM 服務；handler 是它的公開埠（API 加頁面）。
type service struct {
	cfg     app.Config
	handler http.Handler
	app     *app.App
}

func run(c Copy, logger *slog.Logger, lookup func(string) (string, bool)) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := newService(ctx, logger, c, lookup)
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	pub, err := lc.Listen(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("監聽 %s：%w", s.cfg.Addr, err)
	}
	adm, err := lc.Listen(ctx, "tcp", s.cfg.AdminAddr)
	if err != nil {
		return errors.Join(fmt.Errorf("監聽 %s：%w", s.cfg.AdminAddr, err), pub.Close())
	}
	if err := s.app.Serve(ctx, pub, adm); err != nil {
		return fmt.Errorf("GM 服務：%w", err)
	}
	return nil
}

// newService 照 c 的跑法讀設定並組起 GM 服務，頁面掛在同一個埠。
func newService(ctx context.Context, logger *slog.Logger, c Copy, lookup func(string) (string, bool)) (service, error) {
	lookup, err := c.env(lookup)
	if err != nil {
		return service{}, fmt.Errorf("設定：%w", err)
	}
	cfg, err := app.Load(lookup)
	if err != nil {
		return service{}, fmt.Errorf("設定：%w", err)
	}
	p, err := renderPage(cfg.Env, cfg.Mode)
	if err != nil {
		return service{}, fmt.Errorf("頁面：%w", err)
	}
	// 頁面的 <前綴>readyz 跟著服務的排空狀態走：a 在開始服務之前就指定好了，請求進來時一定不是 nil。
	var a *app.App
	a, err = app.New(ctx, cfg, logger, realClock{}, newHandler(p, func() bool { return a.Draining() }))
	if err != nil {
		return service{}, fmt.Errorf("組 GM 服務：%w", err)
	}
	return service{cfg: cfg, handler: a.Handler(), app: a}, nil
}
