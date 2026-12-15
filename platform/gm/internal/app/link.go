package app

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// maxLinkReply 是遊戲 GM 監聽一個回應的上限；樣例裡最長的回應不到 100 位元組。
const maxLinkReply = 16 << 10

// Links 接上設定了埠的遊戲服務上的每一本帳：用 GM 的用戶端憑據，經 svclink 呼叫遊戲的 GM 監聽（ADR-0006）。
// 一個服務一個呼叫端；同一個服務的幾款各一個轉接器，打各自的路徑根。沒設埠的服務不在回傳裡（記在替身）。
// 憑據讀不到或不是 GM 的，回錯：服務不帶著接不上的帳本上線。
func Links(cfg Config, now func() time.Time) (map[gm.GameID]gm.Ledger, error) {
	out := map[gm.GameID]gm.Ledger{}
	if len(cfg.Ports) == 0 {
		return out, nil
	}
	pem, err := os.ReadFile(cfg.Bundle)
	if err != nil {
		return nil, fmt.Errorf("讀 GM 的憑據：%w", err)
	}
	b, err := svclink.LoadBundle(pem, identity("gm", cfg.Project), svclink.RoleClient, now())
	if err != nil {
		return nil, fmt.Errorf("載入 GM 的憑據：%w", err)
	}
	resolve := cfg.Resolve
	if resolve == nil {
		resolve = lookup
	}
	clients := map[string]*svclink.Client{}
	for _, svc := range services(table) {
		port := cfg.Ports[svc]
		if port == 0 {
			continue
		}
		c, err := svclink.NewClient(svclink.ClientConfig{
			Bundle: b, Server: identity(svc, cfg.Project),
			Hosts: []string{cfg.Project + "-" + svc + "-a", cfg.Project + "-" + svc + "-b"}, Port: port,
			Resolve: inside(cfg.EdgeNet, resolve), Timeout: cfg.LedgerTimeout, MaxResponseBytes: maxLinkReply, Now: now,
		})
		if err != nil {
			return nil, fmt.Errorf("%s 的呼叫端：%w", svc, err)
		}
		clients[svc] = c
	}
	for _, g := range table {
		if g.Link == nil {
			continue
		}
		if c, ok := clients[g.Link.Game]; ok {
			out[g.ID] = gamelink.NewAt(c, g.Link.base())
		}
	}
	return out, nil
}

// lookup 用名稱解析查位子別名的 IPv4 位址。
func lookup(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, fmt.Errorf("查 %s：%w", host, err)
	}
	out := make([]netip.AddrPort, 0, len(ips))
	for _, ip := range ips {
		out = append(out, netip.AddrPortFrom(ip.Unmap(), port))
	}
	return out, nil
}

// inside 只留 edge 網段裡的位址：名稱解析的結果再怎麼被動手腳，GM 也只連固定網段（P-26 的緩解）。
// 連上之後還要過 svclink 的憑證檢查（對方要是這個專案 CA 簽的那一款），網段只是第一道。
func inside(edge netip.Prefix, resolve func(context.Context, string, uint16) ([]netip.AddrPort, error)) func(context.Context, string, uint16) ([]netip.AddrPort, error) {
	return func(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error) {
		all, err := resolve(ctx, host, port)
		if err != nil {
			return nil, err
		}
		var out []netip.AddrPort
		for _, a := range all {
			if edge.Contains(a.Addr().Unmap()) {
				out = append(out, a)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%s 解析到的位址都不在 edge 網段 %s：%w", host, edge, ErrConfig)
		}
		return out, nil
	}
}
