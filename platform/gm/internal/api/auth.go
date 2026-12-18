package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// SessionTTL 是一次登入的有效時間；不延長，過了就要重新登入。
const SessionTTL = 30 * time.Minute

// maxSessions 是同時有效的登入數上限：示範登入不用密碼，數量要有上界，記憶體才不會被灌爆。
const maxSessions = 10_000

// errBusy 是登入數到了上限。
var errBusy = errors.New("同時登入的人太多")

// persona 是一位示範人物：預備與本機環境的登入頁每個角色一顆「以○○身分進入」。
// 每位是不同的帳號（ID 不同），換身分就是換人；提出的人不能決定自己的申請在示範模式下照樣成立（驗收 G2）。
// 帳號以 demo- 開頭，稽核紀錄另外標成示範（gm.Actor.Demo），冒充不了正式帳號。
type persona struct {
	key  string
	id   gm.OperatorID
	name string
	role gm.Role
}

var personas = [...]persona{
	{"viewer", "demo-an", "小安", gm.RoleViewer},
	{"support", "demo-zhe", "阿哲", gm.RoleSupport},
	{"operator", "demo-mia", "Mia", gm.RoleOperator},
	{"approver", "demo-zhou", "老周", gm.RoleApprover},
}

// nameOf 是帳號在畫面上的名字：正式帳號照設定（停用的也照樣顯示），示範人物照上表；不認得的帳號沒有名字（畫面顯示帳號本身）。
func (a *API) nameOf(id gm.OperatorID) string {
	if acc, ok := a.accounts[id]; ok {
		return acc.Name
	}
	for _, p := range personas {
		if p.id == id {
			return p.name
		}
	}
	return ""
}

// session 是一次登入。
type session struct {
	actor       gm.Actor
	name        string
	expires     time.Time
	lastSignIn  time.Time // 正式帳號這一次之前的登入；沒有紀錄是零值
	signInsFull bool      // 這一次登入沒記進稽核紀錄（登入的紀錄到了上限）：lastSignIn 不是真的上一次
}

// sessions 是有效的登入。權杖只存雜湊（ADR-0005 決策 6）：記憶體被讀走也拿不到能用的權杖。
type sessions struct {
	mu sync.Mutex
	m  map[[sha256.Size]byte]session
}

func newSessions() *sessions { return &sessions{m: map[[sha256.Size]byte]session{}} }

// issue 發一個新的權杖：32 位元組的亂數，base64url 編碼。
func (s *sessions) issue(rnd io.Reader, sess session, now time.Time) (string, error) {
	var raw [32]byte
	if _, err := io.ReadFull(rnd, raw[:]); err != nil {
		return "", fmt.Errorf("產生權杖：%w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(raw[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.m) >= maxSessions {
		for k, v := range s.m {
			if !now.Before(v.expires) {
				delete(s.m, k)
			}
		}
	}
	if len(s.m) >= maxSessions {
		return "", errBusy
	}
	s.m[sha256.Sum256([]byte(tok))] = sess
	return tok, nil
}

// lookup 找權杖對應的登入；過期的順手刪掉。
func (s *sessions) lookup(tok string, now time.Time) (session, bool) {
	k := sha256.Sum256([]byte(tok))
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.m[k]
	if ok && !now.Before(sess.expires) {
		delete(s.m, k)
		return session{}, false
	}
	return sess, ok
}

func (s *sessions) revoke(tok string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, sha256.Sum256([]byte(tok)))
}

// bearer 取出 Authorization 標頭的權杖。只認這個標頭：不認 cookie（所以沒有跨站請求偽造），也不認網址參數（會進日誌）。
func bearer(r *http.Request) (string, bool) {
	h := r.Header.Values("Authorization")
	if len(h) != 1 {
		return "", false
	}
	tok, ok := strings.CutPrefix(h[0], "Bearer ")
	return tok, ok && tok != "" && len(tok) <= 128
}
