package sourcelimit_test

import (
	"net/netip"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

func TestKey(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, addr, want string }{
		{"IPv4 用單一位址", "192.0.2.1", "192.0.2.1/32"},
		{"IPv4 全零", "0.0.0.0", "0.0.0.0/32"},
		{"IPv4 全一", "255.255.255.255", "255.255.255.255/32"},
		{"IPv4 映射的 IPv6 當 IPv4", "::ffff:192.0.2.1", "192.0.2.1/32"},
		{"IPv4 映射的全零", "::ffff:0.0.0.0", "0.0.0.0/32"},
		{"IPv4 映射的全一", "::ffff:255.255.255.255", "255.255.255.255/32"},
		{"IPv6 取 /64", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"/64 的第一個位址", "2001:db8:1:2::", "2001:db8:1:2::/64"},
		{"/64 的最後一個位址", "2001:db8:1:2:ffff:ffff:ffff:ffff", "2001:db8:1:2::/64"},
		{"下一個 /64", "2001:db8:1:3::", "2001:db8:1:3::/64"},
		{"前一個 /64 的最後一個位址", "2001:db8:1:1:ffff:ffff:ffff:ffff", "2001:db8:1:1::/64"},
		{"IPv6 去掉區域", "fe80::1%eth0", "fe80::/64"},
		{"IPv6 迴路", "::1", "::/64"},
		{"IPv6 全零", "::", "::/64"},
		{"IPv6 全一", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "ffff:ffff:ffff:ffff::/64"},
		{"IPv4 相容位址（已廢止）不當 IPv4", "::192.0.2.1", "::/64"},
		{"NAT64 公定前綴取出裡面的 IPv4", "64:ff9b::192.0.2.1", "192.0.2.1/32"},
		{"NAT64 公定前綴的全一", "64:ff9b::255.255.255.255", "255.255.255.255/32"},
		{"NAT64 公定前綴之外（/96 外差一個位元）不拆", "64:ff9b::1:c000:201", "64:ff9b::/64"},
		{"NAT64 自訂前綴（RFC 8215）不拆", "64:ff9b:1::192.0.2.1", "64:ff9b:1::/64"},
		{"映射前綴只差一個位元就不是映射", "::fffe:192.0.2.1", "::/64"},
	}
	for _, c := range cases {
		addr := netip.MustParseAddr(c.addr)
		got := sourcelimit.Key(addr)
		if got.String() != c.want {
			t.Errorf("%s：Key(%s) = %s，應為 %s", c.name, c.addr, got, c.want)
		}
		if got != got.Masked() {
			t.Errorf("%s：Key(%s) = %s 的主機位元沒有清掉", c.name, c.addr, got)
		}
		inner := addr.Unmap().WithZone("")
		if nat64.Contains(inner) {
			b := inner.As16()
			inner = netip.AddrFrom4([4]byte(b[12:]))
		}
		if !got.Contains(inner) {
			t.Errorf("%s：Key(%s) = %s 不包含原位址", c.name, c.addr, got)
		}
	}
}

func TestKeySameAndDifferent(t *testing.T) {
	t.Parallel()
	same := [][2]string{
		{"192.0.2.1", "::ffff:192.0.2.1"},
		{"2001:db8::1", "2001:db8::ffff:ffff:ffff:ffff"},
		{"fe80::1%eth0", "fe80::2%eth1"},
		{"fe80::1%eth0", "fe80::1"},
		{"192.0.2.1", "64:ff9b::192.0.2.1"}, // 經過 NAT64 轉換的 IPv4 用戶
	}
	for _, p := range same {
		a, b := sourcelimit.Key(netip.MustParseAddr(p[0])), sourcelimit.Key(netip.MustParseAddr(p[1]))
		if a != b {
			t.Errorf("%s 與 %s 應同一個來源：%s ≠ %s", p[0], p[1], a, b)
		}
	}
	diff := [][2]string{
		{"192.0.2.1", "192.0.2.2"},
		{"2001:db8::1", "2001:db8:0:1::1"},
		{"192.0.2.1", "::192.0.2.1"},
		{"0.0.0.0", "::"},
		{"64:ff9b::192.0.2.1", "64:ff9b::192.0.2.2"}, // 經過 NAT64 的不同 IPv4 用戶不併成一個來源
	}
	for _, p := range diff {
		a, b := sourcelimit.Key(netip.MustParseAddr(p[0])), sourcelimit.Key(netip.MustParseAddr(p[1]))
		if a == b {
			t.Errorf("%s 與 %s 應是不同來源，卻都是 %s", p[0], p[1], a)
		}
	}
	// 不合法的位址（例如對端位址解不開）全部歸成同一個來源，而且不和任何合法的來源相同：寧可一起擋，也不放行
	bad := sourcelimit.Key(netip.Addr{})
	if bad != (netip.Prefix{}) {
		t.Errorf("Key(不合法) = %s，應為零值", bad)
	}
	for _, s := range []string{"0.0.0.0", "::", "::ffff:0.0.0.0"} {
		if sourcelimit.Key(netip.MustParseAddr(s)) == bad {
			t.Errorf("Key(%s) 和不合法位址的鍵相同", s)
		}
	}
}
