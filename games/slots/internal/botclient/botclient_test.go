package botclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// fakeServer 回固定的 Welcome，Spin 回 balanceAfter 指定的餘額（贏分 0、總押注照線注乘 10）；edit 可以再改回的局。
func fakeServer(t *testing.T, balanceAfter int64, edit ...func(*pb.Round)) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", func(w http.ResponseWriter, _ *http.Request) {
		b, err := proto.Marshal(&pb.GuestLoginResponse{AccessToken: "tok"})
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	})
	// 演練登入：憑證是 drill-key、演練 d1、族群 a 才給；其他一律和不存在的路徑一樣（404）。
	mux.HandleFunc("POST /v1/auth/drill", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Header.Get("Authorization") != "Bearer drill-key" || q.Get("drill_id") != "d1" || q.Get("bot_cohort") != "a" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		b, err := proto.Marshal(&pb.GuestLoginResponse{AccessToken: "tok"})
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /v1/ws", func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		write := func(ctx context.Context, m *pb.ServerMessage) {
			b, err := proto.Marshal(m)
			if err == nil {
				err = ws.Write(ctx, websocket.MessageBinary, b)
			}
			if err != nil {
				t.Error(err)
			}
		}
		for {
			_, b, err := ws.Read(r.Context())
			if err != nil {
				return
			}
			var m pb.ClientMessage
			if err := proto.Unmarshal(b, &m); err != nil {
				t.Error(err)
				return
			}
			switch {
			case m.GetHello() != nil:
				write(r.Context(), &pb.ServerMessage{Payload: &pb.ServerMessage_Welcome{Welcome: &pb.Welcome{
					Balance: 5000, LineBetOptions: []int64{1, 2, 5, 10}, BetUnits: 10,
					Seeds: &pb.SeedState{Active: &pb.ActiveSeed{Commit: "c"}},
				}}})
			case m.GetSpin() != nil:
				s := m.GetSpin()
				rd := &pb.Round{
					RoundId: s.GetRoundId(), Commit: "c", LineBet: s.GetLineBet(), TotalBet: s.GetLineBet() * 10,
					BalanceBefore: 5000, BalanceAfter: balanceAfter,
				}
				for _, e := range edit {
					e(rd)
				}
				write(r.Context(), &pb.ServerMessage{Payload: &pb.ServerMessage_SpinResult{SpinResult: &pb.SpinResult{Round: rd}}})
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// bot 的用處是對帳：伺服器回的餘額和自己記的不同就要失敗。對照組是餘額正確時會過，確定失敗是因為帳。
func TestPlayChecksTheLedger(t *testing.T) {
	t.Parallel()
	o := Options{Title: "t", Rounds: 1, LineBet: 1, ClientSeed: "x"}
	if r, err := (&Client{Base: fakeServer(t, 4990)}).Play(t.Context(), o); err != nil || r.Balance != 4990 {
		t.Fatalf("對照組：%+v, %v", r, err)
	}
	if _, err := (&Client{Base: fakeServer(t, 4991)}).Play(t.Context(), o); !errors.Is(err, ErrLedger) {
		t.Fatalf("多給 1 點要報對帳錯誤，得到 %v", err)
	}
}

func TestLoginFailure(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "slow down")
	}))
	t.Cleanup(srv.Close)
	if _, err := (&Client{Base: srv.URL}).Play(t.Context(), Options{Title: "t", Rounds: 1, LineBet: 1}); !errors.Is(err, ErrLogin) {
		t.Fatalf("要報登入失敗，得到 %v", err)
	}
}

// 免費遊戲的贏分在每一轉裡（game-rules §9.1）：總贏分是基本局加全部子局，bot 對帳要算進去。
func TestPlayCountsFreeSpins(t *testing.T) {
	t.Parallel()
	free := func(total int64) func(*pb.Round) {
		return func(r *pb.Round) {
			r.Wins = []*pb.Win{{Symbol: "CART", Count: 3, Amount: 5}}
			r.FreeSpins = []*pb.FreeSpin{
				{Index: 1},
				{Index: 2, Wins: []*pb.Win{{Symbol: "RUBY", Count: 3, Amount: 30}}},
			}
			r.TotalWin = total
		}
	}
	o := Options{Title: "t", Rounds: 1, LineBet: 1, ClientSeed: "x"}
	r, err := (&Client{Base: fakeServer(t, 5025, free(35))}).Play(t.Context(), o)
	if err != nil || r.Balance != 5025 || r.Won != 35 {
		t.Fatalf("基本局 5 加免費遊戲 30：%+v, %v", r, err)
	}
	if _, err := (&Client{Base: fakeServer(t, 4995, free(5))}).Play(t.Context(), o); !errors.Is(err, ErrLedger) {
		t.Fatalf("總贏分漏了免費遊戲要報對帳錯誤，得到 %v", err)
	}
}

