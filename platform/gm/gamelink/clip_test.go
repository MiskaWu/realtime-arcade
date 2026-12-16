package gamelink_test

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// 局號是「.」或「..」時不往遊戲送：拼進路徑會變成清單或上一層（lessons L-1315）。
func TestMatchRefusesDotSegments(t *testing.T) {
	t.Parallel()
	for _, id := range []gm.MatchID{".", ".."} {
		f := &fakeReader{status: http.StatusOK, body: []byte(`{}`)}
		if _, err := gamelink.NewMatches(f).Match(t.Context(), "p1", id); !errors.Is(err, gm.ErrInvalid) {
			t.Errorf("局號 %q：要 ErrInvalid，得到 %v", id, err)
		}
		if len(f.got) != 0 {
			t.Errorf("局號 %q 送出去了：%v", id, f.got)
		}
	}
}

// 遊戲回的代碼會進錯誤、再進 WARN 日誌：認得的原樣放，不認得的最多 32 個字元，不讓遊戲把日誌撐大。
func TestGameResultIsClippedInErrors(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("界", 200)
	body := `{"result":"` + long + `"}`
	check := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, gamelink.ErrUnknown) {
			t.Fatalf("要 ErrUnknown，得到 %v", err)
		}
		if msg := err.Error(); strings.Contains(msg, strings.Repeat("界", 33)) || !strings.Contains(msg, strings.Repeat("界", 32)) {
			t.Errorf("錯誤訊息 %d 個字元，遊戲回的代碼要截到 32 個字元：%.80s…", len([]rune(msg)), msg)
		}
	}
	t.Run("調整", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.game("a", nil, &counter{status: http.StatusConflict, body: body}, netip.AddrPort{})
		link := gamelink.New(w.client("a"))
		pin, err := link.Pin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		check(t, link.Post(t.Context(), adjustTx(t, "c1", "p1", 100, "補償", pin)))
	})
	t.Run("查餘額", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.game("a", nil, &counter{status: http.StatusConflict, body: body}, netip.AddrPort{})
		wallet, err := gm.PlayerAccount("p1")
		if err != nil {
			t.Fatal(err)
		}
		_, err = gamelink.New(w.client("a")).Balance(t.Context(), wallet)
		check(t, err)
	})
	t.Run("查局", func(t *testing.T) {
		t.Parallel()
		_, err := gamelink.NewMatches(&fakeReader{status: http.StatusServiceUnavailable, body: []byte(body)}).Match(t.Context(), "p1", "m1")
		check(t, err)
	})
	t.Run("認得的代碼原樣放", func(t *testing.T) {
		t.Parallel()
		_, err := gamelink.NewMatches(&fakeReader{status: http.StatusServiceUnavailable, body: []byte(`{"result":"unavailable"}`)}).Match(t.Context(), "p1", "m1")
		if err == nil || !strings.Contains(err.Error(), `"unavailable"`) {
			t.Errorf("錯誤 %v 要帶遊戲回的代碼", err)
		}
	})
}

// movedGame 是重新開機後的遊戲：位子與開機編號是任意長的字串（含換行），請求一個都不該送出去。
type movedGame struct {
	target svclink.Target
	sent   int
}

func (g *movedGame) Target(context.Context) (svclink.Target, error) { return g.target, nil }

func (g *movedGame) Do(context.Context, svclink.Request) (*svclink.Response, error) {
	g.sent++
	return nil, svclink.ErrNotDelivered
}

func (g *movedGame) Write(context.Context, svclink.Target, svclink.Request) (*svclink.Response, error) {
	g.sent++
	return nil, svclink.ErrNotDelivered
}

// 標記對不上時（重開機的 GM 重送、遊戲換了位子），錯誤訊息裡的位子與開機編號也是遊戲給的：同樣截到 32 個字元、
// 控制字元轉義（lessons L-1315；#317 審查）。
func TestTargetChangedClipsGameStrings(t *testing.T) {
	t.Parallel()
	g := &movedGame{target: svclink.Target{Slot: strings.Repeat("界", 200), Boot: "x\n" + strings.Repeat("界", 200)}}
	err := gamelink.New(g).Post(t.Context(), adjustTx(t, "c1", "p1", 100, "補償", "a/boot-1"))
	if !errors.Is(err, gm.ErrLedgerTargetChanged) {
		t.Fatalf("要 ErrLedgerTargetChanged，得到 %v", err)
	}
	if g.sent != 0 {
		t.Fatalf("標記對不上還送出 %d 個請求", g.sent)
	}
	msg := err.Error()
	if strings.Contains(msg, strings.Repeat("界", 33)) || !strings.Contains(msg, strings.Repeat("界", 32)) {
		t.Errorf("錯誤訊息 %d 個字元，位子與開機編號要截到 32 個字元：%.80s…", len([]rune(msg)), msg)
	}
	if strings.Contains(msg, "\n") {
		t.Errorf("錯誤訊息帶原樣的換行：%.80q", msg)
	}
}
