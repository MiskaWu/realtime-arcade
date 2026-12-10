package api

import "fmt"

// Env 是部署的環境（ADR-0005 決策 5）：只認本機、預備、正式三種，沒設就當正式。
// 寫入與示範登入只在本機與預備環境開；正式環境沒有任何設定能打開。零值的行為和正式相同。
type Env string

// 認得的環境。
const (
	EnvLocal   Env = "local"
	EnvStaging Env = "staging"
	EnvProd    Env = "prod"
)

// ParseEnv 讀環境的設定值；空字串是正式，其他不認得的值報錯，不猜。
func ParseEnv(s string) (Env, error) {
	switch Env(s) {
	case "":
		return EnvProd, nil
	case EnvLocal, EnvStaging, EnvProd:
		return Env(s), nil
	default:
		return "", fmt.Errorf("環境 %q：只認 local、staging、prod：%w", s, ErrConfig)
	}
}

// Writes 回報這個環境能不能寫入（gm.Policy.Writes 由它決定）。
func (e Env) Writes() bool { return e == EnvLocal || e == EnvStaging }

// Demo 回報這個環境有沒有示範登入。
func (e Env) Demo() bool { return e == EnvLocal || e == EnvStaging }