// 收集條滿格的付出含在總贏分裡（game-rules §9.4、settle.Round.MeterPaid）：滿格那一局可能沒有任何一筆判獎贏分，
// 總贏分全是付出。bot 對帳要算進去，否則每一次滿格都誤報對帳錯誤（L-1608：預備站演練第五款第 19 局）。
func TestPlayCountsMeterPaid(t *testing.T) {
	t.Parallel()
	meter := func(wins, free, paid, total int64) func(*pb.Round) {
		return func(r *pb.Round) {
			r.Wins, r.FreeSpins = nil, nil
			if wins > 0 {
				r.Wins = []*pb.Win{{Symbol: "BEE", Count: 3, Amount: wins}}
			}
			if free > 0 {
				r.FreeSpins = []*pb.FreeSpin{{Index: 1, Wins: []*pb.Win{{Symbol: "BEE", Count: 3, Amount: free}}}}
			}
			r.MeterPaid, r.TotalWin = paid, total
		}
	}
	o := Options{Title: "t", Rounds: 1, LineBet: 1, ClientSeed: "x"}
	for _, c := range []struct {
		name                    string
		wins, free, paid, total int64
	}{
		{"只有付出（判獎沒有贏分）", 0, 0, 152, 152},
		{"判獎、子局與付出都有", 8, 30, 152, 190},
	} {
		after := 5000 - 10 + c.total
		r, err := (&Client{Base: fakeServer(t, after, meter(c.wins, c.free, c.paid, c.total))}).Play(t.Context(), o)
		if err != nil || r.Balance != after || r.Won != c.total {
			t.Fatalf("%s：%+v, %v", c.name, r, err)
		}
	}
	// 對照組：伺服器的總贏分漏了付出（餘額也照漏的算），bot 自己加的含付出，要報對帳錯誤。
	if _, err := (&Client{Base: fakeServer(t, 4998, meter(8, 0, 152, 8))}).Play(t.Context(), o); !errors.Is(err, ErrLedger) {
		t.Fatalf("總贏分漏了收集條的付出要報對帳錯誤，得到 %v", err)
	}
}

// 演練登入（驗收 S8）：帶演練憑證、演練編號與族群；押注合計和自己轉的局數對得上。憑證錯就是登入失敗。
func TestPlayWithDrillLogin(t *testing.T) {
	t.Parallel()
	base := fakeServer(t, 4990)
	o := Options{Title: "t", Rounds: 1, LineBet: 1, ClientSeed: "x", Drill: &Drill{Key: "drill-key", ID: "d1", Cohort: "a"}}
	r, err := (&Client{Base: base}).Play(t.Context(), o)
	if err != nil || r.Wagered != 10 || r.Rounds != 1 {
		t.Fatalf("演練登入：%+v, %v", r, err)
	}
	o.Drill = &Drill{Key: "wrong", ID: "d1", Cohort: "a"}
	if _, err := (&Client{Base: base}).Play(t.Context(), o); !errors.Is(err, ErrLogin) {
		t.Fatalf("演練憑證錯要報登入失敗，得到 %v", err)
	}
	// 演練憑證不走明文送到別台機器：不是本機就要 https，送出任何請求之前就拒絕。
	sent := false
	never := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { sent = true; return nil, errors.New("不該送出") })}
	for _, b := range []string{"http://example.com/slots", "http://10.0.0.5:8080", "ftp://example.com"} {
		if _, err := (&Client{Base: b, HTTP: never}).Play(t.Context(), o); !errors.Is(err, ErrOption) || sent {
			t.Fatalf("%s 帶演練憑證要在送出前拒絕，得 %v（送出了：%v）", b, err, sent)
		}
	}
	for _, b := range []string{"http://127.0.0.1:1", "http://localhost:1", "http://[::1]:1", "https://example.com/slots"} {
		if _, err := (&Client{Base: b, HTTP: never}).Play(t.Context(), o); errors.Is(err, ErrOption) {
			t.Fatalf("%s 可以帶演練憑證，得 %v", b, err)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
