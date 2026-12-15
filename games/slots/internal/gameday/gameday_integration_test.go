//go:build integration

package gameday

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// logBuf 是伺服器的 JSON 日誌：伺服器邊寫、對帳邊讀，所以要鎖。
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) open() (io.ReadCloser, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return io.NopCloser(bytes.NewReader(bytes.Clone(l.b.Bytes()))), nil
}

const testPlan = `{
  "plan": 1, "game": "slots", "scenario": "l3", "scenario_sha256": "test", "duration": "60s",
  "bots": [
    {"name": "gd-casual-1", "population": "casual", "seed": 1, "network": {}, "play": {"line_bets": [1, 2], "gap_ms": [2000, 5000]}},
    {"name": "gd-normal-1", "population": "normal", "seed": 2, "network": {}, "play": {"line_bets": [1, 2, 5], "gap_ms": [800, 2000]}},
    {"name": "gd-whale-1", "population": "whale", "seed": 3, "network": {}, "play": {"line_bets": [5, 10], "gap_ms": [300, 600]}},
    {"name": "gd-flaky-1", "population": "flaky", "seed": 4, "play": {"line_bets": [1, 2, 5], "gap_ms": [800, 2000]},
     "network": {"send_delay_ms": [80, 400], "reconnect_every": "10s"}},
    {"name": "gd-malicious-1", "population": "malicious", "seed": 5, "network": {},
     "play": {"line_bets": [1], "gap_ms": [250, 400],
              "attacks": ["bad_line_bet", "bad_round_id", "bad_commit", "conflict", "replay", "unseen", "garbage", "trimmed_replay"]},
     "malicious": {"every": "2s"}}
  ]
}`

// 五種族群各一個 bot 轉一分鐘：每一局的餘額接續與序號、最後的餘額、最近 50 局的局紀錄、揭露種子後的重算全部對得上；
// 每一種不合法輸入都送到、全被拒或關線（重送已修剪的局號拿到 ROUND_ID_CONFLICT），網路不穩的 bot 重連後照樣對得上。
func TestGamedayReconcilesAgainstServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		res := runL3(t, nil)
		t.Logf("%s；局 %d、押 %d、贏 %d、RTP %.3f、重連 %d、惡意 %+v、回覆 %+v", res.Verdict, res.Rounds, res.Wagered, res.Returned, res.RTP, res.Reconnects, res.Malicious, res.Ack)
		if !res.OK || res.DiffPoints != 0 || res.Duplicates != 0 || res.Unverified != 0 {
			t.Fatalf("對帳應通過：%s\n%+v", res.Verdict, res)
		}
		if res.Rounds < 150 || res.Rows < res.Rounds || res.Wagered == 0 || res.Ack.N == 0 {
			t.Errorf("一分鐘應轉上百局、每局都對過、有押注與回覆時間：%+v", res)
		}
		m := res.Malicious
		for _, k := range knownAttacks {
			if m.Kinds[string(k)] == 0 {
				t.Errorf("不合法輸入 %s 一次都沒送到：%+v", k, m.Kinds)
			}
		}
		if m.Accepted != 0 || m.Rejected+m.Closed+m.Unanswered != m.Sent || m.Unanswered != 0 || m.Closed != m.Kinds[string(AttackGarbage)] {
			t.Errorf("不合法輸入應全數被拒，只有亂碼被關線：%+v", m)
		}
		if res.Reconnects < m.Closed+4 {
			t.Errorf("網路不穩的 bot 每 10 秒斷線一次；重連共 %d、亂碼關線 %d", res.Reconnects, m.Closed)
		}
	})
}

// runL3 起一台記憶體網路上的老虎機伺服器，照 testPlan 跑一輪演練；intercept 不是 nil 時，bot 收到的每一則訊息先經過它。
// 要在 synctest 的 bubble 裡呼叫。
func runL3(t *testing.T, intercept func(bot string, m *pb.ServerMessage) bool) *Result {
	t.Helper()
	return runL3Plan(t, testPlan, "", intercept)
}

