package sourcelimit_test

import (
	"errors"
	"net/netip"
	"runtime"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// #114 P-03：灌 10 萬個不同來源（每個都是不同的 /64，攻擊者手上一段 /48 就有 6.5 萬個），表的大小與堆積都有上界。
const flood = 100_000

// distinct 是第 i 個不同的 /64（2001:db8:xxxx:xxxx::1）。
func distinct(i int) netip.Addr {
	var b [16]byte
	b[0], b[1], b[2], b[3] = 0x20, 0x01, 0x0d, 0xb8
	b[4], b[5], b[6], b[7] = byte(i>>24), byte(i>>16), byte(i>>8), byte(i)
	b[15] = 1
	return netip.AddrFrom16(b)
}

// distinctBlock 是第 i 個不同的 /48（2001:xxxx:xxxx::1）：每個來源各在自己的區塊，區塊的表也一起灌。
func distinctBlock(i int) netip.Addr {
	var b [16]byte
	b[0], b[1] = 0x20, 0x01
	b[2], b[3], b[4], b[5] = byte(i>>24), byte(i>>16), byte(i>>8), byte(i)
	b[15] = 1
	return netip.AddrFrom16(b)
}

func heapAlloc() int64 {
	runtime.GC()
	runtime.GC()
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	return int64(s.HeapAlloc)
}

// 最壞的情況：每個來源各在自己的區塊、都不送 Hello，被擠掉的連線也一直不釋放（處理者卡住）。
// 表的筆數停在連線總數的上界 Pending + MaxSources × PerSource，其餘拒絕。
func TestConnsTableStaysBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("要灌十萬個來源")
	}
	cfg := sourcelimit.ConnConfig{PerSource: 4, Pending: 5_000, MaxSources: 5_000, BlockPending: 4, BlockSources: 1}
	limit := cfg.Pending + cfg.MaxSources*cfg.PerSource
	c := newConns(t, cfg)
	held := make([]*sourcelimit.Ticket, 0, limit)
	before := heapAlloc()
	for i := range flood {
		tk, err := c.Acquire(distinctBlock(i))
		switch {
		case err == nil:
			held = append(held, tk)
		case !errors.Is(err, sourcelimit.ErrConns):
			t.Fatalf("第 %d 個來源：%v", i, err)
		}
	}
	grown := heapAlloc() - before
	s := c.Stats()
	t.Logf("灌 %d 個來源（各在不同的 /48、都不送 Hello、被擠掉的不釋放）：%d 條連線、%d 個區塊、拒絕 %d 個，堆積增加 %.2f MiB（含放行的票）",
		flood, s.Conns, s.Blocks, s.RejectedConns, float64(grown)/(1<<20))
	if s.Conns != limit || s.Blocks != limit || len(held) != limit || s.Pending != cfg.Pending ||
		s.RejectedConns != uint64(flood-limit) || s.EvictedPending != uint64(limit-cfg.Pending) {
		t.Fatalf("Stats() = %+v、放行 %d 個，應為連線總數停在 %d、其餘拒絕", s, len(held), limit)
	}
	const budget = 12 << 20 // 一筆約 360 B（票、區塊佇列節點、區塊、兩張表的項目），2.5 萬筆實測 8.5 MiB
	if grown > budget {
		t.Fatalf("堆積增加 %.2f MiB，超過 %d MiB", float64(grown)/(1<<20), budget>>20)
	}
	for _, tk := range held {
		tk.Release()
	}
	if s := c.Stats(); s.Sources != 0 || s.Blocks != 0 || s.Conns != 0 || s.Pending != 0 || c.SourceEntries() != 0 {
		t.Fatalf("全部釋放之後還有 %+v、連線表 %d 筆", s, c.SourceEntries())
	}
	runtime.KeepAlive(c)
}

func TestRateTableStaysBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("要灌十萬個來源")
	}
	const maxKeys = 10_000
	r := newRate(t, sourcelimit.RateConfig{Burst: 5, Per: time.Minute, MaxKeys: maxKeys})
	before := heapAlloc()
	for i := range flood { // 全部在一分鐘之內：表裡沒有補滿的可擠，每一個新來源都要擠掉一筆還在用的
		if !r.Allow(distinct(i), t0.Add(time.Duration(i)*time.Microsecond)) {
			t.Fatalf("第 %d 個新來源被拒：新來源一律有 Burst 個", i)
		}
	}
	grown := heapAlloc() - before
	s := r.Stats()
	t.Logf("灌 %d 個來源：表裡 %d 筆、擠掉還在用的 %d 筆，堆積增加 %.2f MiB", flood, s.Keys, s.Dropped, float64(grown)/(1<<20))
	if s.Keys != maxKeys || s.Dropped != flood-maxKeys {
		t.Fatalf("Stats() = %+v，應為 %d 筆、擠掉 %d 筆", s, maxKeys, flood-maxKeys)
	}
	const budget = 3 << 20
	if grown > budget {
		t.Fatalf("堆積增加 %.2f MiB，超過 %d MiB", float64(grown)/(1<<20), budget>>20)
	}
	runtime.KeepAlive(r)
}
