//go:build integration

package app

import (
	"fmt"
	"net/netip"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// refusedFull 讀到連線結束：沒收到快照（沒入座），關線碼是 4005（坐不下，protocol.md §6.2）。
func refusedFull(t *testing.T, c *client, who string) {
	t.Helper()
	for m := range c.msgs {
		if m.GetTableSnapshot() != nil {
			t.Fatalf("%s 收到快照：不該入座", who)
		}
	}
	if c.close != 4005 {
		t.Fatalf("%s 的關線碼 %d，要 4005", who, c.close)
	}
}

// 同一區塊的座位上限（table.md §1，#222）：經受信任的代理帶 X-Real-IP，用真連線量，上限用規格值（設定沒給）。
// 同一個 /24 的 SEATS_PER_BLOCK 個不同位址坐滿之後，同一區塊再來的人以 4005 關線、不入座（不發積分由單元測試 TestSeatsPerBlock 釘住）；別的區塊照常入座；
// 有人離座就坐得進來。演練桌不受這條限制：只收演練憑證，演練 bot 都從同一台機器連。
func TestSeatsPerBlockWithLiveConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := rigConfig()
		cfg.SeatsPerBlock, cfg.GuestPerMin = 0, 1<<10 // 0：用規格值 SEATS_PER_BLOCK；一個來源登入幾十位
		cfg.DrillKeys = [][]byte{[]byte(drillKey)}
		cfg.TrustedProxies = []netip.Addr{netip.MustParseAddr(edge)}
		r := newRigWith(t, cfg, viaEdge)
		seat := func(l *pb.GuestLoginResponse, ip string) *client {
			t.Helper()
			c := r.dialFrom(l, ip)
			wait(c, (*pb.ServerMessage).GetTableSnapshot)
			return c
		}

		// 時間往前走時，沒送心跳的連線過 15 秒會以閒置關線（1001）；所以全部在開局後不久做完
		seated := make([]*client, 0, 2*table.SeatsPerBlock+3)
		for i := range table.SeatsPerBlock {
			seated = append(seated, seat(r.login(fmt.Sprintf("甲%d", i)), fmt.Sprintf("198.51.100.%d", i+1)))
		}
		late := r.login("甲多")
		refusedFull(t, r.dialFrom(late, "198.51.100.250"), "同一個 /24 的下一位")
		seated = append(seated, seat(r.login("乙"), "203.0.113.9"))

		// 演練桌不限：同一個位址的演練 bot 多於 SEATS_PER_BLOCK 位照常入座
		for i := range table.SeatsPerBlock + 1 {
			seated = append(seated, seat(r.drillLogin(fmt.Sprintf("bot-%d", i), "d1", "a"), "198.51.100.1"))
		}

		// 甲0 離座，被擋的那位就坐得進來
		_ = seated[0].ws.Close(websocket.StatusNormalClosure, "")
		seated[0].closed()
		synctest.Wait()
		seated = append(seated[1:], seat(late, "198.51.100.250"))

		for _, c := range seated {
			_ = c.ws.Close(websocket.StatusNormalClosure, "")
			c.closed()
		}
	})
}
