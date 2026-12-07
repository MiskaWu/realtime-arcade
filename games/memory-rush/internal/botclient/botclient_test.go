package botclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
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
