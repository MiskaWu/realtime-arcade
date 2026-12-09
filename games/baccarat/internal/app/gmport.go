package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
)

// GMNet 是開 GM 埠用到的網路操作；正式用 SystemGMNet，測試換成替身。
type GMNet struct {
	Lookup     func(ctx context.Context, host string) ([]netip.Addr, error) // 解析名稱；IP 直接寫時回它自己
	LocalAddrs func() ([]netip.Addr, error)                                 // 本機網卡上的位址
	Listen     func(ctx context.Context, addr string) (net.Listener, error)
}

// SystemGMNet 是正式用的網路操作。
func SystemGMNet() GMNet {
	var lc net.ListenConfig
	return GMNet{
		Lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		LocalAddrs: func() ([]netip.Addr, error) {
			as, err := net.InterfaceAddrs()
			if err != nil {
				return nil, fmt.Errorf("list interface addrs: %w", err)
			}
			var out []netip.Addr
			for _, a := range as {
				if n, ok := a.(*net.IPNet); ok {
					if ip, ok := netip.AddrFromSlice(n.IP); ok {
						out = append(out, ip.Unmap())
					}
				}
			}
			return out, nil
		},
		Listen: func(ctx context.Context, addr string) (net.Listener, error) {
			return lc.Listen(ctx, "tcp", addr)
		},
	}
}

// gmLookupTimeout 是啟動時解析 MR_GM_ADDR 的等待上限。
const gmLookupTimeout = 5 * time.Second

// ListenGM 開 GM 埠（protocol.md §8）：只綁 MR_GM_ADDR 解析結果裡落在 MR_GM_PEER_NET、又是本機網卡上的那一個位址。
// 容器同時在 edge 與 GM 的私有網路上，查名稱會把兩條網路的結果合在一起，edge 上的容器可以註冊同名別名；
// 照名稱直接綁可能綁到別人的位址而起不來。不該開或開不了時回 nil 並寫警告（三個變數都沒給時不寫），
// 不回錯誤：GM 埠的問題不讓遊戲停擺。
func ListenGM(ctx context.Context, cfg config.Config, logger *slog.Logger, n GMNet) net.Listener {
	if !cfg.GMEnabled() {
		if r := cfg.GMSkipReason(); r != "" {
			logger.WarnContext(ctx, "GM 埠不開", "reason", r)
		}
		return nil
	}
	addr, err := pickGMAddr(ctx, cfg, n)
	if err != nil {
		logger.WarnContext(ctx, "GM 埠不開", "reason", err.Error(), "gm_addr", cfg.GMAddr, "gm_peer_net", cfg.GMPeerNet.String())
		return nil
	}
	ln, err := n.Listen(ctx, addr)
	if err != nil {
		logger.WarnContext(ctx, "GM 埠不開", "reason", "綁不上 "+addr, "err", err)
		return nil
	}
	return ln
}

// errGMAddr 是找不到唯一可綁位址的原因。
var errGMAddr = errors.New("GM 埠找不到可綁的位址")

// pickGMAddr 回傳要綁的 host:port：解析結果 ∩ 網段 ∩ 本機位址，要恰好一個。
func pickGMAddr(ctx context.Context, cfg config.Config, n GMNet) (string, error) {
	host, port, err := net.SplitHostPort(cfg.GMAddr)
	if err != nil {
		return "", fmt.Errorf("MR_GM_ADDR %q: %w", cfg.GMAddr, err)
	}
	lctx, cancel := context.WithTimeout(ctx, gmLookupTimeout)
	defer cancel()
	resolved, err := n.Lookup(lctx, host)
	if err != nil {
		return "", fmt.Errorf("%w：解析 %q 失敗: %w", errGMAddr, host, err)
	}
	local, err := n.LocalAddrs()
	if err != nil {
		return "", fmt.Errorf("%w：取本機位址失敗: %w", errGMAddr, err)
	}
	var match []netip.Addr
	for _, a := range resolved {
		a = a.Unmap()
		if cfg.GMPeerNet.Contains(a) && slices.Contains(local, a) && !slices.Contains(match, a) {
			match = append(match, a)
		}
	}
	switch len(match) {
	case 0:
		return "", fmt.Errorf("%w：%q 解析出 %v，沒有落在網段內又是本機網卡的", errGMAddr, host, resolved)
	case 1:
		return net.JoinHostPort(match[0].String(), port), nil
	default:
		return "", fmt.Errorf("%w：%q 符合的位址不只一個 %v，不猜", errGMAddr, host, match)
	}
}
