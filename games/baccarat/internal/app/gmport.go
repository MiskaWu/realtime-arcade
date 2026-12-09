package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
)

// GMNet 是開 GM 埠用到的網路操作；正式用 SystemGMNet，測試換成替身。
type GMNet struct {
	LocalAddrs func() ([]netip.Addr, error) // 本機網卡上的位址
	Listen     func(ctx context.Context, addr string) (net.Listener, error)
}

// SystemGMNet 是正式用的網路操作。
func SystemGMNet() GMNet {
	var lc net.ListenConfig
	return GMNet{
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

// ListenGM 開 GM 埠（protocol.md §8）：位址只從本機網卡取、不查名稱，綁落在 MR_GM_PEER_NET 的那一個，埠是 MR_GM_PORT。
// 容器同時在 edge 與 GM 的私有網路上，查名稱會把兩條網路的結果合在一起，edge 上的容器可以註冊同名別名；
// 本機網卡上的位址別人改不了。不該開或開不了時回 nil 並寫警告（三個變數都沒給時不寫），
// 不回錯誤：GM 埠的問題不讓遊戲停擺。
func ListenGM(ctx context.Context, cfg config.Config, logger *slog.Logger, n GMNet) net.Listener {
	if !cfg.GMEnabled() {
		if r := cfg.GMSkipReason(); r != "" {
			logger.WarnContext(ctx, "GM 埠不開", "reason", r)
		}
		return nil
	}
	ip, err := pickGMAddr(cfg.GMPeerNet, n)
	if err != nil {
		logger.WarnContext(ctx, "GM 埠不開", "reason", err.Error(), "gm_peer_net", cfg.GMPeerNet.String())
		return nil
	}
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(cfg.GMPort))
	ln, err := n.Listen(ctx, addr)
	if err != nil {
		logger.WarnContext(ctx, "GM 埠不開", "reason", "綁不上 "+addr, "err", err)
		return nil
	}
	return ln
}

// errGMAddr 是找不到唯一可綁位址的原因。
var errGMAddr = errors.New("GM 埠找不到可綁的位址")

// pickGMAddr 回傳本機網卡上落在網段內的位址，要恰好一個。
func pickGMAddr(peer netip.Prefix, n GMNet) (netip.Addr, error) {
	local, err := n.LocalAddrs()
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w：取不到本機網卡的位址: %w", errGMAddr, err)
	}
	var match []netip.Addr
	for _, a := range local {
		if a = a.Unmap(); peer.Contains(a) && !slices.Contains(match, a) {
			match = append(match, a)
		}
	}
	switch len(match) {
	case 0:
		return netip.Addr{}, fmt.Errorf("%w：本機網卡 %v 沒有落在網段內的", errGMAddr, local)
	case 1:
		return match[0], nil
	default:
		return netip.Addr{}, fmt.Errorf("%w：網段內的本機位址不只一個 %v，不猜", errGMAddr, match)
	}
}
