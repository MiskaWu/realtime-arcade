package api

import "fmt"

// Env 是部署的環境（ADR-0005 決策 5），讀部署單元的 MR_STAGE：和營運後台同一個變數、同兩個值（裁決 D-2026-12-11-D-01），
// next 是預備站（本機開發也用它），prod 是正式站；沒設就當正式。
// 兩個環境的示範登入與寫入都開；正式站只有示範身分（DemoOnly），沒有任何設定能讓它收正式帳號或接遊戲。零值的行為和正式相同。
type Env string

// 認得的環境。
const (
	EnvNext Env = "next"
	EnvProd Env = "prod"
)

// ParseEnv 讀環境的設定值；空字串是正式，其他不認得的值報錯，不猜。
func ParseEnv(s string) (Env, error) {
	switch Env(s) {
	case "":
		return EnvProd, nil
	case EnvNext, EnvProd:
		return Env(s), nil
	default:
		return "", fmt.Errorf("環境 %q：只認 next、prod：%w", s, ErrConfig)
	}
}

// DemoOnly 回報這個環境是不是只有示範身分（ADR-0005 決策 5）：正式帳號登入不存在、設定了正式帳號或接遊戲就起不來。
func (e Env) DemoOnly() bool { return e != EnvNext }
