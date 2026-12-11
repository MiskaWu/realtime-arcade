//go:build integration

package app

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

var l3DrillKey = strings.Repeat("l3-drill-", 4)

// 驗收 m-drill D6（platform/opsmetrics/SPEC.md §9、§11「演練與真人不同房」）：演練憑證登入的工作階段與訪客同時排隊，重複多次，永遠不同房。
// 配對設定用部署時的實際值：部署包不覆寫 MR_MATCH_WAIT_MS、MR_MAX_ROOMS，所以就是 config.Load 的預設（座位數是規則常數）；
// 只有訪客登入的每分鐘上限調高，它不影響配對，只是讓同一個來源能登入這麼多次。
// 四種情境輪流跑：只差一個座位就滿房時來了演練；演練先到、真人後到；真人先到、演練後到；兩邊同時湧入。
// 每一輪最後讓兩邊各一位斷線重連（同一個 token 再配對一次），要拿回原本的房，不會落到另一邊。
func TestDrillNeverMeetsHumans(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := map[string]string{"MR_TEST_MODE": "1", "MR_DRILL_KEY": l3DrillKey, "MR_GUEST_PER_MIN": "100000"}
		cfg, err := config.Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if err != nil {
			t.Fatal(err)
		}
		if cfg.MatchWait != 3*time.Second || cfg.MaxRooms != 500 || rules.Seats != 4 {
			t.Fatalf("配對設定和這支測試寫的不同（湊人 %v、房間上限 %d、座位 %d）：部署值改了要一起改這支測試，改之前先關掉 §11 的開關",
				cfg.MatchWait, cfg.MaxRooms, rules.Seats)
		}
		h := newHarness(t, cfg)
		// 記憶體網路接受任何主機名；演練憑證只送本機或 https，所以演練登入用本機位址當服務根。
		local := *h.cli
		local.Base = "http://127.0.0.1"
		rng := lcg(11)
		var (
			mu     sync.Mutex
			owner  = map[string]string{} // 房 → 哪一邊（human、drill）
			mixed  []string
			nextID int
		)
		type player struct {
			side, token, room string
		}
		newPlayer := func(side string) *player {
			mu.Lock()
			nextID++
			name := fmt.Sprintf("%s%d", side[:1], nextID)
			mu.Unlock()
			p := &player{side: side}
			if side == "human" {
				login, err := h.cli.Login(t.Context(), name)
				if err != nil {
					t.Fatal(err)
				}
				p.token = login.GetAccessToken()
				return p
			}
			login, err := local.DrillLogin(t.Context(), name, "d1", []string{"a", "b"}[nextID%2], l3DrillKey)
			if err != nil {
				t.Fatal(err)
			}
			p.token = login.GetAccessToken()
			return p
		}
		join := func(p *player) {
			resp, err := h.cli.Join(t.Context(), p.token)
			if err != nil {
				t.Errorf("%s 配對失敗：%v", p.side, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if p.room != "" && resp.GetRoomId() != p.room {
				mixed = append(mixed, fmt.Sprintf("%s 重連換了房：%s → %s", p.side, p.room, resp.GetRoomId()))
			}
			p.room = resp.GetRoomId()
			if o, ok := owner[p.room]; ok && o != p.side {
				mixed = append(mixed, fmt.Sprintf("房 %s 同時有 %s 與 %s", p.room, o, p.side))
			}
			owner[p.room] = p.side
		}
		arrive := func(wg *sync.WaitGroup, side string, n int) []*player {
			ps := make([]*player, n)
			for i := range ps {
				ps[i] = newPlayer(side)
				wg.Go(func() { join(ps[i]) })
			}
			return ps
		}
		const rounds = 24
		for r := range rounds {
			var wg sync.WaitGroup
			var humans, drills []*player
			switch r % 4 {
			case 0: // 只差一個座位就滿房
				humans = arrive(&wg, "human", rules.Seats-1)
				synctest.Wait()
				drills = arrive(&wg, "drill", 1)
			case 1: // 演練先到、真人後到
				drills = arrive(&wg, "drill", 1+rng.intn(rules.Seats-1))
				time.Sleep(time.Duration(rng.intn(2900)) * time.Millisecond) // synctest 假時鐘：湊人時間內
				humans = arrive(&wg, "human", 1+rng.intn(rules.Seats-1))
			case 2: // 真人先到、演練後到
				humans = arrive(&wg, "human", 1+rng.intn(rules.Seats-1))
				time.Sleep(time.Duration(rng.intn(2900)) * time.Millisecond) // synctest 假時鐘
				drills = arrive(&wg, "drill", 1+rng.intn(rules.Seats-1))
			case 3: // 同時湧入
				humans = arrive(&wg, "human", 1+rng.intn(rules.Seats))
				drills = arrive(&wg, "drill", 1+rng.intn(rules.Seats))
			}
			wg.Wait()
			// 斷線重連：同一個 token 再配對一次，房還在就拿回原本的房。
			join(humans[rng.intn(len(humans))])
			join(drills[rng.intn(len(drills))])
		}
		mu.Lock()
		defer mu.Unlock()
		if len(mixed) > 0 {
			t.Fatalf("演練與真人同房 %d 次：%s", len(mixed), strings.Join(mixed, "；"))
		}
		sides := map[string]int{}
		for _, o := range owner {
			sides[o]++
		}
		if sides["human"] < rounds || sides["drill"] < rounds {
			t.Fatalf("每一輪兩邊都要開出房（%d 輪），得 %v：情境沒有跑到", rounds, sides)
		}
	})
}

// lcg 是測試用的固定序列（全 repo 規則不准 math/rand）。
type lcg uint64

func (s *lcg) intn(n int) int {
	*s = *s*6364136223846793005 + 1442695040888963407
	return int((uint64(*s) >> 33) % uint64(n))
}
