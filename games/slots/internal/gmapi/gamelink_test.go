package gmapi_test

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	slotsID svclink.Identity = "slots.arcade-next.internal"
	gmID    svclink.Identity = "gm.arcade-next.internal"
)

// linkWorld 是一個老虎機行程掛著兩款（各一份結算與儲存、GM 調整共用一個 Adjuster 與一份上限），
// 經真的 svclink 監聽（控制範圍、測試 CA、127.0.0.1）提供 GM 監聽；GM 那一側是真的 svclink 呼叫端加 gamelink 轉接器。
type linkWorld struct {
	svcs   map[string]*settle.Service
	client *svclink.Client
}

func newLinkWorld(t *testing.T, titles ...string) *linkWorld {
	t.Helper()
	w := &linkWorld{svcs: map[string]*settle.Service{}}
	stores := map[string]settle.Store{}
	for _, id := range titles {
		store := settle.NewMemory(1 << 20)
		svc, err := settle.New(settle.Config{
			Versions: []settle.Version{{ID: "v1", RTP: "24/25"}}, Machines: []*sim.Machine{testMachine(t)},
			Effective: "v1", LineBets: []int64{1}, Fair: fair{}, Store: store, Now: time.Now,
			Stamp: func() (time.Time, func()) { return time.Now(), func() {} },
		})
		if err != nil {
			t.Fatal(err)
		}
		w.svcs[id], stores[id] = svc, store
	}
	h := gmapi.New(settle.NewAdjuster(stores, settle.MaxAdjustKeys, time.Now), newCaps(t), slog.New(slog.DiscardHandler))
	ca := svclinktest.NewCA(t)
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, slotsID, svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"),
		Edge: netip.MustParsePrefix("127.0.0.0/24"), Caller: gmID, Scope: svclink.ScopeControl(),
		Slot: "a", PerSource: 4, Now: svclinktest.Now,
	}, h.Routes()...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	if w.client, err = svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, gmID, svclink.RoleClient), Server: slotsID, Hosts: []string{"a"}, Port: 1,
		Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) {
			return []netip.AddrPort{netip.MustParseAddrPort(addr.String())}, nil
		},
		Now: svclinktest.Now,
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

// ledger 是 GM 那一側對一款的帳本（gamelink.NewAt，路徑根 /gm/v1/titles/<款式>），已經取好位子。
func (w *linkWorld) ledger(t *testing.T, title string) (*gamelink.Ledger, string) {
	t.Helper()
	base, err := gamelink.Title(title)
	if err != nil {
		t.Fatal(err)
	}
	l := gamelink.NewAt(w.client, base)
	pin, err := l.Pin(t.Context())
	if err != nil {
		t.Fatalf("%s 取位子：%v", title, err)
	}
	return l, pin
}

// gmTx 是 GM 核心交給帳本的調整：GM 調整帳戶對一位玩家，兩筆、合計為零。
func gmTx(t *testing.T, key string, p gm.PlayerID, amount int64, pin string) gm.Tx {
	t.Helper()
	wallet, err := gm.PlayerAccount(p)
	if err != nil {
		t.Fatal(err)
	}
	return gm.Tx{
		Key:     "gm/" + key,
		Entries: []gm.Entry{{Account: wallet, Amount: amount}, {Account: gm.AdjustAccount, Amount: -amount}},
		Note:    "端到端", At: svclinktest.Now(), Pin: pin,
	}
}

// 驗收 c-slots-gm-link G11（GM 線的約定，game-rules §18）：GM 的轉接器打真的老虎機 GM 監聽。
// GM 端的替身對所有路徑一律回 applied，下面兩條約定原本只靠共用樣例守著；這裡兩邊都是真的：
// 一筆正常調整生效、只動那一款；同一個鍵送到另一款是交易鍵衝突；這個行程沒載入的款式是內容不合規定（確定的拒絕，不是結果不明）。
func TestGamelinkReachesSlots(t *testing.T) {
	t.Parallel()
	const (
		orchard = "neon-orchard"
		quarry  = "neon-quarry"
		player  = "p1"
	)
	w := newLinkWorld(t, orchard, quarry)
	ctx := t.Context()
	for id, svc := range w.svcs {
		if _, err := svc.Open(ctx, player); err != nil {
			t.Fatalf("%s 開戶：%v", id, err)
		}
	}
	wallet, err := gm.PlayerAccount(player)
	if err != nil {
		t.Fatal(err)
	}
	balance := func(l *gamelink.Ledger) int64 {
		t.Helper()
		b, lerr := l.Balance(ctx, wallet)
		if lerr != nil {
			t.Fatalf("查餘額：%v", lerr)
		}
		return b
	}

	orchardLink, orchardPin := w.ledger(t, orchard)
	quarryLink, quarryPin := w.ledger(t, quarry)

	// 正常調整：生效，GM 查得到補完的餘額；另一款不動。
	if err = orchardLink.Post(ctx, gmTx(t, "c1", player, 100, orchardPin)); err != nil {
		t.Fatalf("霓虹果園調整：%v", err)
	}
	if b := balance(orchardLink); b != settle.OpeningGrant+100 {
		t.Errorf("霓虹果園餘額 %d，要 %d", b, settle.OpeningGrant+100)
	}
	if b := balance(quarryLink); b != settle.OpeningGrant {
		t.Errorf("霓虹礦坑餘額 %d，要沒動的 %d", b, settle.OpeningGrant)
	}

	// 同一個鍵送到另一款：交易鍵衝突（鍵整款遊戲一份），帳不變。
	err = quarryLink.Post(ctx, gmTx(t, "c1", player, 100, quarryPin))
	if !errors.Is(err, gm.ErrLedgerKeyConflict) {
		t.Errorf("同一個鍵送到霓虹礦坑：%v，要交易鍵衝突", err)
	}
	if b := balance(quarryLink); b != settle.OpeningGrant {
		t.Errorf("衝突之後霓虹礦坑餘額 %d，要沒動的 %d", b, settle.OpeningGrant)
	}

	// 這個行程沒載入的款式（格式合法，GM 的款式表有、這個環境沒開）：調整與查餘額都是內容不合規定，GM 記成被拒、不重送。
	geodeLink, geodePin := w.ledger(t, "neon-geode")
	err = geodeLink.Post(ctx, gmTx(t, "g1", player, 100, geodePin))
	if !errors.Is(err, gm.ErrLedgerInvalid) || errors.Is(err, gamelink.ErrUnknown) {
		t.Errorf("沒載入的款式調整：%v，要內容不合規定（確定的拒絕）", err)
	}
	if _, err = geodeLink.Balance(ctx, wallet); !errors.Is(err, gm.ErrLedgerInvalid) || errors.Is(err, gamelink.ErrUnknown) {
		t.Errorf("沒載入的款式查餘額：%v，要內容不合規定", err)
	}
	// 被拒的鍵沒留紀錄：同一個鍵之後送到載入的款式照常生效。
	if err = orchardLink.Post(ctx, gmTx(t, "g1", player, 5, orchardPin)); err != nil {
		t.Errorf("沒載入的款式拒絕過的鍵送到霓虹果園：%v，要生效", err)
	}
}
