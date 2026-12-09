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

// fakeServer 回固定的 Welcome，Spin 回 balanceAfter 指定的餘額（贏分 0、總押注照線注乘 10）。
func fakeServer(t *testing.T, balanceAfter int64) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/guest", func(w http.ResponseWriter, _ *http.Request) {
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
				write(r.Context(), &pb.ServerMessage{Payload: &pb.ServerMessage_SpinResult{SpinResult: &pb.SpinResult{Round: &pb.Round{
					RoundId: s.GetRoundId(), Commit: "c", LineBet: s.GetLineBet(), TotalBet: s.GetLineBet() * 10,
					BalanceBefore: 5000, BalanceAfter: balanceAfter,
				}}}})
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
