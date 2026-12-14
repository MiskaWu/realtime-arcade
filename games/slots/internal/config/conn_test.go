package config

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// 驗收 CS2：每來源的連線上限（game-rules §16，platform/sourcelimit）：預設是正式值（README 建議值「百家樂、老虎機」那欄）；
// L3、L4、壓測與演練的用戶端都從同一個位址連，要能調高（同 MR_GUEST_PER_MIN）；區塊的不得大於全站的；生效的值印在啟動日誌。
func TestConnLimits(t *testing.T) {
	t.Parallel()
	prod := ConnLimits{PerSource: 4, Pending: 1024, MaxSources: 512, BlockPending: 128, BlockSources: 64}
	env := func(kv ...string) func(string) (string, bool) {
		m := map[string]string{"MR_TEST_MODE": "1"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	for _, c := range []struct {
		name   string
		lookup func(string) (string, bool)
		want   ConnLimits
		err    error
	}{
		{"預設是正式值", env(), prod, nil},
		{
			"全部調高", env("MR_CONN_PER_SOURCE", "100000", "MR_CONN_PENDING", "90000", "MR_CONN_MAX_SOURCES", "80000",
				"MR_CONN_BLOCK_PENDING", "70000", "MR_CONN_BLOCK_SOURCES", "60000"),
			ConnLimits{PerSource: 100000, Pending: 90000, MaxSources: 80000, BlockPending: 70000, BlockSources: 60000},
			nil,
		},
		{"零不合法", env("MR_CONN_PER_SOURCE", "0"), ConnLimits{}, ErrInvalid},
		{"負數不合法", env("MR_CONN_PENDING", "-1"), ConnLimits{}, ErrInvalid},
		{"非數字", env("MR_CONN_MAX_SOURCES", "x"), ConnLimits{}, ErrInvalid},
		{"區塊的未完成握手大於全站的", env("MR_CONN_BLOCK_PENDING", "1025"), ConnLimits{}, ErrInvalid},
		{"區塊的來源數大於全站的", env("MR_CONN_BLOCK_SOURCES", "513"), ConnLimits{}, ErrInvalid},
		{
			"區塊等於全站照收", env("MR_CONN_BLOCK_PENDING", "1024", "MR_CONN_BLOCK_SOURCES", "512"),
			ConnLimits{PerSource: 4, Pending: 1024, MaxSources: 512, BlockPending: 1024, BlockSources: 512},
			nil,
		},
	} {
		got, err := Load(c.lookup)
		if !errors.Is(err, c.err) {
			t.Errorf("%s：%v，要 %v", c.name, err, c.err)
			continue
		}
		if err != nil {
			continue
		}
		if got.Conn != c.want {
			t.Errorf("%s：Conn = %+v，要 %+v", c.name, got.Conn, c.want)
		}
		log := fmt.Sprint(got.Masked()...)
		for _, want := range []string{
			fmt.Sprint("conn_per_source", got.Conn.PerSource), fmt.Sprint("conn_pending", got.Conn.Pending),
			fmt.Sprint("conn_max_sources", got.Conn.MaxSources), fmt.Sprint("conn_block_pending", got.Conn.BlockPending),
			fmt.Sprint("conn_block_sources", got.Conn.BlockSources),
		} {
			if !strings.Contains(log, want) {
				t.Errorf("%s：啟動日誌沒有 %q：%s", c.name, want, log)
			}
		}
	}
}
