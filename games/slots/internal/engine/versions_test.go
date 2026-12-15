package engine_test

import (
	"encoding/hex"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// pinned 是每一款每一個版本的版本雜湊（款式 → 版本 → 雜湊）。數字本身由各款的雜湊測試對照規格核對。
// 版本一上線就會出現在局紀錄，驗算要用紀錄上的雜湊取回當時的資料，所以已登記的列只能新增：
// 改資料一定改到雜湊，要改就開新版本；新款或新版本上線前在這裡加一列。
var pinned = map[string]map[string]string{
	"neon-orchard": neonHashes,
	"neon-quarry":  quarryHashes,
	"neon-geode":   geodeHashes,
	"neon-glacier": glacierHashes,
	"neon-hive":    hiveHashes,
}

// RULES.md「已出現在局紀錄的版本資料不刪、不改」：資料檔裡每一款的每一個版本都登記過、雜湊相同；登記過的都還載入得到。
func TestVersionsArePinned(t *testing.T) {
	t.Parallel()
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	loaded := make(map[string]map[string]string)
	for _, tl := range cat.Titles() {
		loaded[tl.Model.ID] = make(map[string]string)
		for _, v := range tl.Versions {
			loaded[tl.Model.ID][v.ID] = hex.EncodeToString(v.Hash[:])
		}
	}
	for title, versions := range loaded {
		if pinned[title] == nil {
			t.Errorf("款式 %s 沒有登記版本雜湊；上線前在 pinned 加一列", title)
			continue
		}
		for id, got := range versions {
			switch want, ok := pinned[title][id]; {
			case !ok:
				t.Errorf("%s 的版本 %s 沒有登記；上線前在 pinned 加一列", title, id)
			case got != want:
				t.Errorf("%s 的版本 %s 資料改了：雜湊 %s，登記的是 %s；要改就開新版本", title, id, got, want)
			}
		}
	}
	for title, versions := range pinned {
		for id := range versions {
			if _, ok := loaded[title][id]; !ok {
				t.Errorf("登記過的 %s 版本 %s 載入不到；已上線的版本不得刪", title, id)
			}
		}
	}
}
