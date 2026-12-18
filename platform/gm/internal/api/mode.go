package api

import "fmt"

// Mode 是這一份 GM 收哪一種身分（ADR-0007 第 4 題定案乙：正式與示範分成兩份服務；驗收 g-gm-split-modes），讀部署單元的 MR_GM_MODE。
// official 只收正式帳號：示範人物與示範登入不存在。demo 只收示範身分：沒有正式帳號、遊戲的位址與正式的稽核紀錄，設定了就起不來。
// 空的是分兩份之前的做法，兩種身分在同一份裡、靠規則分開；兩份都部署好之後（ADR-0007 B5）連同那些規則一起拆掉。
// 和 Env.DemoOnly 是兩件事：DemoOnly 是正式站還不收正式帳號（ADR-0007 C2 才拿掉），Mode 是這一份服務收哪一種。
type Mode string

// 認得的模式。
const (
	ModeBoth     Mode = ""
	ModeOfficial Mode = "official"
	ModeDemo     Mode = "demo"
)

// ParseMode 讀模式的設定值；空字串是兩種並存，其他不認得的值報錯，不猜。
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case ModeBoth, ModeOfficial, ModeDemo:
		return m, nil
	default:
		return "", fmt.Errorf("模式 %q：只認 official、demo，沒設是兩種並存：%w", s, ErrConfig)
	}
}

// Demo 是這一份收不收示範身分（GET /v1/demo/personas、POST /v1/demo/sessions 存在）。
func (m Mode) Demo() bool { return m != ModeOfficial }

// Official 是這一份收不收正式帳號（POST /v1/sessions；還要環境收、有設定帳號）。
func (m Mode) Official() bool { return m != ModeDemo }
