package session

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNameRunes 是顯示名稱的長度上限（字元數）。
const MaxNameRunes = 16

// DisplayName 整理玩家自己取的名字：去掉不合法的 UTF-8、控制字元與格式字元、前後空白，截到 MaxNameRunes 個字。
// 整理完是空的就用訪客名 Guest-NNNN，NNNN 是 n 的末四位；n 由呼叫端給（遊戲的安全亂數），這裡不碰亂數來源。
func DisplayName(raw string, n uint64) string {
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "")
	}
	s := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, raw)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxNameRunes {
		s = strings.TrimSpace(string([]rune(s)[:MaxNameRunes]))
	}
	if s == "" {
		return fmt.Sprintf("Guest-%04d", n%10000)
	}
	return s
}
