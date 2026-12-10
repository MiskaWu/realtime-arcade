// Package sourcelimit 是每個來源（IPv4 位址、IPv6 的 /64）的上限：同時連線數、未完成握手的連線總數、登入的速率。
//
// 給三款 WebSocket 伺服器共用（#114 的 P-01、P-02、P-03）。數值全部由使用者傳入，模組不帶預設值；
// 每個以來源為鍵的表都有筆數上限，換位址灌不爆記憶體。全站共用的上限另外有每個區塊（IPv4 /24、IPv6 /48）的分額，
// 一個人換著用自己整段的位址也占不滿。來源位址由呼叫端決定（遊戲的 clientIP：
// 只在對端是受信任的代理時讀 X-Real-IP），本模組只負責把位址歸成來源與區塊。
package sourcelimit

import "net/netip"

const (
	// ipv6Bits 是 IPv6 歸成同一個來源的前綴長度：一般用戶（家用、行動網路、雲端主機）至少拿到一整段 /64，換位址不必任何成本。
	ipv6Bits = 64
	// ipv6BlockBits、ipv4BlockBits 是區塊：一個人或一個網路通常整段拿到的範圍。IPv6 常見的配發是 /48 或 /56，取大的；
	// IPv4 取 /24，同一家雲端或機房一次租到的連號位址多半落在這裡。
	ipv6BlockBits = 48
	ipv4BlockBits = 24
)

// nat64 是 NAT64 的公定前綴（RFC 6052）：IPv4 用戶經過轉換後，位址的最後 32 位元就是他的 IPv4 位址。
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// Key 是 addr 所屬的來源：IPv4 是單一位址（/32），IPv6 是 /64 前綴；IPv4 映射的 IPv6 位址（::ffff:a.b.c.d）
// 與 NAT64 公定前綴裡的位址（64:ff9b::a.b.c.d）當成裡面的 IPv4；區域（%eth0）不算。
// 不合法的位址（例如對端位址解不開）一律回零值，全部歸成同一個來源：寧可一起擋，也不放行。
// 回傳值的主機位元已清掉，可以直接當表的鍵，也可以印在日誌裡。
func Key(addr netip.Addr) netip.Prefix {
	if !addr.IsValid() {
		return netip.Prefix{}
	}
	addr = addr.Unmap().WithZone("")
	if nat64.Contains(addr) { // 不拆開的話，所有經過轉換的 IPv4 用戶會落在同一個 /64，共用一個來源的名額
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte(b[12:]))
	}
	bits := ipv6Bits
	if addr.Is4() {
		bits = 32
	}
	p, err := addr.Prefix(bits)
	if err != nil { // 長度在範圍內、位址合法，不會發生
		return netip.Prefix{}
	}
	return p
}

// block 是來源所在的區塊：IPv4 /24、IPv6 /48；零值（不合法的位址）自成一個區塊。
func block(key netip.Prefix) netip.Prefix {
	if !key.IsValid() {
		return netip.Prefix{}
	}
	bits := ipv6BlockBits
	if key.Addr().Is4() {
		bits = ipv4BlockBits
	}
	p, err := key.Addr().Prefix(bits)
	if err != nil { // 來源的前綴一定比區塊長，不會發生
		return netip.Prefix{}
	}
	return p
}
