package main

import (
	"errors"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
)

// 驗收 D6：--drill-id 與 --cohort 要一起給，演練憑證只從環境變數 MR_DRILL_KEY 讀；三個都沒給是訪客登入。
func TestDrillFlags(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		id, cohort, key string
		want            *botclient.Drill
		err             error
	}{
		{"", "", "", nil, nil},
		{"", "", "k", nil, nil}, // 只有環境變數：照樣是訪客登入
		{"d1", "a", "k", &botclient.Drill{Key: "k", ID: "d1", Cohort: "a"}, nil},
		{"d1", "", "k", nil, errDrill},
		{"", "a", "k", nil, errDrill},
		{"d1", "a", "", nil, errDrill},
	} {
		got, err := drillOf(c.id, c.cohort, c.key)
		if !errors.Is(err, c.err) || (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("drillOf(%q, %q, 有憑證 %v) = %+v, %v；要 %+v, %v", c.id, c.cohort, c.key != "", got, err, c.want, c.err)
		}
	}
}
