package main

import (
	"errors"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
)

// 驗收 m-drill D5：--drill-id 與 --cohort 一起給、而且有 MR_DRILL_KEY 才用演練登入；都沒給是訪客。
func TestLoginFunc(t *testing.T) {
	cli := &botclient.Client{Base: "http://127.0.0.1:1"}
	tests := []struct {
		name, drill, cohort, key string
		err                      error
	}{
		{"訪客", "", "", "", nil},
		{"訪客不看憑證", "", "", "k", nil},
		{"演練", "d1", "a", "k", nil},
		{"缺族群", "d1", "", "k", errDrillFlags},
		{"缺演練", "", "a", "k", errDrillFlags},
		{"缺憑證", "d1", "a", "", errDrillFlags},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := loginFunc(cli, tt.drill, tt.cohort, tt.key)
			if !errors.Is(err, tt.err) || (err == nil) != (f != nil) {
				t.Errorf("err = %v、有登入函式 %v，要 %v", err, f != nil, tt.err)
			}
		})
	}
}
