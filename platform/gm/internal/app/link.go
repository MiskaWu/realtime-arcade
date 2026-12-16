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

// Linked 是接上遊戲 GM 監聽的部分：有積分的每一款一本帳（gamelink.Ledger）、查局紀錄的每一款一個轉接器（gamelink.Matches）。
type Linked struct {
	Ledgers map[gm.GameID]gm.Ledger
	Matches map[gm.GameID]gm.MatchRecords
}

// Links 接上設定了埠的遊戲服務：用 GM 的用戶端憑據，經 svclink 呼叫遊戲的 GM 監聽（ADR-0006）。
// 一個服務一個呼叫端；同一個服務的幾款各一個轉接器，打各自的路徑根。清單上有 points 的列接帳本、有 matches 的列接局紀錄。
// 沒設埠的服務不在回傳裡（帳本記在替身，局紀錄查不到）。憑據讀不到或不是 GM 的，回錯：服務不帶著接不上的帳本上線。
func Links(cfg Config, now func() time.Time) (Linked, error) {
	out := Linked{Ledgers: map[gm.GameID]gm.Ledger{}, Matches: map[gm.GameID]gm.MatchRecords{}}
	if len(cfg.Ports) == 0 {
		return out, nil
	}
	pem, err := os.ReadFile(cfg.Bundle)
	if err != nil {
		return Linked{}, fmt.Errorf("讀 GM 的憑據：%w", err)
	}
	b, err := svclink.LoadBundle(pem, identity("gm", cfg.Project), svclink.RoleClient, now())
	if err != nil {
		return Linked{}, fmt.Errorf("載入 GM 的憑據：%w", err)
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
			Resolve: inside(cfg.EdgeNet, resolve), Timeout: cfg.LedgerTimeout, MaxResponseBytes: maxReply(svc), Now: now,
		})
		if err != nil {
			return Linked{}, fmt.Errorf("%s 的呼叫端：%w", svc, err)
		}
		clients[svc] = c
	}
	for _, g := range rows(cfg.Env) {
		if g.Link == nil {
			continue
		}
		c, ok := clients[g.Link.Game]
		if !ok {
			continue
		}
		if g.has(featurePoints) {
			out.Ledgers[g.ID] = gamelink.NewAt(c, g.Link.base())
		}
		if g.has(featureMatches) {
			out.Matches[g.ID] = gamelink.NewMatches(c)
		}
	}
	return out, nil
}

// maxReply 是一個服務的回應上限：有查局紀錄的列就放大到局紀錄的上限，否則照帳本的。
func maxReply(svc string) int64 {
	for _, g := range table {
		if g.Link != nil && g.Link.Game == svc && g.has(featureMatches) {
			return gamelink.MaxMatchReply
		}
	}
	return maxLinkReply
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
