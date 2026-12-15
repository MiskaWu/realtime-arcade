package gm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 這個檔是 GM 對帳本的要求，形狀照 platform/ledger（平台線 #89）：每款遊戲一本帳、複式記帳、依交易鍵冪等、
// 系統帳戶以 sys/ 開頭、一般帳戶不為負。那邊合併後，這裡的型別與錯誤改成它的別名，memstore 的帳本替身刪掉，
// 改用它的記憶體轉接器；GM 的測試照舊。介面只放 GM 用到的方法。

// 帳本的上限，與 platform/ledger 相同。
const (
	MaxLedgerAmount = 1<<53 - 1 // 單筆分錄與任何帳戶餘額的絕對值上限
	MaxNoteBytes    = 500       // 交易附註的上限（位元組）；GM 把原因寫進附註，所以原因也受這個限制
)

// 帳本回的錯誤，與 platform/ledger 同義。ErrLedgerInsufficient 與 ErrLedgerLimit 是這個交易鍵的確定結果：
// 同樣的內容重送回同一個錯誤，之後餘額夠了也不會晚一步生效。ErrLedgerInvalid 不留紀錄。其他錯誤代表結果不明。
var (
	ErrLedgerInvalid      = errors.New("帳本：交易內容不合規定")
	ErrLedgerKeyConflict  = errors.New("帳本：同一個交易鍵已經有內容不同的交易")
	ErrLedgerInsufficient = errors.New("帳本：餘額不足")
	ErrLedgerLimit        = errors.New("帳本：超過帳本上限")
)

// 遊戲自己的帳本（經 svclink 呼叫，ADR-0006）才有的錯誤。ErrLedgerNoAccount 與 ErrLedgerCap 和上面兩個一樣是這個交易鍵的確定結果；
// ErrLedgerTargetChanged 不是：遊戲在套用之前就拒絕了這次，但第一次送出時有沒有套用仍然不知道（ADR-0005 決策 3）。
var (
	ErrLedgerNoAccount     = errors.New("帳本：遊戲沒有這位玩家")
	ErrLedgerCap           = errors.New("帳本：超過遊戲自己的調整上限") // ADR-0006 決策 6：單筆或一段時間內的總額
	ErrLedgerTargetChanged = errors.New("帳本：遊戲換了位子或重開過")
)

// Pinner 是分位子的帳本（遊戲有兩個位子、各一本記憶體帳本，ADR-0006 決策 7）另外要實作的方法。
// 服務寫意圖之前呼叫 Pin 取得「這次寫哪個位子」的標記，和意圖一起寫進稽核紀錄；之後記帳（含延後重送）都把同一個標記放在 Tx.Pin，
// 帳本只寫到那個位子，對不上回 ErrLedgerTargetChanged，不改送別的位子。標記是轉接器自己的編碼，服務只負責留著、原樣帶回去。
// 不分位子的帳本（記憶體替身、單一資料庫）不實作它，標記是空的。
type Pinner interface {
	// Pin 回現在要寫的位子標記（1 到 MaxPinBytes 個可見 ASCII 字元）。連不上遊戲時回錯誤，服務不寫任何紀錄。
	Pin(ctx context.Context) (string, error)
}

// MaxPinBytes 是位子標記的長度上限。
const MaxPinBytes = 256

func validPin(s string) bool {
	if s == "" || len(s) > MaxPinBytes {
		return false
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// Account 是帳本裡的帳戶。以 sys/ 開頭的是系統帳戶，餘額可以為負；其他帳戶（玩家錢包）不得為負。
type Account string

const systemPrefix = "sys/"

// SystemAccount 是名為 name 的系統帳戶。
func SystemAccount(name string) Account { return Account(systemPrefix + name) }

// IsSystem 回報是不是系統帳戶。
func (a Account) IsSystem() bool { return strings.HasPrefix(string(a), systemPrefix) }

// AdjustAccount 是每款遊戲的帳本裡記 GM 調整的系統帳戶：給玩家的積分從它出、扣回的積分進它。
var AdjustAccount = SystemAccount("gm-adjust")

const playerPrefix = "player/"

// PlayerAccount 是玩家的錢包帳戶 player/<玩家>。命名與老虎機的結算相同；改用 platform/ledger 的遊戲要用同一個命名，GM 的調整才會進到玩家看得到的錢包。
// 玩家識別碼不合格式（ValidID：含「/」、空白等）回 ErrInvalid；建出來的帳戶一定不是系統帳戶，玩家識別碼怎麼取都冒用不了 sys/ 開頭的帳戶。
func PlayerAccount(p PlayerID) (Account, error) {
	if !ValidID(string(p)) {
		return "", fmt.Errorf("玩家 %q：%w", p, ErrInvalid)
	}
	a := Account(playerPrefix + string(p))
	if a.IsSystem() { // 前綴是 player/，不會發生；留著讓這條保證不依賴前綴的寫法
		return "", fmt.Errorf("玩家 %q 的帳戶 %q 是系統帳戶：%w", p, a, ErrInvalid)
	}
	return a, nil
}

// Player 讀回玩家錢包帳戶的玩家；不是 PlayerAccount 建得出來的帳戶（系統帳戶、格式不對）回 false。
// 遊戲帳本的轉接器用它把分錄換回遊戲認得的玩家識別碼。
func (a Account) Player() (PlayerID, bool) {
	p, ok := strings.CutPrefix(string(a), playerPrefix)
	if !ok || !ValidID(p) {
		return "", false
	}
	return PlayerID(p), true
}

// Entry 是一筆分錄：正數入帳、負數出帳。
type Entry struct {
	Account Account
	Amount  int64
}

// Tx 是一筆交易。內容是 Key、Entries、Note；At 是發生時間，不算內容。
type Tx struct {
	Key     string // GM 寫的是 gm/<指令或申請的編號>
	Entries []Entry
	Note    string // GM 寫的是調整的原因
	At      time.Time
	Pin     string // 分位子的帳本（Pinner）：意圖裡的位子標記，只寫到那個位子；其他帳本是空的。不算內容
}

// Ledger 是一款遊戲的帳本。GM 依 Policy.Games 每款遊戲接一本（Deps.Ledgers）。
type Ledger interface {
	// Post 原子地記一筆交易；語意見 platform/ledger 的 Ledger.Post。
	Post(ctx context.Context, tx Tx) error
	// Balance 是帳戶的餘額；沒用過的帳戶是 0。遊戲自己的帳本不認得這位玩家時回 ErrLedgerNoAccount。
	Balance(ctx context.Context, a Account) (int64, error)
}
