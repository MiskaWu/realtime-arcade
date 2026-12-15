package config

import (
	"fmt"
	"strconv"
)

// ConnLimits 是 /v1/ws 的每來源連線上限（game-rules §16；欄位與順序同 platform/sourcelimit 的 ConnConfig，app 直接轉型）。
// 來源是 IPv4 單一位址、IPv6 一個 /64；區塊是 IPv4 /24、IPv6 /48。
type ConnLimits struct {
	PerSource    int // 同一個來源同時幾條連線（含還沒送 Hello 的）
	Pending      int // 全站還沒完成握手的連線
	MaxSources   int // 全站有完成握手的連線的來源數
	BlockPending int // 同一個區塊還沒完成握手的連線
	BlockSources int // 同一個區塊有完成握手的連線的來源數
}

// loadConn 讀每來源的連線上限。預設是正式值（game-rules §16；platform/sourcelimit README 的「百家樂、老虎機」欄）；
// L3、L4、壓測與演練的用戶端都從同一個位址連，用環境變數調高（同 MR_GUEST_PER_MIN）。區塊的不得大於全站的。
func loadConn(get func(k, def string) string) (ConnLimits, error) {
	var l ConnLimits
	for _, f := range []struct {
		key, def string
		dst      *int
	}{
		{"MR_CONN_PER_SOURCE", "16", &l.PerSource},
		{"MR_CONN_PENDING", "1024", &l.Pending},
		{"MR_CONN_MAX_SOURCES", "128", &l.MaxSources},
		{"MR_CONN_BLOCK_PENDING", "128", &l.BlockPending},
		{"MR_CONN_BLOCK_SOURCES", "16", &l.BlockSources},
	} {
		v, err := strconv.Atoi(get(f.key, f.def))
		if err != nil || v < 1 {
			return l, fmt.Errorf("%s 要是正整數: %w", f.key, ErrInvalid)
		}
		*f.dst = v
	}
	if l.BlockPending > l.Pending || l.BlockSources > l.MaxSources {
		return l, fmt.Errorf("MR_CONN_BLOCK_PENDING、MR_CONN_BLOCK_SOURCES 不得大於全站的 MR_CONN_PENDING、MR_CONN_MAX_SOURCES: %w", ErrInvalid)
	}
	return l, nil
}
