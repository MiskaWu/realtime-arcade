package wsconn

import (
	"encoding/hex"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// plainGolden 是 plainRound 在加子局欄位之前（main 2657b8e 的 encode.go 與 game.pb.go）的確定性編碼。
const plainGolden = "0a2436663163326230652d386433612d346335652d396630302d313132323333343435353636120c6e656f6e2d6f7263686172641a520a057274703936120532342f32351a40303130323033303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030302001200528323240303930383037303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303030303a106162636465663031323334353637383940f5354a0503110016095205534556454e5203424152520547524150455205534556454e5203424152520547524150455205534556454e520457494c4452054c454d4f4e5205534556454e5203424152520547524150455205534556454e5203424152520547524150455a1008011205534556454e1805206428f4035a0d0804120342415218032004281460880468e80770be0b7880f6c78db033"

// plainRound 是沒有子局的局（第一款的形狀）；欄位都填上，編碼才涵蓋每一個舊欄位。
func plainRound() *settle.Round {
	return &settle.Round{
		ID: "6f1c2b0e-8d3a-4c5e-9f00-112233445566", Title: "neon-orchard",
		Version: settle.Version{ID: "rtp96", RTP: "24/25", Combo: settle.Combo{Hash: [32]byte{1, 2, 3}, Rules: 1}},
		LineBet: 5, TotalBet: 50, EpochID: 7, Commit: [32]byte{9, 8, 7}, ClientSeed: "abcdef0123456789", Nonce: 6901,
		Stops:    []int{3, 17, 0, 22, 9},
		Window:   []string{"SEVEN", "BAR", "GRAPE", "SEVEN", "BAR", "GRAPE", "SEVEN", "WILD", "LEMON", "SEVEN", "BAR", "GRAPE", "SEVEN", "BAR", "GRAPE"},
		Wins:     []settle.Win{{Line: 1, Symbol: "SEVEN", Count: 5, Multiplier: 100, Amount: 500}, {Line: 4, Symbol: "BAR", Count: 3, Multiplier: 4, Amount: 20}},
		TotalWin: 520, BalanceBefore: 1000, BalanceAfter: 1470, At: time.UnixMilli(1765260000000),
	}
}

func marshal(tb testing.TB, m proto.Message) []byte {
	tb.Helper()
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// engine.md §10 第 2 項的向後相容：沒有子局的局（第一款的每一局）編出來的位元組和加欄位之前完全相同；
// 舊的位元組用新的定義也解得回同一局。
func TestPlainRoundBytesUnchanged(t *testing.T) {
	t.Parallel()
	golden, err := hex.DecodeString(plainGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got := marshal(t, round(plainRound())); !slices.Equal(got, golden) {
		t.Fatalf("沒有子局的局編碼變了：\n%x\n應為\n%x", got, golden)
	}
	var decoded pb.Round
	if err := proto.Unmarshal(golden, &decoded); err != nil || !proto.Equal(&decoded, round(plainRound())) {
		t.Fatalf("舊的位元組解不回同一局：%v\n%v", err, &decoded)
	}
}

// 有子局的局，拿掉 free_spins（欄位 16）的紀錄之後就是同一局沒有子局的位元組：
// 舊的用戶端把欄位 16 當成不認得的欄位略過，看到的其他欄位完全相同。
func TestOldClientSeesSameFields(t *testing.T) {
	t.Parallel()
	r := plainRound()
	r.Subs = maxSubs(2)
	b := marshal(t, round(r))
	var rest []byte
	seen := 0
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			t.Fatal(protowire.ParseError(n))
		}
		m := protowire.ConsumeFieldValue(num, typ, b[n:])
		if m < 0 {
			t.Fatal(protowire.ParseError(m))
		}
		if num == 16 {
			seen++
		} else {
			rest = append(rest, b[:n+m]...)
		}
		b = b[n+m:]
	}
	golden, _ := hex.DecodeString(plainGolden)
	if seen != 2 || !slices.Equal(rest, golden) {
		t.Fatalf("欄位 16 有 %d 筆；拿掉之後和沒有子局的位元組不同", seen)
	}
}

// maxSubs 是第二款最大的免費遊戲：每一轉 5×3 盤面、每個一般符號都中 5 連（路數每個符號一筆，第二款有 8 種一般符號），
// 符號 id 用最長的，贏分用付得出的最大數字。
func maxSubs(n int) []settle.Sub {
	symbols := []string{"DIAMOND", "RUBY", "EMERALD", "SAPPHIRE", "ACE", "KING", "QUEEN", "JACK"}
	subs := make([]settle.Sub, n)
	for i := range subs {
		window := make([]string, 15)
		for j := range window {
			window[j] = "SAPPHIRE"
		}
		wins := make([]settle.Win, len(symbols))
		for j, s := range symbols {
			wins[j] = settle.Win{Symbol: s, Count: 5, Multiplier: 1 << 40, Amount: 1 << 44}
		}
		subs[i] = settle.Sub{Index: i + 1, Stops: []int{35, 35, 35, 35, 35}, Window: window, Wins: wins}
	}
	return subs
}

// maxRound 是最大的一局：25 轉免費遊戲（觸發 5 個 CART），共 26 個盤面；基本局也是最多的贏分筆數加 scatter。
func maxRound() *settle.Round {
	r := plainRound()
	r.Title = "neon-quarry"
	r.Stops = []int{35, 35, 35, 35, 35}
	base := maxSubs(1)[0]
	base.Wins = append(base.Wins, settle.Win{Symbol: "CART", Count: 5, Multiplier: 1 << 40, Amount: 1 << 44})
	r.Window, r.Wins = base.Window, base.Wins
	r.Subs = maxSubs(25)
	r.TotalWin, r.BalanceBefore, r.BalanceAfter = 1<<50, 1<<50, 1<<51
	return r
}

// maxGeodeRound 是第三款最大的一局：鎖定重轉最多 respins × (格數 − trigger + 1) = 3 × 10 = 30 轉（engine.md §5.6），
// 每一轉 15 格都帶面額；基本局每個一般符號都中 5 連，另加收集與滿盤獎兩筆。面額與贏分用付得出的最大數字。
func maxGeodeRound() *settle.Round {
	r := plainRound()
	r.Title = "neon-geode"
	r.Stops = []int{35, 35, 35, 35, 35}
	values := func() []int64 {
		v := make([]int64, 15)
		for i := range v {
			v[i] = 1 << 40
		}
		return v
	}
	r.Window = make([]string, 15)
	for i := range r.Window {
		r.Window[i] = "STALACTITE"
	}
	for _, s := range []string{"FOSSIL", "BAT", "MUSHROOM", "STALACTITE", "ACE", "KING", "QUEEN", "JACK"} {
		r.Wins = append(r.Wins, settle.Win{Symbol: s, Count: 5, Multiplier: 1 << 40, Amount: 1 << 44})
	}
	r.Wins = append(r.Wins, settle.Win{Symbol: "CLUSTER", Count: 15, Multiplier: 1 << 40, Amount: 1 << 44}, settle.Win{Symbol: "CLUSTER", Count: 15, Multiplier: 1 << 40, Amount: 1 << 44})
	r.Values = values()
	for i := range 30 {
		r.Subs = append(r.Subs, settle.Sub{Index: i + 1, Values: values()})
	}
	r.TotalWin, r.BalanceBefore, r.BalanceAfter = 1<<50, 1<<50, 1<<51
	return r
}

// 資源（D-2026-12-09-S2-01 決定 3）：每一款最大的一局與紀錄頁上限筆數時的訊息大小。
// 數字寫進 PR；紀錄頁要放得進 MaxServerMessage（用戶端的讀取上限照它設），之後欄位變多會在這裡被看見。
func TestMaxMessageSizes(t *testing.T) {
	t.Parallel()
	plain := len(marshal(t, &pb.ServerMessage{Payload: &pb.ServerMessage_SpinResult{SpinResult: &pb.SpinResult{Round: round(plainRound())}}}))
	t.Logf("一般局 %d 位元組", plain)
	for name, max := range map[string]func() *settle.Round{"第二款（25 轉免費遊戲）": maxRound, "第三款（30 轉鎖定重轉）": maxGeodeRound} {
		one := len(marshal(t, &pb.ServerMessage{Payload: &pb.ServerMessage_SpinResult{SpinResult: &pb.SpinResult{Round: round(max())}}}))
		page := &pb.HistoryPage{}
		for range settle.MaxHistory {
			page.Entries = append(page.Entries, &pb.HistoryEntry{Round: round(max()), Acked: true, ServerSeed: hexOf([32]byte{1})})
		}
		all := len(marshal(t, &pb.ServerMessage{Payload: &pb.ServerMessage_HistoryPage{HistoryPage: page}}))
		t.Logf("%s：最大的一局 %d 位元組；紀錄頁 %d 局都是最大局 %d 位元組", name, one, settle.MaxHistory, all)
		if one > 16<<10 || all > MaxServerMessage {
			t.Errorf("%s：最大的一局 %d、紀錄頁 %d 位元組，超過 16 KiB／%d", name, one, all, MaxServerMessage)
		}
	}
}
