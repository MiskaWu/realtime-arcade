package gameday

import (
	"crypto/sha256"
	"io"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// fixture 是一局：固定種子、承諾、照規則算出的勝方。期望值一律從 sim 推（規格的函式），不從 book 推。
type fixture struct {
	round   string
	seed    []byte
	commit  []byte
	outcome rules.Outcome
}

func newFixture(round string, b byte) fixture {
	var s prf.Seed
	for i := range s {
		s[i] = b + byte(i)
	}
	c := sha256.Sum256(s[:])
	return fixture{round: round, seed: s[:], commit: c[:], outcome: sim.Resolve(sim.Deal(&s)).Outcome}
}

func ret(t *testing.T, area pb.Area, amount uint32, o rules.Outcome) uint32 {
	t.Helper()
	st, err := sim.Settle(rules.Area(area), int64(amount), o)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(st.Return())
}

func id(n byte) []byte { return []byte{n, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, n} }

// opened 開戶、開局，送出並被接受一注。
func opened(t *testing.T, f fixture, area pb.Area, amount uint32) *book {
	t.Helper()
	b := newBook("t")
	b.snapshot(&pb.TableSnapshot{RoundId: f.round, SeedCommit: f.commit, Balance: ledger.NewPlayerGrant})
	b.sent(&betRec{id: id(1), round: f.round, area: area, amount: amount})
	b.betAccepted(&pb.BetAccepted{RoundId: f.round, Bet: &pb.Bet{BetId: id(1), Area: area, Amount: amount}, Balance: uint64(ledger.NewPlayerGrant) - uint64(amount)})
	return b
}

func myResult(f fixture, balance uint64, returns ...*pb.BetReturn) *pb.MyResult {
	return &pb.MyResult{RoundId: f.round, Seed: f.seed, Winner: pb.Area(f.outcome), Returns: returns, Balance: balance}
}

func clean(t *testing.T, b *book) {
	t.Helper()
	tt := b.t
	if tt.mismatched+tt.dups+tt.missServer+tt.missBot+tt.unverified != 0 || tt.diff != 0 {
		t.Fatalf("應該全對，得到 %+v", tt)
	}
}

func TestBookSettlesFromSeed(t *testing.T) {
	f := newFixture("r1", 3)
	b := opened(t, f, pb.Area_AREA_BANKER, 400)
	got := ret(t, pb.Area_AREA_BANKER, 400, f.outcome)
	b.roundResult(&pb.RoundResult{RoundId: f.round, Seed: f.seed, Winner: pb.Area(f.outcome)})
	b.myResult(myResult(f, uint64(ledger.NewPlayerGrant)-400+uint64(got),
		&pb.BetReturn{BetId: id(1), Area: pb.Area_AREA_BANKER, Amount: 400, Returned: got}))
	clean(t, b)
	// 列：開戶快照、接受、這一注、結算後餘額
	if b.t.rows != 4 || b.t.wagered != 400 || b.t.returned != uint64(got) || len(b.accepted) != 0 || b.perRound[f.round] != 1 {
		t.Fatalf("帳不對：%+v accepted=%d perRound=%v", b.t, len(b.accepted), b.perRound)
	}
	// 快照再送一次同一局的結果（重連）：不算重複結算
	b.snapshot(&pb.TableSnapshot{RoundId: "r2", Balance: uint64(b.balance), LastResult: myResult(f, uint64(b.balance),
		&pb.BetReturn{BetId: id(1), Area: pb.Area_AREA_BANKER, Amount: 400, Returned: got})})
	clean(t, b)
}

func TestBookCatchesServerErrors(t *testing.T) {
	f := newFixture("r1", 9)
	area := pb.Area_AREA_PLAYER
	right := ret(t, area, 200, f.outcome)
	after := uint64(ledger.NewPlayerGrant) - 200 + uint64(right)
	cases := []struct {
		name  string
		run   func(b *book)
		check func(t *testing.T, tt tally)
	}{
		{"拿回的數字錯：只記一次差額", func(b *book) {
			b.myResult(myResult(f, after+20, &pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right + 20}))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.mismatched != 1 || tt.diff != 20 {
				t.Fatalf("要一列差 20，得到 %+v", tt)
			}
		}},
		{"餘額錯", func(b *book) {
			b.myResult(myResult(f, after-1, &pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right}))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.mismatched != 1 || tt.diff != 1 {
				t.Fatalf("要一列差 1，得到 %+v", tt)
			}
		}},
		{"同一局來了兩份不同的個人結算", func(b *book) {
			b.myResult(myResult(f, after, &pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right}))
			b.myResult(myResult(f, after+200, &pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right + 200}))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.dups != 1 {
				t.Fatalf("要一筆重複結算，得到 %+v", tt)
			}
		}},
		{"個人結算裡同一注兩次", func(b *book) {
			r := &pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right}
			b.myResult(myResult(f, after, r, r))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.dups != 1 {
				t.Fatalf("要一筆重複結算，得到 %+v", tt)
			}
		}},
		{"同一注被接受兩次", func(b *book) {
			b.betAccepted(&pb.BetAccepted{RoundId: f.round, Bet: &pb.Bet{BetId: id(1), Area: area, Amount: 200}, Balance: uint64(ledger.NewPlayerGrant) - 200})
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.dups != 1 {
				t.Fatalf("要一筆重複，得到 %+v", tt)
			}
		}},
		{"已接受的注沒結算", func(b *book) {
			b.myResult(myResult(f, uint64(ledger.NewPlayerGrant)-200))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.missServer != 1 {
				t.Fatalf("要一筆伺服器漏了，得到 %+v", tt)
			}
		}},
		{"結算了 bot 沒送過的注", func(b *book) {
			b.myResult(myResult(f, after+uint64(right),
				&pb.BetReturn{BetId: id(1), Area: area, Amount: 200, Returned: right},
				&pb.BetReturn{BetId: id(2), Area: area, Amount: 200, Returned: right}))
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.missBot != 1 {
				t.Fatalf("要一筆 bot 沒有的，得到 %+v", tt)
			}
		}},
		{"勝方和種子不符", func(b *book) {
			b.roundResult(&pb.RoundResult{RoundId: f.round, Seed: f.seed, Winner: pb.Area((int(f.outcome) % 3) + 1)})
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.mismatched != 1 {
				t.Fatalf("要一筆勝方不符，得到 %+v", tt)
			}
		}},
		{"種子和承諾不符", func(b *book) {
			other := newFixture(f.round, 77)
			b.roundResult(&pb.RoundResult{RoundId: f.round, Seed: other.seed, Winner: pb.Area(other.outcome)})
		}, func(t *testing.T, tt tally) {
			t.Helper()
			if tt.mismatched != 1 {
				t.Fatalf("要一筆承諾不符，得到 %+v", tt)
			}
		}},
		{"到最後都沒結算", func(b *book) { b.unsettled() }, func(t *testing.T, tt tally) {
			t.Helper()
			t.Helper()
			if tt.unverified != 1 {
				t.Fatalf("要一筆沒對到，得到 %+v", tt)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := opened(t, f, area, 200)
			c.run(b)
			c.check(t, b.t)
			if len(b.t.examples) == 0 {
				t.Fatal("要留例子")
			}
		})
	}
}

