package botclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// 2026-12-05 L5：伺服器送完最後一幀與 RoundResult 就以 1000 關線。bot 還在處理最後一幀、
// 照常送開火或心跳時，讀取端已經收到關線，寫入碰到已關的連線；壓測把約 8% 的正常局記成錯誤。
// 拿到結算、對方以 1000 關線的一局就是正常結束，中途寫入失敗不能改變這個結果（lessons L-007）。
func TestPlayOnWriteAfterServerClose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		for _, m := range []*pb.ServerMessage{
			{Payload: &pb.ServerMessage_Frame{Frame: &pb.Frame{Tick: 1800}}},
			{Payload: &pb.ServerMessage_RoundResult{RoundResult: &pb.RoundResult{}}},
		} {
			b, err := proto.Marshal(m)
			if err != nil {
				t.Error(err)
				return
			}
			if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
				return
			}
		}
		_ = ws.Close(websocket.StatusNormalClosure, "")
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	// 心跳每 1 ms 一次；處理最後一幀時停 30 ms，讓讀取端先收到結算與關線。
	// 之後 select 在「心跳」與「結算」之間隨機挑，舊行為約一半機率回錯誤；跑 20 次，全部都要是正常結束。
	for i := range 20 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ws, _, err := websocket.Dial(ctx, url, nil) //nolint:bodyclose // 由 websocket 套件管理
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		st, err := PlayOn(ctx, ws, 0, Options{
			PingEvery: time.Millisecond,
			OnMessage: func(m *pb.ServerMessage, _ *Mirror) {
				if m.GetFrame() != nil {
					time.Sleep(30 * time.Millisecond)
				}
			},
		})
		_ = ws.CloseNow()
		cancel()
		if err != nil {
			t.Fatalf("第 %d 次：拿到結算且以 1000 關線，卻回錯誤：%v", i, err)
		}
		if st.Result == nil || st.CloseStatus != websocket.StatusNormalClosure {
			t.Fatalf("第 %d 次：Result=%v CloseStatus=%d", i, st.Result, st.CloseStatus)
		}
	}
}

// 寫入失敗之後若沒有拿到結算（例如對方以錯誤碼關線），仍然要回錯誤。
func TestPlayOnWriteFailureWithoutResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		b, err := proto.Marshal(&pb.ServerMessage{Payload: &pb.ServerMessage_Frame{Frame: &pb.Frame{Tick: 10}}})
		if err != nil {
			t.Error(err)
			return
		}
		_ = ws.Write(r.Context(), websocket.MessageBinary, b)
		_ = ws.Close(websocket.StatusCode(4008), "SLOW_CONSUMER")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil) //nolint:bodyclose // 由 websocket 套件管理
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	st, err := PlayOn(ctx, ws, 0, Options{
		PingEvery: time.Millisecond,
		OnMessage: func(m *pb.ServerMessage, _ *Mirror) {
			if m.GetFrame() != nil {
				time.Sleep(30 * time.Millisecond)
			}
		},
	})
	if err == nil {
		t.Fatalf("以 4008 關線、沒有結算，應回錯誤；CloseStatus=%d", st.CloseStatus)
	}
}

