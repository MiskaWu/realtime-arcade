package table

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

const (
	// floodRounds：玩家總數要超過帳本的玩家數上界。
	floodRounds = 250
	// fullRounds：最後這幾局每局三波玩家輪流坐滿（離開就空出座位，同一局可以換人），每人用滿注單編號。
	// 遠超過帳本與去重紀錄的保留局數，量測時兩者都在最高點。之前的局每人只押一注，省時間。
	fullRounds = 20
	floodWaves = 3
	// floodPad 是每則注塞的未知欄位（位元組）：整則訊息仍在連線的讀取上限 1,024 之內。
	floodPad = 900
	// floodHeapBudget 是灌完之後（GC 後）牌桌與帳本留下的堆積增量上限。
	// 部署的容器上限 128 MB、GOMEMLIMIT 96 MiB（deploy/Makefile 的 run_flags）；一半以上留給連線、緩衝與執行期。
	floodHeapBudget = 40 << 20
	floodWatcher    = ledger.PlayerID("watcher")
)

// discard 是不記訊息的出口：灌量時訊息量很大，測試自己不能把它們留著。
type discard struct{}

func (discard) send(ledger.PlayerID, *pb.ServerMessage) {}
func (discard) broadcast(*pb.ServerMessage)             {}

// padded 給這則注塞一個未知欄位，和 proto.Unmarshal 一樣每則各配置一份。
func padded(b *pb.PlaceBet) *pb.PlaceBet {
	raw := protowire.AppendTag(nil, 1000, protowire.BytesType)
	raw = protowire.AppendBytes(raw, make([]byte, floodPad))
	b.ProtoReflect().SetUnknown(protoreflect.RawFields(raw))
	return b
}

// 刻意灌：每局換 100 位新玩家坐滿，連打 250 局；最後 20 局每局三波、每波 100 位新玩家輪流進出，
// 每人用滿 64 個注單編號（第一注押光，其餘被帳本以餘額不足退回），每則注都塞到接近讀取上限。
// 帳本與牌桌留下的東西要有上界：灌完之後的堆積增量不超過預算，每局記下的注不超過座位數 × 每人每局的注單編號。
// 上界不能靠擋掉正常的注達成：只押一注的局每位玩家都押得進去，從頭坐到尾、每局最後才押的玩家每局都押得進去；積分照樣守恆。
func TestFloodStaysBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("灌量要幾秒")
	}
	ctx := t.Context()
	led := ledger.NewMemory()
	var nseed uint64
	c := newCore(coreConfig{
		TableID: "t1", Ledger: led, Out: discard{}, Logger: slog.New(slog.DiscardHandler),
		NewSeed: func() prf.Seed { nseed++; return prf.Seed{byte(nseed), byte(nseed >> 8), 7} },
	})
	now := time.Unix(1_800_000_000, 0)
	var nbet, nplayer uint64
	newID := func() []byte {
		nbet++
		return fmt.Appendf(nil, "bet-%012d", nbet) // 16 位元組，和連線層要求的長度相同
	}
	// wave 讓一波 100 位新玩家進來，每人押 bets 注（第一注押光）再離開；回傳這一波的玩家。
	wave := func(bets int) []ledger.PlayerID {
		players := make([]ledger.PlayerID, Seats)
		for i := range players {
			nplayer++
			p := ledger.PlayerID(fmt.Sprintf("flood-%06d", nplayer))
			players[i] = p
			c.advance(ctx, now)
			if err := c.join(ctx, now, p, string(p)); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range players {
			c.bet(ctx, now, p, padded(&pb.PlaceBet{RoundId: c.roundID, BetId: newID(), Area: pb.Area_AREA_BANKER, Amount: ledger.NewPlayerGrant}))
			for range bets - 1 {
				c.bet(ctx, now, p, padded(&pb.PlaceBet{RoundId: c.roundID, BetId: newID(), Area: pb.Area_AREA_PLAYER, Amount: 20}))
			}
		}
		for _, p := range players {
			c.leave(ctx, p)
		}
		return players
	}

	everyone := make([]ledger.PlayerID, 0, (floodRounds+fullRounds*(floodWaves-1))*Seats) // 在量基準之前配置，不算進增量
	maxRecs := 0
	before := heapAlloc()
	// 一位正常玩家從頭坐到尾，每局等別人灌完才押：開局就在座的人不能被灌量擋掉
	if err := c.join(ctx, now, floodWatcher, "watcher"); err != nil {
		t.Fatal(err)
	}
	for round := range floodRounds {
		if c.phase != pb.TablePhase_TABLE_PHASE_OPEN {
			t.Fatalf("第 %d 局開始時停在 %v", round, c.phase)
		}
		full := round >= floodRounds-fullRounds
		bets, waves := 1, 1
		if full {
			bets, waves = BetIDsPerRound, floodWaves
		}
		for range waves {
			everyone = append(everyone, wave(bets)...)
			// 上界不能靠擋掉正常的注達成：只押一注的局，每位玩家的注都要生效
			if !full && len(c.bets) != Seats {
				t.Fatalf("第 %d 局只有 %d 注生效，應為 %d", round, len(c.bets), Seats)
			}
		}
		maxRecs = max(maxRecs, c.recordedThisRound())
		c.bet(ctx, now, floodWatcher, &pb.PlaceBet{RoundId: c.roundID, BetId: newID(), Area: pb.Area_AREA_BANKER, Amount: 20})
		if !slices.ContainsFunc(c.bets, func(b *accepted) bool { return b.player == floodWatcher }) {
			t.Fatalf("第 %d 局開局就在座的玩家最後才押，注沒有生效", round)
		}
		now = runRound(ctx, t, c, now)
		now = now.Add(ResultHold)
		c.advance(ctx, now)
	}
	grown := heapAlloc() - before
	t.Logf("灌 %d 局、%d 位玩家、%d 個注單編號之後，堆積增加 %.1f MiB（預算 %d MiB）；一局最多記下 %d 個注單編號",
		floodRounds, nplayer, nbet, float64(grown)/(1<<20), floodHeapBudget>>20, maxRecs)
	if grown > floodHeapBudget {
		t.Fatalf("灌量後堆積增加 %.1f MiB，超過預算 %d MiB：帳本或局紀錄沒有上界", float64(grown)/(1<<20), floodHeapBudget>>20)
	}
	if maxRecs > Seats*BetIDsPerRound {
		t.Fatalf("一局記下 %d 個注單編號，超過座位數 × 每人每局的上限 %d", maxRecs, Seats*BetIDsPerRound)
	}
	runtime.KeepAlive(c)
	floodConserved(ctx, t, led, everyone, ledger.RoundID(c.roundID))
}