func TestBookReconnectGaps(t *testing.T) {
	f := newFixture("r1", 5)
	b := newBook("t")
	b.snapshot(&pb.TableSnapshot{RoundId: f.round, SeedCommit: f.commit, Balance: ledger.NewPlayerGrant})
	b.sent(&betRec{id: id(1), round: f.round, area: pb.Area_AREA_TIE, amount: 100})
	b.sent(&betRec{id: id(2), round: f.round, area: pb.Area_AREA_TIE, amount: 100})
	// 斷線：第一注被接受了（快照裡有），第二注沒送到（快照裡沒有）
	b.snapshot(&pb.TableSnapshot{
		RoundId: f.round, Balance: uint64(ledger.NewPlayerGrant) - 100,
		MyBets: []*pb.Bet{{BetId: id(1), Area: pb.Area_AREA_TIE, Amount: 100, State: pb.BetState_BET_STATE_ACCEPTED}},
	})
	clean(t, b)
	if b.t.gaps != 1 || len(b.pending) != 0 || len(b.accepted) != 1 {
		t.Fatalf("要補上一注、丟掉沒送到的：gaps=%d pending=%d accepted=%d", b.t.gaps, len(b.pending), len(b.accepted))
	}
}

func TestBookMaliciousDupIsIdempotent(t *testing.T) {
	f := newFixture("r1", 1)
	b := opened(t, f, pb.Area_AREA_PLAYER, 200)
	b.sent(&betRec{id: id(1), round: f.round, area: pb.Area_AREA_PLAYER, amount: 200, attack: AttackDupBetID})
	b.betAccepted(&pb.BetAccepted{RoundId: f.round, Bet: &pb.Bet{BetId: id(1), Area: pb.Area_AREA_PLAYER, Amount: 200}, Balance: uint64(ledger.NewPlayerGrant) - 200, Resent: true})
	clean(t, b)
	if b.t.mal.Rejected != 1 || b.t.mal.Accepted != 0 || b.perRound[f.round] != 1 {
		t.Fatalf("重送同一注要冪等：%+v perRound=%v", b.t.mal, b.perRound)
	}
	// 沒標重送、又扣了一次：惡意輸入被接受，餘額也對不上
	b.sent(&betRec{id: id(1), round: f.round, area: pb.Area_AREA_PLAYER, amount: 200, attack: AttackDupBetID})
	b.betAccepted(&pb.BetAccepted{RoundId: f.round, Bet: &pb.Bet{BetId: id(1), Area: pb.Area_AREA_PLAYER, Amount: 200}, Balance: uint64(ledger.NewPlayerGrant) - 400})
	if b.t.mal.Accepted != 1 {
		t.Fatalf("要記一筆被接受的惡意輸入：%+v", b.t.mal)
	}
}

