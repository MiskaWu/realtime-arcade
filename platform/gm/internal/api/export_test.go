package api

import (
	"crypto/sha256"
	"encoding/binary"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// SourceKeys 回每個來源的三張限流表（讀取、登入、寫入）目前的筆數。
func (a *API) SourceKeys() (reads, logins, writes int) {
	return a.reads.rate.Stats().Keys, a.logins.rate.Stats().Keys, a.writes.rate.Stats().Keys
}

// MaxSourceKeys 是每個來源的限流表的筆數上限。
const MaxSourceKeys = maxSourceKeys

// Gone 回答寫這筆紀錄的帳號算不算停用：算的話，它懸著的意圖由核准人接手。
func (a *API) Gone(r gm.Record) bool { return a.gone(r) }

// FillSessions 把有效的登入塞到上限，下一個登入就發不出權杖。
func (a *API) FillSessions(now time.Time) {
	a.sessions.mu.Lock()
	defer a.sessions.mu.Unlock()
	for i := uint64(0); len(a.sessions.m) < maxSessions; i++ {
		var k [sha256.Size]byte
		binary.BigEndian.PutUint64(k[:], i)
		a.sessions.m[k] = session{expires: now.Add(time.Hour)}
	}
}
