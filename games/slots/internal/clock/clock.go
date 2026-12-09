// Package clock 是全專案唯一碰真實時間的地方（forbidigo 禁止其他地方呼叫 time.Now／Sleep）。
// 待遷移：從 games/memory-rush/internal/clock 複製，platform/runtime 交付後改用它。
// 測試用 testing/synctest 時，bubble 會替換 time 套件的時間來源，所以 Real 也能在假時鐘下運作。
package clock

import "time"

// Clock 是可注入的時間來源。
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) *time.Ticker
	NewTimer(d time.Duration) *time.Timer
}

// Real 使用 time 套件。
type Real struct{}

// Now 回傳現在時間。
func (Real) Now() time.Time { return time.Now() } //nolint:forbidigo // 唯一的真實時鐘

// NewTicker 建立 ticker。
func (Real) NewTicker(d time.Duration) *time.Ticker { return time.NewTicker(d) }

// NewTimer 建立 timer。
func (Real) NewTimer(d time.Duration) *time.Timer { return time.NewTimer(d) }
