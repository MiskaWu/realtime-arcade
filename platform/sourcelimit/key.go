// Package sourcelimit 是每個來源（IPv4 位址、IPv6 的 /64）的上限：同時連線數、未完成握手的連線總數、登入的速率。
//
// 給三款 WebSocket 伺服器共用（#114 的 P-01、P-02、P-03）。數值全部由使用者傳入，模組不帶預設值；
// 每個以來源為鍵的表都有筆數上限，換位址灌不爆記憶體。來源位址由呼叫端決定（遊戲的 clientIP：
// 只在對端是受信任的代理時讀 X-Real-IP），本模組只負責把位址歸成來源。
package sourcelimit

import "net/netip"

// ipv6Bits 是 IPv6 歸成同一個來源的前綴長度：一般用戶（家用、行動網路、雲端主機）至少拿到一整段 /64，換位址不必任何成本。
const ipv6Bits = 64

// Key 是 addr 所屬的來源：IPv4 是單一位址（/32），IPv6 是 /64 前綴；IPv4 映射的 IPv6 位址（::ffff:a.b.c.d）當成 IPv4；區域（%eth0）不算。
// 不合法的位址（例如對端位址解不開）一律回零值，全部歸成同一個來源：寧可一起擋，也不放行。
// 回傳值的主機位元已清掉，可以直接當表的鍵，也可以印在日誌裡。
func Key(addr netip.Addr) netip.Prefix {
	if !addr.IsValid() {
		return netip.Prefix{}
	}
	addr = addr.Unmap().WithZone("")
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
