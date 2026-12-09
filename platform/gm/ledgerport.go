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
	MaxPage         = 100       // 帳本明細一次最多幾筆
)

// 帳本回的錯誤，與 platform/ledger 同義。ErrLedgerInsufficient 與 ErrLedgerLimit 是這個交易鍵的確定結果：
// 同樣的內容重送回同一個錯誤，之後餘額夠了也不會晚一步生效。ErrLedgerInvalid 不留紀錄。其他錯誤代表結果不明。
var (
	ErrLedgerInvalid      = errors.New("帳本：交易內容不合規定")
	ErrLedgerKeyConflict  = errors.New("帳本：同一個交易鍵已經有內容不同的交易")
	ErrLedgerInsufficient = errors.New("帳本：餘額不足")
	ErrLedgerLimit        = errors.New("帳本：超過帳本上限")
)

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
}

// Ledger 是一款遊戲的帳本。GM 依 Policy.Games 每款遊戲接一本（Deps.Ledgers）。
type Ledger interface {
	// Post 原子地記一筆交易；語意見 platform/ledger 的 Ledger.Post。
	Post(ctx context.Context, tx Tx) error
	// Balance 是帳戶的餘額；沒用過的帳戶是 0。
	Balance(ctx context.Context, a Account) (int64, error)
	// History 列出帳戶序號大於 after 的明細，照序號遞增，最多 limit 筆（1 到 MaxPage）；參數不合（CheckPage）回 ErrLedgerInvalid。
	History(ctx context.Context, a Account, after int64, limit int) ([]Line, error)
}

// Line 是帳戶明細的一列，與 platform/ledger 相同。
type Line struct {
	Seq     int64 // 帳本內的序號：一筆生效的交易一號，從 1 起、只增，跨帳戶共用（同一筆交易的各列同號）
	Key     string
	Amount  int64
	Balance int64 // 記完這筆之後的餘額
	Note    string
	At      time.Time
}

// CheckPage 檢查明細查詢的參數：after 不為負、limit 在 1 到 MaxPage。
func CheckPage(after int64, limit int) error {
	if after < 0 || limit < 1 || limit > MaxPage {
		return fmt.Errorf("明細從 %d 之後、一頁 %d 筆：%w", after, limit, ErrLedgerInvalid)
	}
	return nil
}
