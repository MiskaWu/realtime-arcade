package gm

import (
	"errors"
	"fmt"
)

// 呼叫端的錯：沒有寫稽核紀錄，指令編號也沒有用掉，改好之後可以用同一個編號再送。
var (
	ErrInvalid     = errors.New("指令的內容不合規定")
	ErrKeyConflict = errors.New("同一個指令編號已經有內容不同的指令")
)

// 指令被拒：新的指令被拒時寫進稽核紀錄、用掉指令編號，同一個編號再送回同一個錯；對映的代碼見 codes。
// 例外是 ErrWritesDisabled 回在重送懸著的意圖時：那次不寫紀錄，錯誤另外帶 ErrIntentHeld（審查 G-1、G-2）。
var (
	ErrForbidden       = errors.New("這個帳號的角色不能做這個動作")
	ErrWritesDisabled  = errors.New("這個環境關閉了寫入") // 重送懸著的意圖時也回它，但不寫紀錄：意圖留到寫入打開再完成
	ErrSelfApproval    = errors.New("不能決定自己提出的申請")
	ErrInsufficient    = errors.New("玩家的積分不夠扣")
	ErrNoRequest       = errors.New("沒有這筆申請")
	ErrNotPending      = errors.New("這筆申請已經決定過了")
	ErrExpired         = errors.New("這筆申請已經過了有效期限")
	ErrBalanceLimit    = errors.New("調整之後的餘額會超過帳本的上限")
	ErrGameUnavailable = errors.New("這款遊戲已經不在設定裡")
	ErrNoPlayer        = errors.New("這款遊戲沒有這位玩家")
	ErrGameCap         = errors.New("超過遊戲自己的調整上限")       // ADR-0006 決策 6：遊戲不信 GM 已經檢查過，自己再擋一道
	ErrDemoGame        = errors.New("示範身分不能動接上真帳本的遊戲")   // 示範登入人人可用（Policy.NoDemo）
	ErrDemoRequest     = errors.New("正式帳號不能決定示範身分提出的申請") // 示範提出者人人可登，雙人核准要兩個真的人
	ErrNotAdjustable   = errors.New("這款遊戲沒有跨局的積分可以調整")   // Policy.NoPoints（ADR-0005 決策 11）
	ErrNotApplied      = errors.New("查過遊戲那邊的帳，這筆沒有生效")   // 查帳結案寫下的（ADR-0005 決策 12）
)

// 查局紀錄的錯（ADR-0005 決策 11）：都沒有寫稽核紀錄，或寫了查詢紀錄之後遊戲那邊回的。
var (
	ErrNoLookup      = errors.New("這款遊戲沒有接上局紀錄查詢")       // 沒有轉接器：清單沒宣告 matches、沒設埠，或正式環境
	ErrMatchNotFound = errors.New("這位玩家沒有坐這一局，或那一局太舊")   // 遊戲回的
	ErrMatchesBusy   = errors.New("遊戲那邊的查詢到了同時數或每小時的上限") // 遊戲回的；稍後再查
)

// ErrGameUnreachable 是連不上遊戲：寫意圖之前取不到位子標記（Pinner）。沒有寫稽核紀錄、指令編號沒用掉，稍後用同一個編號再送。
var ErrGameUnreachable = errors.New("連不上遊戲，這次沒有寫任何紀錄")

// ErrTargetChanged 是意圖留著、結果不明，交給人：遊戲換了位子或重開過，在套用之前拒絕了這次，但第一次送出時有沒有套用仍然不知道
// （ADR-0005 決策 3）。不寫結果、不改送別的位子；同一個編號重送回同一個錯，直到有人查過遊戲那邊的帳。
var ErrTargetChanged = errors.New("遊戲換了位子或重開過，這筆調整有沒有生效要人查")

// ErrIntentHeld 和 ErrWritesDisabled 一起回：這個編號有懸著的意圖，寫入打開後用同一個編號重送就會完成。
// 沒有它的 ErrWritesDisabled 是新的指令被拒，同一個編號重送永遠回同一個錯，要改用新的編號。
var ErrIntentHeld = errors.New("意圖留著，寫入打開後用同一個編號重送就會完成")

// 儲存端的錯。
var (
	ErrDuplicateCommand = errors.New("這個指令編號已經有稽核紀錄")
	ErrStale            = errors.New("判斷之後有別的紀錄先寫進來") // Audit.Append 帶了 Seq：沒有附加，重新讀、重新判斷
	ErrCorrupt          = errors.New("稽核紀錄壞了")
	ErrStoreFull        = errors.New("紀錄到了筆數上限") // 新的指令與交易不收：記憶體版重新部署後清空，檔案版要人換新檔（README「稽核紀錄存在哪裡」）
)

// Code 是被拒的原因寫進稽核紀錄時的代碼。
type Code string

// codes 是代碼與錯誤的對照：寫紀錄時由錯誤查代碼，重送時由代碼查回同一個錯誤。
var codes = [...]struct {
	code Code
	err  error
}{
	{"forbidden", ErrForbidden},
	{"writes_disabled", ErrWritesDisabled},
	{"self_approval", ErrSelfApproval},
	{"insufficient", ErrInsufficient},
	{"no_request", ErrNoRequest},
	{"not_pending", ErrNotPending},
	{"expired", ErrExpired},
	{"balance_limit", ErrBalanceLimit},
	{"game_unavailable", ErrGameUnavailable},
	{"no_player", ErrNoPlayer},
	{"game_cap", ErrGameCap},
	{"demo_game", ErrDemoGame},
	{"demo_request", ErrDemoRequest},
	{"not_adjustable", ErrNotAdjustable},
	{"not_applied", ErrNotApplied},
}

// Codes 是所有拒絕原因的代碼（副本），照對照表的順序；畫面靠它確認每個代碼都有名稱。
func Codes() []Code {
	out := make([]Code, 0, len(codes))
	for _, c := range codes {
		out = append(out, c.code)
	}
	return out
}

// codeOf 是錯誤的代碼；不在對照表上的錯誤沒有代碼。
func codeOf(err error) (Code, bool) {
	for _, c := range codes {
		if errors.Is(err, c.err) {
			return c.code, true
		}
	}
	return "", false
}

// errOf 是代碼對映的錯誤；不認得的代碼代表紀錄壞了。
func errOf(c Code) error {
	for _, e := range codes {
		if e.code == c {
			return e.err
		}
	}
	return fmt.Errorf("不認得的代碼 %q：%w", c, ErrCorrupt)
}
