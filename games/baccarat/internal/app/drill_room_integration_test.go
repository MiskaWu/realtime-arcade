//go:build integration

package app

import (
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// drillLogin 以演練登入（Authorization 帶演練憑證）。
func (r *rig) drillLogin(name, drillID, cohort string) *pb.GuestLoginResponse {
	r.t.Helper()
	return r.loginAt("/v1/auth/drill?drill_id="+drillID+"&bot_cohort="+cohort, "Bearer "+drillKey, name)
}

// snapshotTable 等第一則快照，回快照的桌號；連線在進桌之前就被關掉時回空字串與關線碼。
func snapshotTable(c *client) (string, websocket.StatusCode) {
	for m := range c.msgs {
		if s := m.GetTableSnapshot(); s != nil {
			return s.GetTableId(), 0
		}
	}
	return "", c.close
}

// 驗收 R1（platform/opsmetrics/SPEC.md §9「演練與真人不同房」、§11 逐款開放的條件）：演練登入的 bot 與真人同時進桌，
// 含真人桌只差一個座位就滿的情況，重複多次，永遠不在同一張桌：真人看到的桌號都是真人桌，演練 bot 看到的都是演練桌。
// 演練 bot 不占真人桌的座位（每一輪最後那位真人都坐得下）；憑證拿到另一張桌一律 4001、不入座。
func TestDrillNeverMeetsHumans(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := rigConfig()
		cfg.DrillKeys = [][]byte{[]byte(drillKey)}
		cfg.GuestPerMin = 1 << 10 // 一個來源登入上百位真人
		r := newRigWith(t, cfg, nil)
		var humans string
		seated := make([]*client, 0, table.Seats-1)
		for i := range table.Seats - 1 { // 真人桌坐到只差一個座位
			c := r.dial(r.login(fmt.Sprintf("H-%d", i)))
			id, code := snapshotTable(c)
			if humans == "" {
				humans = id
			}
			if id == "" || id != humans {
				t.Fatalf("第 %d 位真人進到桌 %q（關線碼 %d），真人桌是 %q", i+1, id, code, humans)
			}
			seated = append(seated, c)
		}
		var drills string
		for round := range 10 {
			// 一位真人與四個演練 bot 先登入、連上，再一起送 Hello：五條連線同時排隊進桌。
			logins := []*pb.GuestLoginResponse{r.login(fmt.Sprintf("X-%d", round))}
			for b := range 4 {
				logins = append(logins, r.drillLogin(fmt.Sprintf("B-%d-%d", round, b), "d1", []string{"a", "b"}[b%2]))
			}
			conns := make([]*client, len(logins))
			for i, l := range logins {
				conns[i] = r.connect(l)
			}
			for i, l := range logins {
				conns[i].send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: l.GetAccessToken()}}})
			}
			for i, c := range conns {
				id, code := snapshotTable(c)
				switch {
				case i == 0 && id != humans:
					t.Fatalf("第 %d 輪：真人桌只差一個座位時，真人進到桌 %q（關線碼 %d），真人桌是 %q", round+1, id, code, humans)
				case i > 0 && (id == "" || id == humans || drills != "" && id != drills):
					t.Fatalf("第 %d 輪：演練 bot 進到桌 %q（關線碼 %d）；真人桌 %q、演練桌 %q", round+1, id, code, humans, drills)
				case i > 0:
					drills = id
				}
			}
			for _, c := range conns { // 離桌，下一輪真人桌又只差一個座位
				_ = c.ws.Close(websocket.StatusNormalClosure, "")
				c.closed()
			}
			synctest.Wait()
		}
		// 憑證拿到另一張桌：Hello 驗完憑證之後以 4001 關線，不入座。
		bot, guest := r.drillLogin("cross-bot", "d2", "a"), r.login("cross-human")
		if bot.GetWsUrl() == guest.GetWsUrl() {
			t.Errorf("演練登入與訪客登入給了同一個 ws_url %q", bot.GetWsUrl())
		}
		if got := r.dial(&pb.GuestLoginResponse{WsUrl: guest.GetWsUrl(), AccessToken: bot.GetAccessToken()}).closed(); got != 4001 {
			t.Errorf("演練 bot 的憑證拿到真人桌要以 4001 關線，得 %d", got)
		}
		if got := r.dial(&pb.GuestLoginResponse{WsUrl: bot.GetWsUrl(), AccessToken: guest.GetAccessToken()}).closed(); got != 4001 {
			t.Errorf("真人的憑證拿到演練桌要以 4001 關線，得 %d", got)
		}
		for _, c := range seated {
			_ = c.ws.Close(websocket.StatusNormalClosure, "")
			c.closed()
		}
	})
}

// 驗收 R2：沒開演練登入（沒給演練憑證）就沒有演練桌：/v1/ws/drill 和其他不存在的 /v1/ 路徑一樣 404。
func TestNoDrillTableWithoutKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		if got := r.get(prefix + "/v1/ws/drill"); got != http.StatusNotFound {
			t.Fatalf("沒開演練登入時 /v1/ws/drill 得 %d，要 404", got)
		}
	})
}
