// Package fair 是老虎機的可驗算（docs/spec/game-rules.md §4、§9）：承諾、金鑰、亂數，開一局，以及事後驗算一局。
// 伺服器開獎與玩家驗算走同一個 Play，兩邊不可能分岔。
// 計數器式 PRF 待 platform/fairness 交付後改用它；承諾與金鑰的格式是本遊戲自己的。
package fair

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

const (
	// MaxNonce 是一個種子期的最後一個序號。
	MaxNonce = 1<<48 - 1

	commitLabel   = "slots/commit/v1"
	keyLabel      = "slots/v1"
	streamReel    = 1 // PRF 的 stream；其他值保留
	maxClientSeed = 64
)

// 輸入的錯誤。
var (
	ErrClientSeed = errors.New("玩家種子要是 1 到 64 個 [0-9A-Za-z_-] 字元")
	ErrNonce      = errors.New("序號超過上限")
)

// Seed 是伺服器種子。揭露之前不得離開伺服器。
type Seed [32]byte

// Commit 是種子期的承諾，涵蓋伺服器能影響結果的全部選擇：種子、版本雜湊與 rules_version。
func Commit(server Seed, versionHash [32]byte, rulesVersion uint32) [32]byte {
	b := make([]byte, 0, len(commitLabel)+32+32+4)
	b = append(b, commitLabel...)
	b = append(b, server[:]...)
	b = append(b, versionHash[:]...)
	b = binary.BigEndian.AppendUint32(b, rulesVersion)
	return sha256.Sum256(b)
}

// Key 是種子期的金鑰 K。
type Key [32]byte

// NewKey 以兩邊的種子算這一期的金鑰；玩家種子的格式不合就是 ErrClientSeed。
func NewKey(server Seed, client string) (Key, error) {
	if len(client) < 1 || len(client) > maxClientSeed {
		return Key{}, fmt.Errorf("長度 %d: %w", len(client), ErrClientSeed)
	}
	for i := range len(client) {
		c := client[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && c != '_' && c != '-' {
			return Key{}, fmt.Errorf("第 %d 個字元 %q: %w", i+1, c, ErrClientSeed)
		}
	}
	b := make([]byte, 0, len(keyLabel)+32+maxClientSeed)
	b = append(b, keyLabel...)
	b = append(b, server[:]...)
	b = append(b, client...)
	return sha256.Sum256(b), nil
}

// Stream 是一局的亂數序列，實作 sim.Source。
type Stream struct {
	key  Key
	base uint64 // nonce × 2^16
}

// Stream 是第 nonce 局的亂數序列。
func (k Key) Stream(nonce uint64) (Stream, error) {
	if nonce > MaxNonce {
		return Stream{}, fmt.Errorf("序號 %d: %w", nonce, ErrNonce)
	}
	return Stream{key: k, base: nonce << 16}, nil
}

// Uint64 是這一局的第 draw 個亂數：大端 uint64( SHA-256( K ‖ stream ‖ counter )[0..8] )。
func (s Stream) Uint64(draw uint16) uint64 {
	var b [41]byte
	copy(b[:32], s.key[:])
	b[32] = streamReel
	binary.BigEndian.PutUint64(b[33:], s.base+uint64(draw))
	sum := sha256.Sum256(b[:])
	return binary.BigEndian.Uint64(sum[:8])
}

// Input 是一局的輸入（伺服器種子除外）。
type Input struct {
	ClientSeed string
	Nonce      uint64
	LineBet    int64
}

// Round 是一局可以驗算的內容。不含伺服器種子，可以整份給玩家看。
type Round struct {
	Input
	TitleID      string
	VersionID    string
	VersionHash  [32]byte
	RulesVersion uint32
	Commit       [32]byte
	Stops        []int
	Window       []string // 停輪當下的符號 id：第 1 輪由上到下，再第 2 輪…
	Wins         []Win    // 基本局的贏分（含 scatter 那一筆；鎖定重轉的收集與滿盤獎也在這裡）
	Values       []int64  // 鎖定重轉觸發時每格的面額（線注倍數，與盤面對齊、空格 0）；沒有觸發時是 nil（game-rules §9.2）
	Subs         []Sub    // 免費遊戲或鎖定重轉的每一轉；都沒有時是空的（game-rules §9.1、§9.2）
	TotalBet     int64    // 線數 × 線注
	TotalWin     int64    // 基本局加全部子局
}

// Sub 是追加流程的一轉：免費遊戲有停點、盤面與贏分；鎖定重轉只有這一轉結束時每格的面額。沒有的欄位是空的（停點與面額是 nil，盤面與贏分是長度 0）。
type Sub struct {
	Index  int // 轉次，1 起
	Stops  []int
	Window []string
	Wins   []Win   // 贏分已乘上免費遊戲的倍數
	Values []int64 // 每格的面額（線注倍數），與盤面對齊、空格 0
}

// Win 是一條中獎線。
type Win struct {
	Line       int // 線號，1 起；路數與 scatter 的贏分是 0
	Symbol     string
	Count      int
	Multiplier int64 // 線注倍數
	Amount     int64 // 倍數 × 線注
}

// Play 開一局：算金鑰、抽停點、判獎，並算出這個種子期的承諾。
func Play(m *sim.Machine, server Seed, in Input) (Round, error) {
	key, err := NewKey(server, in.ClientSeed)
	if err != nil {
		return Round{}, err
	}
	stream, err := key.Stream(in.Nonce)
	if err != nil {
		return Round{}, err
	}
	res, err := m.Spin(stream, in.LineBet)
	if err != nil {
		return Round{}, fmt.Errorf("開獎: %w", err)
	}
	t := m.Title()
	r := Round{
		Input:        in,
		TitleID:      t.ID,
		VersionID:    m.Version(),
		VersionHash:  m.Hash(),
		RulesVersion: sim.RulesVersion,
		Commit:       Commit(server, m.Hash(), sim.RulesVersion),
		Stops:        res.Stops,
		Window:       symbolIDs(t, res.Window),
		Wins:         wins(t, res.Wins),
		Values:       res.Values,
		TotalBet:     res.TotalBet,
		TotalWin:     res.TotalWin,
	}
	for i, s := range res.Subs {
		r.Subs = append(r.Subs, Sub{Index: i + 1, Stops: s.Stops, Window: symbolIDs(t, s.Window), Wins: wins(t, s.Wins), Values: s.Values})
	}
	return r, nil
}

func symbolIDs(t *sim.Title, window []sim.Symbol) []string {
	out := make([]string, len(window))
	for i, s := range window {
		out[i] = t.Symbols[s].ID
	}
	return out
}

func wins(t *sim.Title, ws []sim.Win) []Win {
	out := make([]Win, len(ws))
	for i, w := range ws {
		out[i] = Win{Line: w.Line, Symbol: t.Symbols[w.Symbol].ID, Count: w.Count, Multiplier: w.Multiplier, Amount: w.Amount}
	}
	return out
}
