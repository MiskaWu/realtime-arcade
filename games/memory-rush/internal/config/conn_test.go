package config

import (
	"errors"
	"testing"
)

// 每來源的連線上限（protocol.md §5，platform/sourcelimit）：預設是正式值（README 建議值「搶記憶體」那欄）；
// L3、L4、壓測與演練的用戶端都從同一個位址連，要能調高（同 MR_GUEST_PER_MIN）；區塊的不得大於全站的。
func TestConnLimits(t *testing.T) {
	prod := ConnLimits{PerSource: 16, Pending: 2048, MaxSources: 512, BlockPending: 256, BlockSources: 64}
	env := func(kv ...string) map[string]string {
		m := map[string]string{"MR_TEST_MODE": "1"}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name string
		env  map[string]string
		want ConnLimits
		err  error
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
		{"區塊的未完成握手大於全站的", env("MR_CONN_BLOCK_PENDING", "2049"), ConnLimits{}, ErrInvalid},
		{"區塊的來源數大於全站的", env("MR_CONN_BLOCK_SOURCES", "513"), ConnLimits{}, ErrInvalid},
		{
			"區塊等於全站照收", env("MR_CONN_BLOCK_PENDING", "2048", "MR_CONN_BLOCK_SOURCES", "512"),
			ConnLimits{PerSource: 16, Pending: 2048, MaxSources: 512, BlockPending: 2048, BlockSources: 512},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(lookup(tt.env))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v，要 %v", err, tt.err)
			}
			if err == nil && c.Conn != tt.want {
				t.Errorf("Conn = %+v，要 %+v", c.Conn, tt.want)
			}
		})
	}
}

// 驗收 MS2：每來源上限從 4 調成 16（擁有者 2026-12-15 拍板）時，最壞的連線總數 Pending + MaxSources × PerSource
// （platform/sourcelimit 保證 4）維持調整前的 10240 條：每條連線佔多少記憶體還沒量過，只調高 PerSource 上界會跟著變 4 倍，
// 所以來源數同步調低。區塊的兩個值維持全站的 1/8（要占滿全站得有 8 個區塊）。要調高任何一個，先量每條連線的記憶體、
// 確認容器裝得下，再改這裡的上界。
func TestConnLimitsKeepMemoryBound(t *testing.T) {
	t.Parallel()
	const maxConns = 10240 // 容器 256 MB；platform/sourcelimit README「建議值」
	c, err := Load(lookup(map[string]string{"MR_TEST_MODE": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	l := c.Conn
	if total := l.Pending + l.MaxSources*l.PerSource; total > maxConns {
		t.Errorf("預設的最壞連線總數 %d + %d × %d = %d，超過 %d：調高每來源上限要同步調低來源數", l.Pending, l.MaxSources, l.PerSource, total, maxConns)
	}
	if l.BlockSources*8 != l.MaxSources || l.BlockPending*8 != l.Pending {
		t.Errorf("區塊的值要是全站的 1/8：來源數 %d／%d、未完成握手 %d／%d", l.BlockSources, l.MaxSources, l.BlockPending, l.Pending)
	}
}
