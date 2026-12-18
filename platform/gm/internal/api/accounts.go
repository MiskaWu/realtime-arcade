package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Account 是一個正式帳號（ADR-0005 決策 6）：部署注入。金鑰本身不進設定，只放它的 SHA-256；
// 登入時送帳號與金鑰，服務算雜湊比對，換一個 SessionTTL 的權杖。停用與輪替都是改設定、重新部署：
// 登入只存在記憶體，重新部署之後舊的權杖全部失效。
type Account struct {
	ID        gm.OperatorID
	Name      string
	Roles     []gm.Role
	KeySHA256 [sha256.Size]byte
	Disabled  bool // 停用：登不進來；名字照樣用來顯示稽核紀錄
}

// KeyBytes 是金鑰的亂數位元組數；base64url 不補等號是 43 個字。
const KeyBytes = 32

// maxNameRunes 是帳號名字的字數上限。
const maxNameRunes = 40

// accountPattern 是正式帳號的格式：小寫英數與連字號。比指令編號窄：不含冒號與點，記進日誌與稽核紀錄時不會和分隔符號混在一起。
var accountPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// demoPrefix 是示範人物的帳號前綴；正式帳號不能用，稽核紀錄裡一眼分得出來。
const demoPrefix = "demo-"

// checkAccounts 在建 API 時檢查帳號設定：格式、重複、角色組合（gm.CheckRoles）、名字。
// 正式環境不收：正式站只有示範身分（ADR-0005 決策 5），正式的登入方式另開 ADR（決策 6）。
func checkAccounts(env Env, list []Account) error {
	if len(list) == 0 {
		return nil
	}
	if env.DemoOnly() {
		return fmt.Errorf("環境 %q 不收正式帳號：%w", env, ErrConfig)
	}
	ids := make(map[gm.OperatorID]bool, len(list))
	keys := make(map[[sha256.Size]byte]bool, len(list))
	for _, a := range list {
		reason := ""
		switch {
		case !accountPattern.MatchString(string(a.ID)) || strings.HasPrefix(string(a.ID), demoPrefix):
			reason = "帳號格式不對或用了示範前綴"
		case ids[a.ID]:
			reason = "帳號重複"
		case a.KeySHA256 == [sha256.Size]byte{} || keys[a.KeySHA256]:
			reason = "金鑰雜湊是空的或和別的帳號相同"
		case !validName(a.Name):
			reason = "名字是空的、太長或含控制字元"
		case len(a.Roles) == 0:
			reason = "沒有角色"
		}
		if reason != "" {
			return fmt.Errorf("帳號 %q %s：%w", a.ID, reason, ErrConfig)
		}
		if err := gm.CheckRoles(a.Roles); err != nil {
			return fmt.Errorf("帳號 %q：%w：%w", a.ID, ErrConfig, err)
		}
		ids[a.ID], keys[a.KeySHA256] = true, true
	}
	return nil
}

func validName(s string) bool {
	n := utf8.RuneCountInString(s)
	return utf8.ValidString(s) && n > 0 && n <= maxNameRunes && strings.TrimSpace(s) == s &&
		!strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) })
}

// verify 比對帳號與金鑰。帳號不存在、停用、金鑰格式不對或不符一律回 false，不分原因；
// 不論帳號存不存在都算一次雜湊、比一次，回應時間分不出帳號存不存在。
func (a *API) verify(id gm.OperatorID, key string) (Account, bool) {
	raw, decErr := base64.RawURLEncoding.DecodeString(key)
	sum := sha256.Sum256([]byte(key))
	acc, found := a.accounts[id]
	match := subtle.ConstantTimeCompare(sum[:], acc.KeySHA256[:]) == 1
	if decErr != nil || len(raw) != KeyBytes || !found || acc.Disabled || !match {
		return Account{}, false
	}
	return acc, true
}

// signIn 以正式帳號登入：送帳號與金鑰，換一個 SessionTTL 的權杖。限流和示範登入共用每個來源的額度。
// 沒設正式帳號的環境沒有這條路由（404），和正式環境的示範登入一樣。
// 通過驗證就先寫一筆稽核紀錄再發權杖：寫不進去就不登入（503，和查局紀錄同一個原則）。例外是登入的紀錄到了筆數上限：
// 擋下會讓誰都進不來看發生什麼事，所以照常登入、記一行 Error，這一次登入只留在日誌。
func (a *API) signIn(w http.ResponseWriter, r *http.Request, c caller) {
	if len(a.accounts) == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if a.limitedSource(w, a.logins, c.ip) {
		return
	}
	var body struct {
		Account string `json:"account"`
		Key     string `json:"key"`
	}
	if !a.decode(w, r, &body) {
		return
	}
	acc, ok := a.verify(gm.OperatorID(body.Account), body.Key)
	if !ok {
		logged := body.Account
		if !accountPattern.MatchString(logged) {
			logged = "（格式不對）"
		}
		a.log.WarnContext(r.Context(), "正式帳號登入失敗", "account", logged, "ip", c.ip.String())
		fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	who := gm.Actor{ID: acc.ID, Roles: acc.Roles}
	last, err := a.cfg.Service.SignIn(r.Context(), who)
	full := errors.Is(err, gm.ErrStoreFull)
	if err != nil {
		a.log.ErrorContext(r.Context(), "登入寫不進稽核紀錄", "account", string(acc.ID), "ip", c.ip.String(), "err", err)
		if !full {
			failRetry(w, http.StatusServiceUnavailable, "unavailable", true)
			return
		}
	}
	if err := a.issue(w, session{actor: who, name: acc.Name, lastSignIn: last, signInsFull: full}); err != nil {
		// 稽核紀錄上已經有這次登入（滿了的除外），日誌要說得出它為什麼沒進來
		level := slog.LevelError
		if errors.Is(err, errBusy) {
			level = slog.LevelWarn
		}
		a.log.Log(r.Context(), level, "正式帳號登入發不出權杖", "account", string(acc.ID), "ip", c.ip.String(), "err", err)
		return
	}
	a.log.InfoContext(r.Context(), "正式帳號登入", "account", string(acc.ID), "ip", c.ip.String())
}
