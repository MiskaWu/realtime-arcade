// Package ids 產生不可猜的識別碼與種子（crypto/rand；全專案禁止 math/rand）。
// 待遷移：從 games/memory-rush/internal/ids 複製，platform/session 交付後改用它。
package ids

import (
	"crypto/rand"
	"fmt"
)

// UUID 回傳 RFC 9562 第 4 版 UUID 字串。
func UUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read 不會回傳錯誤（Go 1.24 起失敗即當機）
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Seed32 回傳 32 位元組的種子。
func Seed32() [32]byte {
	var s [32]byte
	_, _ = rand.Read(s[:])
	return s
}