func TestReconcileLog(t *testing.T) {
	log := strings.Join([]string{
		`not json`,
		`{"level":"INFO","msg":"一局結束","round_id":"r1","bets":3}`,
		`{"level":"INFO","msg":"一局結束","round_id":"r2","bets":2}`,
		`{"level":"INFO","msg":"一局結束","round_id":"r3","bets":1}`,
		`{"level":"INFO","msg":"一局結束","round_id":"r4","bets":0}`,
		`{"level":"INFO","msg":"一局結束","round_id":"r1","bets":0}`, // 同一局結束兩次：注數不變，仍是重複結算
		`{"level":"ERROR","msg":"扣款失敗","round_id":"r2"}`,
	}, "\n")
	r := &Result{Errors: map[string]int{}}
	open := func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(log)), nil }
	if err := reconcileLog(r, map[string]int{"r1": 3, "r2": 1, "r5": 1}, open); err != nil {
		t.Fatal(err)
	}
	// r1 對、但結束了兩次；r2 注數不同；r5 伺服器沒有；r3 伺服器多；r4 沒有注不算
	if r.Rows != 3 || r.Duplicates != 1 || r.Mismatched != 1 || r.MissingOnServer != 1 || r.MissingOnBot != 1 || r.Errors["server: 扣款失敗"] != 1 {
		t.Fatalf("對帳結果不對：%+v", r)
	}
}

// 規格 §5.4 第 1 步：驗算要拿下注前收到的承諾比。開局與快照都沒帶承諾的局，揭露的種子沒有東西可比，要記對不上，不能跳過。
func TestBookRequiresCommit(t *testing.T) {
	f := newFixture("r1", 4)
	for name, run := range map[string]func(b *book){
		"公開結果": func(b *book) {
			b.roundResult(&pb.RoundResult{RoundId: f.round, Seed: f.seed, Winner: pb.Area(f.outcome)})
		},
		"個人結算": func(b *book) { b.myResult(myResult(f, uint64(ledger.NewPlayerGrant))) },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBook("t")
			b.snapshot(&pb.TableSnapshot{RoundId: f.round, Balance: ledger.NewPlayerGrant}) // 沒帶承諾
			run(b)
			if b.t.mismatched != 1 || len(b.t.examples) != 1 || !strings.Contains(b.t.examples[0].What, "沒收到這一局的開局承諾") {
				t.Fatalf("沒收到承諾要記一筆對不上：%+v", b.t)
			}
		})
	}
	// 同一局的公開結果與個人結算都會驗種子：同一個問題只算一列、留一個例子
	b := newBook("t")
	b.snapshot(&pb.TableSnapshot{RoundId: f.round, Balance: ledger.NewPlayerGrant})
	b.roundResult(&pb.RoundResult{RoundId: f.round, Seed: f.seed, Winner: pb.Area(f.outcome)})
	b.myResult(myResult(f, uint64(ledger.NewPlayerGrant)))
	if b.t.mismatched != 1 || len(b.t.examples) != 1 {
		t.Fatalf("同一局兩條路都驗到沒有承諾，只算一列：%+v", b.t)
	}
}

// 連線沒斷卻沒收到接受回覆、直接在個人結算看到這一注：伺服器漏回了，記回覆遺失、判定不通過，不算補帳；這一注照常結算。
// 斷線重連後才看到的，才是補帳。
func TestBookLostReplyOnLiveConnection(t *testing.T) {
	f := newFixture("r1", 6)
	area := pb.Area_AREA_BANKER
	got := ret(t, area, 300, f.outcome)
	start := func() *book {
		b := newBook("t")
		b.connected()
		b.snapshot(&pb.TableSnapshot{RoundId: f.round, SeedCommit: f.commit, Balance: ledger.NewPlayerGrant})
		b.sent(&betRec{id: id(1), round: f.round, area: area, amount: 300})
		return b
	}
	settle := func(b *book) {
		b.myResult(myResult(f, uint64(ledger.NewPlayerGrant)-300+uint64(got), &pb.BetReturn{BetId: id(1), Area: area, Amount: 300, Returned: got}))
	}
	b := start()
	settle(b)
	// 列：開戶快照、這一注、結算後餘額
	if b.t.lost != 1 || b.t.gaps != 0 || b.t.mismatched != 0 || b.t.rows != 3 || len(b.t.examples) != 1 {
		t.Fatalf("同一條連線：要記一筆回覆遺失、不算補帳、照常結算：%+v", b.t)
	}
	r := &Result{Game: GameID, Errors: map[string]int{}}
	r.merge(&b.t)
	r.finish()
	if r.OK || r.LostReplies != 1 || !strings.Contains(r.Verdict, "回覆遺失") {
		t.Fatalf("回覆遺失要判定不通過：%s", r.Verdict)
	}

	b = start()
	b.connected() // 斷線重連：舊連線上被接受，回覆沒收到
	settle(b)
	if b.t.lost != 0 || b.t.gaps != 1 || b.t.mismatched != 0 {
		t.Fatalf("重連後才看到算補帳：%+v", b.t)
	}
}
