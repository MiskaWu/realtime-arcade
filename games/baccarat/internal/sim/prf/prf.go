// Package prf 是 game-rules §5.1 的計數器式 PRF。每一次抽樣只由 (seed, stream, counter) 決定。
//
// 待遷移：platform/fairness 還不存在，本檔從搶記憶體的 internal/sim/prf 複製（遊戲之間不得 import，憲法第 13 條）；
// 模組交付後改用它並刪掉這個套件（scripts/platform-modules.tsv 的 fairness 列會要求）。
package prf

import (
	"crypto/sha256"
	"encoding/binary"
	"math/bits"
)

// Seed 是一局的種子（32 位元組）。
type Seed [32]byte

// PRF = 大端 uint64( SHA-256( seed ‖ stream ‖ counter[8, 大端] )[0..8] )。
func PRF(seed *Seed, stream byte, counter uint64) uint64 {
	var buf [41]byte
	copy(buf[:32], seed[:])
	buf[32] = stream
	binary.BigEndian.PutUint64(buf[33:], counter)
	sum := sha256.Sum256(buf[:])
	return binary.BigEndian.Uint64(sum[:8])
}

// Uniform 回傳 (u × n) 的高 64 位元，即 [0, n) 的均勻抽樣。
func Uniform(u, n uint64) uint64 {
	hi, _ := bits.Mul64(u, n)
	return hi
}

// Commit 是開局承諾 sha256(seed)。
func Commit(seed *Seed) [32]byte { return sha256.Sum256(seed[:]) }
