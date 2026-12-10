package svclink

import (
	"fmt"
	"net"
	"net/netip"
)

// EdgeAddr 從網路介面找出 edge 網段裡自己的位址（不查名稱，ADR-0006 決策 9）。找不到或不只一個都回 ErrConfig：
// 綁錯位址就等於綁到別的網路上。
func EdgeAddr(edge netip.Prefix) (netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Addr{}, fmt.Errorf("讀網路介面：%w", err)
	}
	return edgeAddrFrom(edge, addrs)
}

func edgeAddrFrom(edge netip.Prefix, addrs []net.Addr) (netip.Addr, error) {
	var found []netip.Addr
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		if ip := p.Addr().Unmap(); ip.Is4() && edge.Contains(ip) {
			found = append(found, ip)
		}
	}
	if len(found) != 1 {
		return netip.Addr{}, fmt.Errorf("%w：edge 網段 %s 裡自己的位址要恰好一個，找到 %v", ErrConfig, edge, found)
	}
	return found[0], nil
}
