// Package prf 是 game-rules §6 的計數器式 PRF。每一次抽樣只由 (seed, stream, counter) 決定。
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

// PPM 是 Uniform(u, 1_000_000)。
func PPM(u uint64) uint64 { return Uniform(u, 1_000_000) }

// Commit 是開局承諾 sha256(seed)。
func Commit(seed *Seed) [32]byte { return sha256.Sum256(seed[:]) }
