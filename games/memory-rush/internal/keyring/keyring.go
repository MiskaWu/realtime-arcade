// Package keyring 比對 `Authorization: Bearer` 帶來的秘密：統計端點的營運金鑰（platform/opsmetrics/SPEC.md §2）。同時收「目前」與「上一把」，輪替時兩把並存。
// 比較前先把兩邊做成固定長度的 HMAC，再以固定時間比較，長度與內容都不會從耗時洩漏。
// 和 games/slots/internal/keyring 同一份（遊戲之間不得互相 import）；待遷移：platform/opsmetrics 的 HTTP 外殼交付後兩款都改用它。
package keyring

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"strings"
)

// MinBytes 是一把金鑰最少的位元組數（SPEC §2：至少 32 位元組的隨機值）。
const MinBytes = 32

// Ring 是一組可接受的秘密。零值不接受任何東西。
type Ring struct {
	mac  []byte // 每個行程各自的隨機 HMAC 金鑰：只用來把兩邊做成固定長度
	sums [][sha256.Size]byte
}

// New 建立一組；空的秘密略過。
func New(keys ...[]byte) *Ring {
	r := &Ring{mac: make([]byte, sha256.Size)}
	_, _ = rand.Read(r.mac) // crypto/rand.Read 不會回傳錯誤（Go 1.24 起失敗即當機）
	for _, k := range keys {
		if len(k) > 0 {
			r.sums = append(r.sums, r.sum([]byte(k)))
		}
	}
	return r
}

// Empty 回報這一組是不是沒有任何秘密（功能沒開）。
func (r *Ring) Empty() bool { return r == nil || len(r.sums) == 0 }

func (r *Ring) sum(b []byte) [sha256.Size]byte {
	m := hmac.New(sha256.New, r.mac)
	m.Write(b)
	var out [sha256.Size]byte
	copy(out[:], m.Sum(nil))
	return out
}

// Match 回報 presented 是不是其中一把。每一把都比完，不在第一個相符時提早結束。
func (r *Ring) Match(presented string) bool {
	if r.Empty() || presented == "" {
		return false
	}
	got := r.sum([]byte(presented))
	ok := 0
	for _, want := range r.sums {
		ok |= subtle.ConstantTimeCompare(got[:], want[:])
	}
	return ok == 1
}

// Bearer 從 Authorization 標頭取出秘密；格式不對回 false。
func Bearer(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return header[len(prefix):], true
}
