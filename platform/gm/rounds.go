package gm

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// 這個檔是 GM 對各款遊戲局紀錄的要求：遊戲那一側實作 Rounds，GM 查玩家時列出最近的局與驗算連結。
// 遊戲還沒有實作（需求交給協調線）；memstore 有替身，契約測試在 gmtest.RunRounds。

// MaxRounds 是一次最多列幾局：老虎機第一版每位玩家只留最近 50 局（slots game-rules §9）。
const MaxRounds = 50

// maxLinkBytes 是驗算連結的長度上限。
const maxLinkBytes = 2048

// Round 是一局的摘要，各款遊戲把自己的局紀錄轉成這個形狀。
type Round struct {
	ID      string    // 遊戲的局號
	At      time.Time // 結算時間
	Version string    // 這一局用的 RTP 版本；沒有版本的遊戲留空
	Bet     int64     // 總押注
	Win     int64     // 總贏分
	Balance int64     // 結算後的餘額
	Verify  string    // 驗算連結：同站的路徑（/ 開頭）或 https 網址；還不能驗算（例如種子還沒揭露）時留空
}

// Rounds 是一款遊戲的局紀錄。GM 依 Policy.Games 每款遊戲接一份（Deps.Rounds）。
type Rounds interface {
	// Recent 列出玩家最近的局，新的在前，最多 limit 筆（1 到 MaxRounds）；limit 不合回 ErrInvalid。沒玩過的玩家回空的。
	Recent(ctx context.Context, p PlayerID, limit int) ([]Round, error)
}

// SafeLink 回報驗算連結能不能放進 GM 頁面：同站的路徑（/ 開頭），或有主機、沒有帳密的 https 網址。
// 其他一律不能：javascript:、data:、http:、// 開頭的別站網址、含反斜線（瀏覽器把 /\ 當成 //）、空白、控制字元與格式字元、超過 2048 位元組。
// 連結來自遊戲，GM 不信任它：ViewPlayer 把不能的清成空的，頁面也就不會出現能執行指令碼或帶去別站的連結。
func SafeLink(s string) bool {
	if s == "" || len(s) > maxLinkBytes || strings.ContainsAny(s, " \\") || strings.ContainsFunc(s, invisible) {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//")
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}
