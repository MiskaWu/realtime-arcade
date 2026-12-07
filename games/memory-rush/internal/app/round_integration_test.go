//go:build integration

package app

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

func TestFourBotsPlayFullRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		start := time.Now() //nolint:forbidigo // synctest 假時鐘
		seats := h.joinAll("A", "B", "C", "D")
		if d := time.Since(start); d != 0 { //nolint:forbidigo // synctest 假時鐘
			t.Errorf("湊滿 4 人不應等待，實際 %v", d)
		}
		h.playAll(seats, botai.Default)

		var final uint64
		for i, s := range seats {
			if s.err != nil {
				t.Fatalf("%s：%v", s.name, s.err)
			}
			st := s.stats
			if st.CloseStatus != websocket.StatusNormalClosure || st.Result == nil {
				t.Fatalf("%s 應收到 RoundResult 並以 1000 關線：%d", s.name, st.CloseStatus)
			}
			if st.LastTick != 1800 || st.Frames < 1800 {
				t.Errorf("%s 最後 tick %d、Frame %d", s.name, st.LastTick, st.Frames)
			}
			if st.MaxGap != 50*time.Millisecond {
				t.Errorf("%s 在假時鐘下 Frame 間隔應恰為 50 ms，最大 %v", s.name, st.MaxGap)
			}
			// 守規矩的用戶端（冷卻、序號、押注都照規則）不該有任何一發被拒。
			if st.Accepted == 0 || st.Accepted != st.Fired || len(st.Rejected) != 0 {
				t.Errorf("%s：送出 %d、接受 %d、拒絕 %v", s.name, st.Fired, st.Accepted, st.Rejected)
			}
			commit := sha256.Sum256(st.Result.GetSeed())
			if !bytes.Equal(commit[:], s.wel.GetSeedCommit()) {
				t.Errorf("%s：sha256(seed) 與 Welcome 的承諾不符", s.name)
			}
			if i == 0 {
				final = st.Result.GetFinalStateHash()
			} else if st.Result.GetFinalStateHash() != final {
				t.Errorf("%s 的最終雜湊與其他人不同", s.name)
			}
		}

		// 伺服器落庫的重播可獨立重算，且每個檢查點都等於用戶端收到的快照雜湊。
		synctest.Wait()
		resp := h.get("/v1/replays/" + seats[0].join.GetMatchId())
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("取重播 %d", resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		var rep pb.GetReplayResponse
		if err := proto.Unmarshal(b, &rep); err != nil {
			t.Fatal(err)
		}
		if err := replay.Verify(rep.GetReplay()); err != nil {
			t.Fatalf("重播驗證失敗：%v", err)
		}
		if rep.GetReplay().GetFinalStateHash() != final {
			t.Error("重播的最終雜湊與 RoundResult 不同")
		}
		checked := 0
		for _, cp := range rep.GetReplay().GetCheckpoints() {
			for _, s := range seats {
				if got, ok := s.hashes[cp.GetTick()]; ok {
					checked++
					if got != cp.GetStateHash() {
						t.Fatalf("tick %d：%s 收到 %016x，重播 %016x", cp.GetTick(), s.name, got, cp.GetStateHash())
					}
				}
			}
		}
		for _, s := range seats {
			t.Logf("%s：Frame %d、快照 %d、送出 %d、接受 %d、拒絕 %v、分數 %d", s.name, s.stats.Frames, s.stats.Snapshots, s.stats.Fired, s.stats.Accepted, s.stats.Rejected, resultOf(s).GetScore())
		}
		t.Logf("比對快照雜湊 %d 次", checked)
		if checked < 4*80 {
			t.Errorf("比對的快照雜湊太少：%d", checked)
		}

		// 排行榜有 4 位真人。
		lb := h.get("/v1/leaderboard/daily?day=" + store.Day(time.Now())) //nolint:forbidigo // synctest 假時鐘
		b, _ = io.ReadAll(lb.Body)
		var board pb.GetDailyLeaderboardResponse
		if err := proto.Unmarshal(b, &board); err != nil || len(board.GetEntries()) != 4 {
			t.Fatalf("排行榜應有 4 人：%v %v", err, &board)
		}
	})
}

func resultOf(s *seat) *pb.PlayerResult {
	for _, r := range s.stats.Result.GetResults() {
		if r.GetSeat() == s.join.GetSeat() {
			return r
		}
	}
	return nil
}
