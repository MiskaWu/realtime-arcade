package settle

import (
	"errors"
	"testing"
)

// 審查建議：種子期的版本不在這次載入的清單裡（例如換版重啟後資料還在），開獎要回錯誤，不能當機。
// 經由公開介面到不了這裡（下注的檢查會先回版本已更換），所以直接測開獎。
func TestPlayWithAnUnloadedVersionIsAnError(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(100))
	acc := Account{Balance: OpeningGrant, Active: &Epoch{ID: 1, ClientSeed: "client", Version: Version{ID: "gone"}}}
	_, err := w.play(acc, SpinRequest{RoundID: rid(1), Title: "test", LineBet: 1}, w.clock())
	if !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("err = %v，要是 ErrUnknownVersion", err)
	}
}
