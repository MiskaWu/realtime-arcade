package api

import "fmt"

// Mode 是這一份 GM 收哪一種身分（ADR-0007 第 4 題定案乙：正式與示範分成兩份服務；驗收 g-gm-split-modes、b-gm-demo-service），
// 讀 MR_GM_MODE。official 只收正式帳號：示範人物與示範登入不存在。demo 只收示範身分：沒有正式帳號、遊戲的位址與正式的稽核紀錄，
// 設定了就起不來；部署成自己的服務 gm-demo（platform/gm-demo）。
// 零值 ModeBoth 是分兩份之前的做法，兩種身分在同一份裡、靠規則分開：設定值寫 both 才是它，B5 上線之後連同那些規則一起拆掉。
// 和 Env.DemoOnly 是兩件事：DemoOnly 是正式站還不收正式帳號（ADR-0007 C2 才拿掉），Mode 是這一份服務收哪一種。
type Mode string

// 認得的模式。
const (
	ModeBoth     Mode = ""
	ModeOfficial Mode = "official"
	ModeDemo     Mode = "demo"
)

// ParseMode 讀模式的設定值（MR_GM_MODE）：沒設或空字串是只正式（ADR-0007 B5 起的預設），both 是兩種並存，
// 其他不認得的值報錯，不猜。
func ParseMode(s string) (Mode, error) {
	switch s {
	case "", string(ModeOfficial):
		return ModeOfficial, nil
	case string(ModeDemo):
		return ModeDemo, nil
	case "both":
		return ModeBoth, nil
	default:
		return "", fmt.Errorf("模式 %q：只認 official（沒設也是）、demo、both：%w", s, ErrConfig)
	}
}

// known 是認不認得這個模式的值（Config 的檢查用；零值是兩種並存）。
func (m Mode) known() bool {
	switch m {
	case ModeBoth, ModeOfficial, ModeDemo:
		return true
	default:
		return false
	}
}

// Demo 是這一份收不收示範身分（GET /v1/demo/personas、POST /v1/demo/sessions 存在）。
func (m Mode) Demo() bool { return m != ModeOfficial }

// Official 是這一份收不收正式帳號（POST /v1/sessions；還要環境收、有設定帳號）。
func (m Mode) Official() bool { return m != ModeDemo }

// Base 是這一份的網址前綴（edge 剝掉它再轉進來）：示範那一份是自己的服務 gm-demo，在 /gm-demo/；其他在 /gm/
// （ADR-0007 第 4 題乙、B5；驗收 b-gm-demo-service DS3）。頁面上的連結、腳本打的 API 與直接連服務時剝掉的前綴都照它，前綴只寫在這裡。
func (m Mode) Base() string {
	if m == ModeDemo {
		return "/gm-demo/"
	}
	return "/gm/"
}