// 呼叫端取消（壓測時間到）時，PlayOn 一定要回來。讀取協程若正卡在「把訊息交給主迴圈」就退出、不回報原因，
// 主迴圈會永遠等那個原因。2026-12-05 L5：時間到之後 70 個 bot 卡住，壓測程式等不到它們、結果檔沒寫出來，
// 12 分鐘的量測整個遺失（lessons L-016）。
func TestPlayOnReturnsWhenCanceledMidDelivery(t *testing.T) {
	frame, err := proto.Marshal(&pb.ServerMessage{Payload: &pb.ServerMessage_Frame{Frame: &pb.Frame{Tick: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, aerr := websocket.Accept(w, r, nil)
		if aerr != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		for range 200 { // 遠多於主迴圈的佇列容量（64），讓讀取協程卡在交付
			if ws.Write(r.Context(), websocket.MessageBinary, frame) != nil {
				return
			}
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")

	ctx, cancel := context.WithCancel(context.Background())
	ws, _, err := websocket.Dial(ctx, url, nil) //nolint:bodyclose // 由 websocket 套件管理
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	release := make(chan struct{})
	var once bool
	done := make(chan error, 1)
	go func() {
		_, err := PlayOn(ctx, ws, 0, Options{OnMessage: func(*pb.ServerMessage, *Mirror) {
			if !once { // 第一則訊息就卡住主迴圈，直到呼叫端取消之後才放行
				once = true
				<-release
			}
		}})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond) // 讓讀取協程塞滿佇列、卡在交付
	cancel()
	time.Sleep(50 * time.Millisecond) // 讓讀取協程先看到取消
	close(release)
	select {
	case err := <-done:
		if err == nil {
			t.Error("被取消、沒拿到結算，應回錯誤")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消之後 PlayOn 沒有回來")
	}
}

// 服務根（protocol.md §4「網址的基準」）：Base 可以帶網址前綴、結尾的 / 可有可無；ws_url 對它解析，再換成 ws(s)。
// 原本把 Base 和路徑直接相接，伺服器改給相對參照 v1/ws 之後會接成 http://hostv1/ws。
func TestWSURLResolvesAgainstServiceRoot(t *testing.T) {
	for _, tc := range []struct{ base, ref, want string }{
		{"http://127.0.0.1:8080", "v1/ws", "ws://127.0.0.1:8080/v1/ws"},
		{"https://host/memory-rush", "v1/ws", "wss://host/memory-rush/v1/ws"},
		{"https://host/memory-rush/", "v1/ws", "wss://host/memory-rush/v1/ws"},
		{"http://127.0.0.1:8080", "/v1/ws", "ws://127.0.0.1:8080/v1/ws"}, // 舊伺服器的值，根目錄照舊
		{"https://host/memory-rush", "wss://other.example/v1/ws", "wss://other.example/v1/ws"},
		{"https://host/memory-rush", "http://other.example:1/v1/ws", "ws://other.example:1/v1/ws"},
	} {
		got, err := (&Client{Base: tc.base}).WSURL(tc.ref)
		if err != nil || got != tc.want {
			t.Errorf("Base=%q ws_url=%q：得到 %q（%v），應為 %q", tc.base, tc.ref, got, err, tc.want)
		}
	}
	if _, err := (&Client{Base: "::不是網址"}).WSURL("v1/ws"); err == nil {
		t.Error("Base 解析失敗時應回錯誤")
	}
}

// HTTPS 請求同樣對服務根解析：Base 帶前綴、結尾有沒有 / 都打到 <前綴>/v1/…。
func TestLoginUnderPrefix(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		b, err := proto.Marshal(&pb.GuestLoginResponse{AccessToken: "t"})
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	for _, base := range []string{srv.URL + "/memory-rush", srv.URL + "/memory-rush/"} {
		if _, err := (&Client{Base: base, HTTP: srv.Client()}).Login(t.Context(), "n"); err != nil {
			t.Fatalf("Base=%q：%v", base, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/memory-rush/v1/auth/guest", "/memory-rush/v1/auth/guest"}; !slices.Equal(paths, want) {
		t.Errorf("請求路徑 %q，應為 %q", paths, want)
	}
}

// 驗收 m-drill D5：演練憑證只送 https 或本機；其他服務根連請求都不發。
func TestDrillLoginOnlyOverSafeTransport(t *testing.T) {
	for _, base := range []string{"http://example.com", "http://10.0.0.5:8080", "ftp://127.0.0.1", "http://127.0.0.1.example.com"} {
		hit := false
		cli := &Client{Base: base, HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			hit = true
			return nil, errors.New("不該送出")
		})}}
		if _, err := cli.DrillLogin(t.Context(), "b", "d1", "a", "secret"); !errors.Is(err, ErrInsecureDrill) || hit {
			t.Errorf("%s：應回 ErrInsecureDrill 且不送出，得 %v（送出 %v）", base, err, hit)
		}
	}
	for _, base := range []string{"https://example.com/memory-rush", "http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		var got *http.Request
		cli := &Client{Base: base, HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			got = r
			return nil, errors.New("停在這裡")
		})}}
		_, _ = cli.DrillLogin(t.Context(), "b", "d1", "a", "secret")
		if got == nil || got.Header.Get("Authorization") != "Bearer secret" || got.URL.Query().Get("drill_id") != "d1" || got.URL.Query().Get("bot_cohort") != "a" ||
			!strings.HasSuffix(got.URL.Path, "/v1/auth/drill") {
			t.Errorf("%s：應送出演練登入，得 %v", base, got)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