// runL3Plan 同 runL3，計畫是 planJSON、伺服器的部署環境是 stage（空字串當正式環境）。
func runL3Plan(t *testing.T, planJSON, stage string, intercept func(bot string, m *pb.ServerMessage) bool) *Result {
	t.Helper()
	plan, err := LoadPlan(strings.NewReader(planJSON))
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuf{}
	a, err := app.New(config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 100, ShutdownTimeout: 5 * time.Second,
		Conn:  config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14}, // 所有 bot 都從同一個位址連
		Stage: stage,
	}, slog.New(slog.NewJSONHandler(logs, nil)), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTestServer(t, a.Handler())
	t.Cleanup(func() {
		if serr := a.Shutdown(context.Background()); serr != nil {
			t.Errorf("關機：%v", serr)
		}
	})
	res, err := Run(t.Context(), Config{
		Base: srv.URL, HTTP: srv.Client(), Plan: plan, Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler), ServerLog: logs.open,
		Intercept: intercept,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// 伺服器的錯從 bot 收到的訊息注入：每一種都要讓判定不通過，而且記在出錯的那個 bot 上（注入錯誤後報告仍通過＝假證據）。
func TestGamedayCatchesTamperedServer(t *testing.T) {
	cases := map[string]struct {
		bot    string
		tamper func(seen map[string]int, m *pb.ServerMessage) bool // seen：這個 bot 收過的 Welcome 與各局號 SpinResult 的則數
		check  func(t *testing.T, r *Result)
	}{
		"重連時的餘額多 3": {
			bot: "gd-flaky-1",
			tamper: func(seen map[string]int, m *pb.ServerMessage) bool {
				if w := m.GetWelcome(); w != nil && seen["welcome"] > 1 {
					w.Balance += 3
				}
				return true
			},
			check: func(t *testing.T, r *Result) {
				t.Helper()
				if r.Mismatched == 0 || r.DiffPoints < 3 {
					t.Errorf("重連時的餘額要對不上：%s", r.Verdict)
				}
			},
		},
		"重連時已啟用的種子期換了玩家種子": {
			bot: "gd-flaky-1",
			tamper: func(seen map[string]int, m *pb.ServerMessage) bool {
				if a := m.GetWelcome().GetSeeds().GetActive(); a != nil && seen["welcome"] > 1 {
					a.ClientSeed = "server-picked"
				}
				return true
			},
			check: func(t *testing.T, r *Result) {
				t.Helper()
				wantExample(t, r, "玩家種子")
			},
		},
		"每一局都用伺服器自選的玩家種子": {
			bot: "gd-normal-1",
			tamper: func(_ map[string]int, m *pb.ServerMessage) bool {
				if r := m.GetSpinResult().GetRound(); r != nil {
					r.ClientSeed = "server-picked"
				}
				return true
			},
			check: func(t *testing.T, r *Result) {
				t.Helper()
				wantExample(t, r, "玩家種子")
			},
		},
		"丟掉第一則結果（連線沒斷）": {
			bot: "gd-normal-1",
			tamper: func(seen map[string]int, m *pb.ServerMessage) bool {
				return m.GetSpinResult() == nil || seen["spin"] > 1
			},
			check: func(t *testing.T, r *Result) {
				t.Helper()
				if r.LostReplies != 1 || r.Mismatched != 0 || r.Duplicates != 0 || r.Unverified != 0 {
					t.Errorf("要記一則等不到結果，那一局重連後照常對上：%+v", r)
				}
			},
		},
		"紀錄頁替還在用的種子期帶了正確的種子": {
			bot:    "gd-normal-1",
			tamper: staleEpoch(true),
			check: func(t *testing.T, r *Result) {
				t.Helper()
				if r.Mismatched != 1 || r.DiffPoints != 0 || r.Unverified != 0 || len(r.Examples) != 1 || !strings.Contains(r.Examples[0].What, "揭露前外洩") {
					t.Errorf("要只記一列揭露前外洩，每一局照樣以換種子時揭露的種子驗完：%+v", r)
				}
			},
		},
		"紀錄頁帶了還在用那一期的正確種子，之後換種子揭露錯的種子（資安第三輪的情境）": {
			bot:    "gd-normal-1",
			tamper: staleEpoch(false),
			check: func(t *testing.T, r *Result) {
				t.Helper()
				// 外洩那一列的確切例子由上一案斷言；這一期的每一局都重算不符時，結果檔只留前幾個例子，外洩那個可能被截掉。
				wantExample(t, r, "依揭露的種子重算不符")
				if r.Mismatched < 2 || r.DiffPoints == 0 || r.Unverified != 0 {
					t.Errorf("紀錄頁的種子不能蓋掉錯的揭露，這一期的每一局都要重算不符（另加一列外洩）：%+v", r)
				}
			},
		},
		"重送同一局號拿回不同的結算後餘額": {
			bot: "gd-malicious-1",
			tamper: func(seen map[string]int, m *pb.ServerMessage) bool {
				if r := m.GetSpinResult().GetRound(); r != nil && seen[r.GetRoundId()] > 1 {
					r.BalanceAfter++
				}
				return true
			},
			check: func(t *testing.T, r *Result) {
				t.Helper()
				if r.Malicious.Accepted == 0 || r.Duplicates == 0 {
					t.Errorf("惡意重送拿回不同的結果要算被接受、重複結算：%+v", r.Malicious)
				}
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				seen := map[string]int{}
				res := runL3(t, func(bot string, m *pb.ServerMessage) bool {
					if bot != c.bot {
						return true
					}
					mu.Lock()
					defer mu.Unlock()
					switch {
					case m.GetWelcome() != nil:
						seen["welcome"]++
					case m.GetSpinResult() != nil:
						seen["spin"]++
						seen[m.GetSpinResult().GetRound().GetRoundId()]++
					}
					return c.tamper(seen, m)
				})
				t.Log(res.Verdict)
				if res.OK {
					t.Fatalf("注入伺服器的錯，判定應不通過：%s", res.Verdict)
				}
				for _, e := range res.Examples {
					if e.Bot != c.bot {
						t.Errorf("例子要記在出錯的 bot 上：%+v", e)
					}
				}
				c.check(t, res)
			})
		})
	}
}

