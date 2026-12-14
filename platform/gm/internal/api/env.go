package api

import "fmt"

// Env 是部署的環境（ADR-0005 決策 5），讀部署單元的 MR_STAGE：和營運後台同一個變數、同兩個值（裁決 D-2026-12-11-D-01），
// next 是預備站（本機開發也用它），prod 是正式站；沒設就當正式。
// 寫入與示範登入只在預備環境開；正式環境沒有任何設定能打開。零值的行為和正式相同。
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

// Writes 回報這個環境能不能寫入（gm.Policy.Writes 由它決定）。
func (e Env) Writes() bool { return e == EnvNext }

// Demo 回報這個環境有沒有示範登入。
func (e Env) Demo() bool { return e == EnvNext }
