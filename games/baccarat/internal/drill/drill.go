// Package drill 是演練 bot 的身分（platform/opsmetrics/SPEC.md §3）：bot 身分只能由演練憑證取得，公開的訪客登入永遠是真人。
//
// 三個玩家維度（真人或 bot、演練編號、bot 族群）編在伺服器簽發的玩家編號裡：`bot.<演練>.<族群>.<UUID>`。
// 玩家編號是憑證的 sub，有簽章、用戶端改不了；訪客的玩家編號是 UUID，不會以 `bot.` 開頭，所以拿不到 bot 身分。
// 和老虎機（games/slots/internal/drill）同一個編法，後台與演練工具看到的格式一致。
// 待遷移：platform/session 的憑證帶上三個玩家維度（SPEC §10 的 P 列）後改讀憑證的宣告。
package drill

import (
	"errors"
	"regexp"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
)

// prefix 是演練 bot 玩家編號的開頭；UUID 只有十六進位與連字號，不會撞到。
const prefix = "bot."

// idPattern 是演練編號與族群的格式（SPEC §3）：不含句點，所以玩家編號切得開。
var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// ErrInvalid 代表演練編號或族群的格式不對。
var ErrInvalid = errors.New("演練編號或族群的格式不對")

// Tags 是一位玩家的三個玩家維度。真人的 Bot 是 false、兩個字串是空的。
type Tags struct {
	Bot    bool
	Drill  string
	Cohort string
}

// Valid 回報 s 是不是合格的演練編號或族群。
func Valid(s string) bool { return idPattern.MatchString(s) }

// NewPlayer 產生一個演練 bot 的玩家編號。兩個值都必填：演練 bot 一定屬於某次演練、某個族群。
func NewPlayer(drillID, cohort string) (string, error) {
	if !Valid(drillID) || !Valid(cohort) {
		return "", ErrInvalid
	}
	return prefix + drillID + "." + cohort + "." + ids.UUID(), nil
}

// Of 從玩家編號取出三個玩家維度；不是合格的演練編號一律當成真人。
func Of(player string) Tags {
	rest, ok := strings.CutPrefix(player, prefix)
	if !ok {
		return Tags{}
	}
	parts := strings.Split(rest, ".")
	if len(parts) != 3 || !Valid(parts[0]) || !Valid(parts[1]) || parts[2] == "" {
		return Tags{}
	}
	return Tags{Bot: true, Drill: parts[0], Cohort: parts[1]}
}