func wantExample(t *testing.T, r *Result, what string) {
	t.Helper()
	for _, e := range r.Examples {
		if strings.Contains(e.What, what) {
			return
		}
	}
	t.Errorf("要有一個例子提到「%s」：%+v", what, r.Examples)
}

// staleEpoch 讓伺服器在紀錄頁帶出「還在用」那一期的正確種子。真的伺服器只在種子期結束後才帶種子，所以先讓收尾換種子照常發生、
// 丟掉它的回覆並記下揭露的種子；bot 重連時，把 Welcome 的已啟用種子期改回舊的那一期。對 bot 來說，伺服器說這一期還在用，
// 紀錄頁卻帶了它的正確種子。keepReveal 時，之後換種子揭露的也改成這個正確的種子；否則照伺服器揭露的（那是下一期的種子，
// 對舊的那一期是錯的），就是資安第三輪的情境：紀錄頁帶對的種子、換種子時揭露錯的。
func staleEpoch(keepReveal bool) func(map[string]int, *pb.ServerMessage) bool {
	var active *pb.ActiveSeed
	var seed string
	return func(_ map[string]int, m *pb.ServerMessage) bool {
		if w := m.GetWelcome(); w != nil {
			switch a := w.GetSeeds().GetActive(); {
			case seed == "" && a != nil:
				active = proto.Clone(a).(*pb.ActiveSeed)
			case seed != "" && active != nil && w.GetSeeds() != nil:
				w.GetSeeds().Active = proto.Clone(active).(*pb.ActiveSeed)
			}
			return true
		}
		sa := m.GetSeedActivated()
		if sa.GetRevealedServerSeed() == "" {
			return true
		}
		if seed == "" {
			seed = sa.GetRevealedServerSeed()
			return false // 丟掉回覆：bot 等到上限，重連再試
		}
		if keepReveal {
			sa.RevealedServerSeed = seed
		}
		return true
	}
}

// 收尾換種子的回覆遺失（連線沒斷，等到上限）：bot 重連時伺服器已換成下一期，紀錄頁帶出結束那一期的種子，
// 照樣驗完每一局、判定通過（合法路徑：結束那一期的種子只剩紀錄頁拿得到）。
func TestGamedayLostFinalSwapReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		swaps := 0
		res := runL3(t, func(bot string, m *pb.ServerMessage) bool {
			if bot != "gd-normal-1" || m.GetSeedActivated().GetRevealedServerSeed() == "" {
				return true
			}
			mu.Lock()
			defer mu.Unlock()
			swaps++
			return swaps > 1
		})
		t.Log(res.Verdict)
		if swaps != 2 {
			t.Fatalf("要丟掉一則換種子的回覆、重試時再收到一則：收到 %d 則", swaps)
		}
		if !res.OK || res.Mismatched != 0 || res.Unverified != 0 || len(res.Errors) != 0 {
			t.Fatalf("回覆遺失之後重連驗完，對帳應通過：%s\n%+v", res.Verdict, res)
		}
	})
}

