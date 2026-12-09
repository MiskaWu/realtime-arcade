// Package ledger 是積分帳本的連接埠：複式記帳、只增不改、同一個交易鍵只有一個結果、玩家帳戶餘額不為負。
//
// 只有遊戲內積分（憲法第 12 條）。帳本只記帳；哪些帳戶之間可以互記（例如不讓玩家之間移動積分）由使用者那一層決定。
// 轉接器（記憶體、之後的 PostgreSQL）跑同一組契約測試 ledgertest.Run。
package ledger

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 上限。MaxAmount 也是任何帳戶餘額的絕對值上限：前端以 number 重算時不失真（2^53 以內）。
const (
	MaxAmount     = 1<<53 - 1
	MaxEntries    = 16
	MaxKeyBytes   = 200 // 交易鍵與帳戶名稱
	MaxNoteBytes  = 500
	MaxPage       = 100 // History 一次最多幾筆
	systemPrefix  = "sys/"
	minEntryCount = 2
)

// 錯誤。ErrInsufficient 與 ErrLimit 是這個交易鍵的確定結果：同樣的內容重送，回同一個錯誤。
// ErrInvalid 不留紀錄（呼叫端寫錯，改了可以用同一個鍵再送）。其他錯誤（例如逾時）代表結果不明，以同一個鍵重送。
var (
	ErrInvalid      = errors.New("交易內容不合規定")
	ErrKeyConflict  = errors.New("同一個交易鍵已經有內容不同的交易")
	ErrInsufficient = errors.New("餘額不足")
	ErrLimit        = errors.New("超過帳本上限")
	ErrNotFound     = errors.New("沒有這筆交易")
)

// Account 是帳戶。以 "sys/" 開頭的是系統帳戶（發行、莊家、GM 調整），餘額可以為負；其他帳戶（玩家錢包、託管）不得為負。
type Account string

// System 是名為 name 的系統帳戶。
func System(name string) Account { return Account(systemPrefix + name) }

// IsSystem 回報是不是系統帳戶。
func (a Account) IsSystem() bool { return strings.HasPrefix(string(a), systemPrefix) }

// Entry 是一筆分錄：正數入帳、負數出帳。
type Entry struct {
	Account Account
	Amount  int64
}

// Tx 是一筆交易。內容是 Key、Entries、Note；At 是呼叫端給的發生時間，不算內容（重送時時間不同仍算同一筆）。
type Tx struct {
	Key     string
	Entries []Entry
	Note    string // 例如 GM 調整的原因；隨交易保存、不可改
	At      time.Time
}

// Line 是帳戶明細的一列。
type Line struct {
	Seq     int64 // 帳本內的序號：從 1 起、只增，跨帳戶共用
	Key     string
	Amount  int64
	Balance int64 // 記完這筆之後的餘額
	Note    string
	At      time.Time
}

// Ledger 是帳本的連接埠。每一個寫入都是原子的；可以同時從多個 goroutine 呼叫。
type Ledger interface {
	// Post 記一筆交易。新的鍵：全部分錄一起生效，或回 ErrInsufficient、ErrLimit 而完全沒有效果。
	// 用過的鍵：內容相同回第一次的結果（nil 或同一個錯誤），內容不同回 ErrKeyConflict。內容不合規定回 ErrInvalid。
	Post(ctx context.Context, tx Tx) error
	// Balance 是帳戶的餘額；沒用過的帳戶是 0。
	Balance(ctx context.Context, a Account) (int64, error)
	// Get 依交易鍵讀回已生效的交易（分錄依帳戶排序）；沒有生效的鍵回 ErrNotFound。
	Get(ctx context.Context, key string) (Tx, error)
	// History 列出帳戶序號大於 after 的明細，照序號遞增，最多 limit 筆（1 到 MaxPage）。
	History(ctx context.Context, a Account, after int64, limit int) ([]Line, error)
}

// Normalize 檢查交易本身（不看帳），回傳正規化的副本：分錄依帳戶排序。各轉接器在 Post 開頭呼叫，判準才會一致。
func Normalize(tx Tx) (Tx, error) {
	if !validName(tx.Key) || len(tx.Note) > MaxNoteBytes || !utf8.ValidString(tx.Note) {
		return Tx{}, ErrInvalid
	}
	if len(tx.Entries) < minEntryCount || len(tx.Entries) > MaxEntries {
		return Tx{}, ErrInvalid
	}
	out := tx
	out.Entries = slices.Clone(tx.Entries)
	slices.SortFunc(out.Entries, func(a, b Entry) int { return cmp.Compare(a.Account, b.Account) })
	var sum int64
	for i, e := range out.Entries {
		if !validName(string(e.Account)) || e.Amount == 0 || e.Amount > MaxAmount || e.Amount < -MaxAmount {
			return Tx{}, ErrInvalid
		}
		if i > 0 && out.Entries[i-1].Account == e.Account {
			return Tx{}, ErrInvalid
		}
		sum += e.Amount // 最多 16 筆、每筆 2^53 以內，不會溢位
	}
	if sum != 0 {
		return Tx{}, ErrInvalid
	}
	return out, nil
}

// SameContent 回報兩筆正規化過的交易內容是否相同（不看 At）。
func SameContent(a, b Tx) bool {
	return a.Key == b.Key && a.Note == b.Note && slices.Equal(a.Entries, b.Entries)
}

// CheckPage 檢查 History 的參數。
func CheckPage(after int64, limit int) error {
	if after < 0 || limit < 1 || limit > MaxPage {
		return ErrInvalid
	}
	return nil
}

func validName(s string) bool {
	if s == "" || len(s) > MaxKeyBytes || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}
