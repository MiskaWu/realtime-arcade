package gamelink_test

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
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
