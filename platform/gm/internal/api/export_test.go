package api

import "github.com/MiskaWu/realtime-arcade/platform/gm"

// SourceKeys 回每個來源的三張限流表（讀取、登入、寫入）目前的筆數。
func (a *API) SourceKeys() (reads, logins, writes int) {
	return a.reads.rate.Stats().Keys, a.logins.rate.Stats().Keys, a.writes.rate.Stats().Keys
}

// MaxSourceKeys 是每個來源的限流表的筆數上限。
const MaxSourceKeys = maxSourceKeys

// Gone 回答寫這筆紀錄的帳號算不算停用：算的話，它懸著的意圖由核准人接手。
func (a *API) Gone(r gm.Record) bool { return a.gone(r) }