// recordedThisRound 是本局記入去重紀錄的注單編號數。
func (c *core) recordedThisRound() int {
	n := 0
	for _, recs := range c.seen {
		for _, rec := range recs {
			if rec.seq == c.seq {
				n++
			}
		}
	}
	return n
}

// floodConserved 斷言灌完之後積分守恆：所有玩家的餘額＋莊家＋本局託管＋被移出帳本的餘額＝發出的積分。
// 用選用介面讀移出帳本的餘額，同一份測試在還沒有上界的舊帳本上也編譯得過（舊帳本不移除玩家，等於 0）。
func floodConserved(ctx context.Context, t *testing.T, led *ledger.Memory, players []ledger.PlayerID, round ledger.RoundID) {
	t.Helper()
	var sum, retired int64
	for _, p := range append(players, floodWatcher) {
		b, err := led.Balance(ctx, p)
		if err != nil || b < 0 {
			t.Fatalf("%s 的餘額 %d：%v", p, b, err)
		}
		sum += b
	}
	if r, ok := any(led).(interface {
		Retired(context.Context) (int64, error)
	}); ok {
		var err error
		if retired, err = r.Retired(ctx); err != nil {
			t.Fatal(err)
		}
	}
	h, err1 := led.House(ctx)
	e, err2 := led.Escrow(ctx, round)
	g, err3 := led.Granted(ctx)
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatal(err1, err2, err3)
	}
	if sum+h+e+retired != g {
		t.Fatalf("積分不守恆：玩家 %d＋莊家 %d＋託管 %d＋移出帳本 %d ≠ 發出 %d", sum, h, e, retired, g)
	}
}

// runRound 從收注推進到結果，回傳推進後的時間。
func runRound(ctx context.Context, t *testing.T, c *core, now time.Time) time.Time {
	t.Helper()
	for range 20 {
		if c.phase == pb.TablePhase_TABLE_PHASE_RESULT {
			return now
		}
		at, ok := c.nextWake()
		if !ok {
			break
		}
		now = now.Add(max(at.Sub(now), 0))
		c.advance(ctx, now)
	}
	t.Fatalf("推進不到結果，停在 %v", c.phase)
	return now
}

// heapAlloc 是兩次 GC 之後還活著的堆積位元組數。
func heapAlloc() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