// geodePlan 是三個 bot 玩第三款（只開預備環境）十分鐘：觸發頻率約 1/87（neon-geode §9），約 1,300 局裡一次都沒觸發的機率約 e^−15。
const geodePlan = `{
  "plan": 1, "game": "slots", "scenario": "l3-geode", "scenario_sha256": "test", "duration": "600s",
  "bots": [
    {"name": "gd-geode-1", "population": "normal", "seed": 11, "network": {}, "play": {"title": "neon-geode", "line_bets": [1], "gap_ms": [800, 2000]}},
    {"name": "gd-geode-2", "population": "normal", "seed": 12, "network": {}, "play": {"title": "neon-geode", "line_bets": [1], "gap_ms": [800, 2000]}},
    {"name": "gd-geode-3", "population": "normal", "seed": 13, "network": {}, "play": {"title": "neon-geode", "line_bets": [1], "gap_ms": [800, 2000]}}
  ]
}`

// rounds 是一則伺服器訊息帶的每一份局紀錄（結果、進場時的未確認局、紀錄頁）。
func rounds(m *pb.ServerMessage) []*pb.Round {
	var out []*pb.Round
	if r := m.GetSpinResult().GetRound(); r != nil {
		out = append(out, r)
	}
	if r := m.GetWelcome().GetUnacked(); r != nil {
		out = append(out, r)
	}
	for _, e := range m.GetHistoryPage().GetEntries() {
		if e.GetRound() != nil {
			out = append(out, e.GetRound())
		}
	}
	return out
}

// 第三款（鎖定重轉）走完整條路：伺服器開獎、編碼成協定的局紀錄（面額與每一轉），bot 收下，揭露種子後依規格重算全部對得上（第三款 G10、#239 審查建議）。
// 另一輪把第一個觸發的局的一格面額，在每一則帶到它的訊息裡都改成同一個錯的值：餘額與紀錄頁都對得上，只有依揭露的種子重算抓得到。
func TestGamedayVerifiesHoldRespin(t *testing.T) {
	for _, tamper := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var (
				mu        sync.Mutex
				triggered int
				target    string
			)
			res := runL3Plan(t, geodePlan, "next", func(_ string, m *pb.ServerMessage) bool {
				mu.Lock()
				defer mu.Unlock()
				for _, r := range rounds(m) {
					if r.GetTitleId() != "neon-geode" {
						t.Errorf("玩到第三款以外的款式：%s", r.GetTitleId())
					}
					if len(r.GetValues()) == 0 {
						continue
					}
					if m.GetSpinResult() != nil {
						triggered++
						if target == "" {
							target = r.GetRoundId()
						}
					}
					if tamper && r.GetRoundId() == target {
						last := r.GetFreeSpins()[len(r.GetFreeSpins())-1].GetValues()
						for i := range last {
							if last[i] > 0 {
								last[i]++
								break
							}
						}
					}
				}
				return true
			})
			t.Logf("改面額 %v：%s；局 %d、觸發 %d、RTP %.3f", tamper, res.Verdict, res.Rounds, triggered, res.RTP)
			if triggered == 0 {
				t.Fatalf("一局都沒觸發，這條測試沒驗到鎖定重轉：%+v", res)
			}
			if res.Unverified != 0 || res.Duplicates != 0 {
				t.Fatalf("每一局都要揭露後驗到：%+v", res)
			}
			if !tamper && (!res.OK || res.Mismatched != 0 || res.DiffPoints != 0) {
				t.Fatalf("照規格的伺服器應全部對得上：%s\n%+v", res.Verdict, res)
			}
			if tamper {
				if res.OK || res.Mismatched != 1 || res.DiffPoints != 0 {
					t.Errorf("改了一格面額，應只有那一局重算不符、餘額照樣對得上：%+v", res)
				}
				wantExample(t, res, "依揭露的種子重算不符")
			}
		})
	}
}
