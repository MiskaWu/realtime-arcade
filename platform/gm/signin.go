package gm

import (
	"context"
	"fmt"
	"time"
)

// ActionSignIn 是正式帳號登入，只出現在稽核紀錄裡。不在權限表上：能用的帳號都能登入，不是哪個角色能做的事，
// 所以也不能當成指令送進來。
const ActionSignIn Action = "account.signin"

// SignIn 把一次通過驗證的正式帳號登入寫進稽核紀錄，回這個帳號上一次登入的時間（沒有紀錄就是零值）。
// 寫不進去時回錯，由登入那一層決定放不放行；上一次的時間只要讀得到就照樣回。編號由服務產生，不重送。
// 示範身分人人可登，不記也沒有「上次」（ErrInvalid）。
func (s *Service) SignIn(ctx context.Context, a Actor) (time.Time, error) {
	if a.Demo || !ValidID(string(a.ID)) {
		return time.Time{}, fmt.Errorf("記 %q 的登入：%w", a.ID, ErrInvalid)
	}
	if err := CheckRoles(a.Roles); err != nil {
		return time.Time{}, fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrInvalid, err)
	}
	// 只列這個帳號的登入：列整份會把每一筆都複製一份，三類都滿（1.8 萬筆）時一次約 8 MiB。
	rs, err := s.audit.List(ctx, Filter{Actor: a.ID, Action: ActionSignIn})
	if err != nil {
		return time.Time{}, fmt.Errorf("查 %s 上次登入：%w", a.ID, err)
	}
	var last time.Time
	if n := len(rs); n > 0 {
		last = rs[n-1].At
	}
	now := s.clock.Now().UTC().Truncate(time.Microsecond)
	rec := Record{At: now, Actor: a.ID, Roles: a.Roles, Command: newID("signin"), Action: ActionSignIn, Outcome: OutcomeDone}
	if _, err := s.audit.Append(ctx, rec); err != nil {
		return last, fmt.Errorf("寫 %s 登入的稽核紀錄：%w", a.ID, err)
	}
	return last, nil
}
