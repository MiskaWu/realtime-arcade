//go:build integration

package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// errRefused 是連到已關掉的 memListener：和真的埠關了一樣連不上。
var errRefused = errors.New("memListener 已關閉：連線被拒")

// memListener 是記憶體裡的 listener：Dial 用 net.Pipe 接到 Accept，synctest bubble 裡可以用（真的網路不行）。
type memListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newMemListener() *memListener {
	return &memListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *memListener) Addr() net.Addr { return memAddr{} }

// Dial 接上一條連線；listener 關了就連不上。
func (l *memListener) Dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		return nil, errRefused
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// get 帶 GM 權杖打一次 path，回傳狀態碼；連不上回 err。每次一條新連線，不留閒置連線在 bubble 裡。
func (l *memListener) get(t *testing.T, path string) (int, error) {
	t.Helper()
	tr := &http.Transport{DialContext: l.Dial, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://baccarat.test"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+gmKey)
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return 0, err //nolint:wrapcheck // 測試只看連不連得上
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

type memAddr struct{}

func (memAddr) Network() string { return "mem" }
func (memAddr) String() string  { return "mem" }

// ports 是 Serve 用的三個 listener。
type ports struct{ public, admin, gm *memListener }

// newServedRig 照正式的進入點起伺服器：Serve 在三個記憶體 listener 上服務，r.stop 是送出停機訊號並等 Serve 返回。
// 玩家照舊經記憶體網路連公開處理器；Serve 返回時 returned 會關掉，測試可以檢查它返回了沒。
func newServedRig(t *testing.T) (r *rig, p ports, returned <-chan struct{}) {
	t.Helper()
	a := newApp(t)
	p = ports{public: newMemListener(), admin: newMemListener(), gm: newMemListener()}
	ctx, sigterm := context.WithCancel(t.Context())
	done := make(chan struct{})
	var serveErr error
	go func() {
		serveErr = a.Serve(ctx, Listeners{Public: p.public, Admin: p.admin, GM: p.gm})
		close(done)
	}()
	r = newRigFor(t, a, nil)
	r.stop = func() error {
		sigterm()
		<-done
		return serveErr
	}
	return r, p, done
}

// 收到停機訊號，GM 埠最先關：換版時新舊位子共用同一個名稱，舊位子關了 GM 才會改打新位子；不先關，排空那段期間的
// 調整會進舊位子的帳，然後跟著程序消失。牌局照常排空（protocol.md §8、table.md §10）。
// 三個埠都經真的 Serve：一併確認 GM 路徑只在 GM 埠，GM 埠上沒有 /metrics 與 /debug/pprof。
func TestGMPortClosesBeforeDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, p, returned := newServedRig(t)
		const balance = "/internal/gm/v1/balance?player=a"
		for _, c := range []struct {
			port string
			l    *memListener
			path string
			want int
		}{
			{"GM 埠", p.gm, balance, http.StatusOK},
			{"GM 埠", p.gm, "/metrics", http.StatusNotFound},
			{"GM 埠", p.gm, "/debug/pprof/", http.StatusNotFound},
			{"管理埠", p.admin, balance, http.StatusNotFound},
			{"管理埠", p.admin, "/metrics", http.StatusOK},
			{"公開埠", p.public, balance, http.StatusNotFound},
		} {
			if got, err := c.l.get(t, c.path); err != nil || got != c.want {
				t.Errorf("%s %s：得到 %d %v，應為 %d", c.port, c.path, got, err, c.want)
			}
		}

		c := r.dial(r.login("A"))
		opened := wait(c, (*pb.ServerMessage).GetRoundOpened)
		c.bet(opened.GetRoundId(), pb.Area_AREA_PLAYER, 100)
		wait(c, (*pb.ServerMessage).GetBetAccepted)

		stopped := make(chan error, 1)
		go func() { stopped <- r.stop() }() // 停機訊號
		synctest.Wait()
		if _, err := p.gm.get(t, balance); !errors.Is(err, errRefused) {
			t.Fatalf("收到停機訊號後 GM 埠應已關掉、連不上：%v", err)
		}
		select {
		case <-returned:
			t.Fatal("這局還沒打完 Serve 就返回了：GM 埠應在排空期間就已關掉，牌局照常排空")
		default:
		}

		mine := wait(c, (*pb.ServerMessage).GetMyResult)
		if mine.GetRoundId() != opened.GetRoundId() {
			t.Fatalf("排空應把押了注的那局打完：結果是 %s，押的是 %s", mine.GetRoundId(), opened.GetRoundId())
		}
		if s := c.closed(); s != websocket.StatusGoingAway {
			t.Fatalf("排空完應以 1001 關線：%d", s)
		}
		r.down = true // 已經送過停機訊號，Cleanup 不再送
		if err := <-stopped; err != nil {
			t.Fatalf("關機：%v", err)
		}
	})
}
