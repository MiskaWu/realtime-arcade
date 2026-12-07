package loadtest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// 2026-12-05：伺服器每 IP 每分鐘只放 10 次訪客登入，壓測一次開 100 個 bot，
// 九成在暖身期內登入失敗、默默退出；錯誤只從暖身之後開始數，結果檔寫「0 錯誤、5 房合格」。
// 這兩個測試釘住：登入失敗一定算錯誤；房間沒開到目標、或根本沒有 tick 樣本，都不算合格。

func TestRunCountsLoginFailures(t *testing.T) {
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer public.Close()
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "mr_rooms_active 0\nmr_ws_connections 0\n")
	}))
	defer admin.Close()

	res, err := Run(context.Background(), Config{
		Base: public.URL, Admin: admin.URL, StepRooms: 1,
		Warmup: 50 * time.Millisecond, StepEvery: 150 * time.Millisecond, Duration: 3 * time.Second,
		Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.StopReason != "errors" {
		t.Errorf("StopReason = %q，要 errors（登入全數被拒）", res.StopReason)
	}
	if len(res.Steps) == 0 || res.Steps[0].SessionErrors < 4 {
		t.Errorf("第一階的錯誤數要算到 4 個登入失敗：%+v", res.Steps)
	}
	if res.MaxRoomsOK != 0 {
		t.Errorf("MaxRoomsOK = %v，登入全失敗不能有合格階", res.MaxRoomsOK)
	}
	var logins int64
	for k, v := range res.ErrorKinds {
		if strings.HasPrefix(k, "login: ") {
			logins += v
		}
	}
	if logins < 4 {
		t.Errorf("結果檔的錯誤分類要記下登入失敗：%v", res.ErrorKinds)
	}
}

func TestJudge(t *testing.T) {
	good := Step{TargetRooms: 25, RoomsActive: 25, TickP99Ms: 0.5, TickSamples: 1000}
	tests := []struct {
		name   string
		mutate func(*Step)
		reason string
	}{
		{"合格", func(*Step) {}, ""},
		{"略少於目標（局與局之間）仍合格", func(s *Step) { s.RoomsActive = 21 }, ""},
		{"房間沒開到目標", func(s *Step) { s.RoomsActive = 5 }, "target_not_reached"},
		{"沒有 tick 樣本", func(s *Step) { s.TickSamples = 0; s.TickP99Ms = -1 }, "no_samples"},
		{"tick p99 超標", func(s *Step) { s.TickP99Ms = 12 }, "tick_p99"},
		{"有錯誤", func(s *Step) { s.SessionErrors = 1 }, "errors"},
		{"錯誤優先於其他原因", func(s *Step) { s.SessionErrors = 1; s.RoomsActive = 0 }, "errors"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := good
			tt.mutate(&st)
			if got := judge(st, 10*time.Millisecond); got != tt.reason {
				t.Errorf("judge = %q，要 %q", got, tt.reason)
			}
		})
	}
}

// 登入遇到錯誤時照 protocol.md §6 處理，重試次數記下來：伺服器內部錯誤（500）只重試一次；伺服器忙（503）照 Retry-After
// 等完再試，最多試 maxLoginAttempts 次；限流（429）不重試、照樣算錯誤——同一個來源打到上限代表壓測設定錯了（L-006）。
// 2026-12-05 L5：開發機的資料庫在定期檢查點卡了近 3 秒，同一刻湧入的 400 次訪客登入全部逾時，壓測在第二階就停下，
// 量不到容量（lessons L-015）。同日審查：第一版對 500 重試三次、不看 Retry-After，和協定寫的不同。
func TestLoginRetriesServerErrors(t *testing.T) {
	ok, err := proto.Marshal(&pb.GuestLoginResponse{AccessToken: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	server := func(failFirst, status int, retryAfter string) (*httptest.Server, *atomic.Int64) {
		var n atomic.Int64
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if n.Add(1) <= int64(failFirst) {
				if retryAfter != "" {
					w.Header().Set("Retry-After", retryAfter)
				}
				w.WriteHeader(status)
				return
			}
			w.Header().Set("Content-Type", "application/x-protobuf")
			_, _ = w.Write(ok)
		}))
		t.Cleanup(s.Close)
		return s, &n
	}
	tests := []struct {
		name               string
		failFirst, status  int
		retryAfter         string
		wantOK             bool
		wantCalls, retried int64
		minWait            time.Duration
	}{
		{"一次 500 後成功：重試一次", 1, http.StatusInternalServerError, "", true, 2, 1, 0},
		{"兩次 500：只重試一次，之後算失敗", 2, http.StatusInternalServerError, "", false, 2, 1, 0},
		{"一直 503：試滿上限後算失敗", 99, http.StatusServiceUnavailable, "", false, maxLoginAttempts, maxLoginAttempts - 1, 0},
		{"503 帶 Retry-After：照標頭等", 1, http.StatusServiceUnavailable, "1", true, 2, 1, time.Second},
		{"限流 429 不重試", 99, http.StatusTooManyRequests, "60", false, 1, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, calls := server(tt.failFirst, tt.status, tt.retryAfter)
			var cnt counters
			start := time.Now()
			resp, err := login(t.Context(), &botclient.Client{Base: s.URL}, "bot", time.Millisecond, &cnt)
			if (err == nil) != tt.wantOK || (tt.wantOK && resp.GetAccessToken() != "tok") {
				t.Fatalf("login = %v, %v；要成功 = %v", resp, err, tt.wantOK)
			}
			if calls.Load() != tt.wantCalls {
				t.Errorf("請求 %d 次，要 %d 次", calls.Load(), tt.wantCalls)
			}
			if cnt.loginRetries.Load() != tt.retried {
				t.Errorf("重試計數 %d，要 %d", cnt.loginRetries.Load(), tt.retried)
			}
			if waited := time.Since(start); waited < tt.minWait {
				t.Errorf("應照 Retry-After 至少等 %v，實際 %v", tt.minWait, waited)
			}
		})
	}
}

// 錯誤分類以訊息歸類；訊息裡的連線位址（含每條連線不同的來源埠）要拿掉，同一種錯誤才會歸成同一類。
// 2026-12-05 L5：750 房那一階的「connection reset by peer」因為來源埠不同，拆成 5 類各 1 筆。
func TestErrorKindsIgnoreAddresses(t *testing.T) {
	var c counters
	c.fail("play", errors.New("ws read: read tcp 127.0.0.1:36823->127.0.0.1:38080: read: connection reset by peer"))
	c.fail("play", errors.New("ws read: read tcp 127.0.0.1:37307->127.0.0.1:38080: read: connection reset by peer"))
	c.fail("play", errors.New("ws read: read tcp [::1]:41000->[::1]:38080: read: connection reset by peer"))
	kinds := c.errorKinds()
	if len(kinds) != 1 {
		t.Fatalf("同一種錯誤應歸成 1 類，實際 %d 類：%v", len(kinds), kinds)
	}
	for k, n := range kinds {
		if n != 3 || strings.Contains(k, "36823") {
			t.Errorf("分類 %q 計 %d 筆，應為 3 筆且不含來源埠", k, n)
		}
	}
}
