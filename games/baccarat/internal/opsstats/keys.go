package opsstats

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"strings"
)

// MinKeyBytes 是一把營運金鑰最少的位元組數（SPEC §2：至少 32 位元組的隨機值）。
const MinKeyBytes = 32

// Keys 是可接受的營運金鑰：目前與上一把，輪替時兩把並存（SPEC §2）。
// 比較前先把兩邊做成固定長度的 HMAC，再以固定時間比較，長度與內容都不會從耗時洩漏。零值不接受任何東西。
type Keys struct {
	mac  []byte // 每個行程各自的隨機 HMAC 金鑰：只用來把兩邊做成固定長度
	sums [][sha256.Size]byte
}

// NewKeys 建立一組；空的金鑰略過。
func NewKeys(keys ...[]byte) *Keys {
	k := &Keys{mac: make([]byte, sha256.Size)}
	_, _ = rand.Read(k.mac) // crypto/rand.Read 不會回傳錯誤（Go 1.24 起失敗即當機）
	for _, key := range keys {
		if len(key) > 0 {
			k.sums = append(k.sums, k.sum([]byte(key)))
		}
	}
	return k
}

// Empty 回報這一組是不是沒有任何金鑰。
func (k *Keys) Empty() bool { return k == nil || len(k.sums) == 0 }

func (k *Keys) sum(b []byte) [sha256.Size]byte {
	m := hmac.New(sha256.New, k.mac)
	m.Write(b)
	var out [sha256.Size]byte
	copy(out[:], m.Sum(nil))
	return out
}

// Match 回報 presented 是不是其中一把。每一把都比完，不在第一個相符時提早結束。
func (k *Keys) Match(presented string) bool {
	if k.Empty() || presented == "" {
		return false
	}
	got := k.sum([]byte(presented))
	ok := 0
	for _, want := range k.sums {
		ok |= subtle.ConstantTimeCompare(got[:], want[:])
	}
	return ok == 1
}

// bearer 解析 Authorization 標頭，回傳其中的營運金鑰；格式不對回 false。
func bearer(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return header[len(prefix):], true
}
