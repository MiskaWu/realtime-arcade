package backoffice_test

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// twoOpen 是兩款都打開的預備站設定（代號一個有連字號，對到 MR_OPS_KEY_MEMORY_RUSH）。
const twoOpen = `link:
  project: arcade-next
  port: 9100
  bundle_file: /run/secrets/svc
games:
  - id: slots
    launch_day: "2026-12-01"
    public:
      enabled: true
      opened_at: 2026-12-05T10:00:30+08:00
      allow_deployed_build: true
  - id: memory-rush
    launch_day: "2026-12-01"
    public:
      enabled: true
      opened_at: 2026-12-05T10:00:30+08:00
      allow_deployed_build: true
`

// statsEndpoint 起一款遊戲的統計監聽：身分 <id>.arcade-next.internal，只收 key 這一把營運金鑰。回傳它的位址。
func statsEndpoint(t *testing.T, ca *svclinktest.CA, id, key string) netip.AddrPort {
	t.Helper()
	keys, err := opsmetrics.NewKeys([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	f := statsfake.New(&opsv1.DescribeResponse{GameId: id, DisplayName: id, InterfaceVersion: statsapi.InterfaceVersion})
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, svclink.Identity(id+".arcade-next.internal"), svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"),
		Edge: netip.MustParsePrefix("127.0.0.0/24"), Caller: "backoffice.arcade-next.internal", Scope: svclink.ScopeBackoffice(),
		Slot: "a", PerSource: 8, Now: svclinktest.Now,
	}, opsmetrics.NewShell(f.Backend(), slog.New(slog.DiscardHandler)).Routes(keys)...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return netip.MustParseAddrPort(addr.String())
}

// 每款用自己的營運金鑰（OpsKeyEnv(id)）連自己的統計監聽：兩款各一把不同的金鑰、各自的監聽只收自己那把，
// 兩款都查得到；部署把兩把對調時兩款都查不到。後台正式模式的測試（cmd/server）各款共用同一把金鑰，對調抓不到，由這條補上（#310 資安審查建議 1）。
func TestLinkClientsUseEachGamesOwnKey(t *testing.T) {
	ca := svclinktest.NewCA(t)
	keys := map[string]string{"slots": strings.Repeat("s", opsmetrics.MinKeyBytes), "memory-rush": strings.Repeat("m", opsmetrics.MinKeyBytes)}
	addrs := map[string]netip.AddrPort{}
	for id, k := range keys {
		addrs["arcade-next-"+id+"-a"] = statsEndpoint(t, ca, id, k)
	}
	c, err := backoffice.ParseConfig([]byte(twoOpen), backoffice.StageNext)
	if err != nil {
		t.Fatal(err)
	}
	envWith := func(get map[string]string) backoffice.LinkEnv {
		return backoffice.LinkEnv{
			ReadFile: func(p string) ([]byte, error) {
				if p != "/run/secrets/svc" {
					return nil, os.ErrNotExist
				}
				return ca.PEM(t, "backoffice.arcade-next.internal", svclink.RoleClient), nil
			},
			Getenv: func(k string) string { return get[k] },
			Now:    svclinktest.Now,
			Resolve: func(_ context.Context, host string, _ uint16) ([]netip.AddrPort, error) {
				if a, ok := addrs[host]; ok {
					return []netip.AddrPort{a}, nil
				}
				return nil, errors.New("查無此名")
			},
		}
	}
	describe := func(cl statsapi.Client) error {
		_, descErr := cl.Describe(t.Context(), &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion})
		return descErr
	}

	own := map[string]string{"MR_OPS_KEY_SLOTS": keys["slots"], "MR_OPS_KEY_MEMORY_RUSH": keys["memory-rush"]}
	clients, _, err := backoffice.Clients(c, envWith(own))
	if err != nil || len(clients) != 2 {
		t.Fatalf("兩款都打開，應該建兩個用戶端，得到 %v %v", clients, err)
	}
	for id, cl := range clients {
		if descErr := describe(cl); descErr != nil {
			t.Errorf("%s 用自己的營運金鑰（%s）應該查得到，得到 %v", id, backoffice.OpsKeyEnv(id), descErr)
		}
	}

	swapped := map[string]string{"MR_OPS_KEY_SLOTS": keys["memory-rush"], "MR_OPS_KEY_MEMORY_RUSH": keys["slots"]}
	clients, _, err = backoffice.Clients(c, envWith(swapped))
	if err != nil {
		t.Fatalf("金鑰長度都合格，建用戶端不該失敗：%v", err)
	}
	for id, cl := range clients {
		if describe(cl) == nil {
			t.Errorf("%s 拿到的是另一款的營運金鑰，統計監聽應該拒絕", id)
		}
	}
}
