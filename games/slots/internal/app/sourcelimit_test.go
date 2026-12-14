package app

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

func limitsConfig(conn config.ConnLimits) config.Config {
	return config.Config{JWTSecret: []byte(strings.Repeat("s", 32)), GuestPerMin: 1, ShutdownTimeout: time.Second, Conn: conn}
}

// 驗收 CS8：每來源上限照設定建立；設定不合理（零、區塊大於全站）時 New 失敗，不帶著沒有上限的公開埠啟動。
func TestSourceLimitsRejectBadConfig(t *testing.T) {
	t.Parallel()
	for name, conn := range map[string]config.ConnLimits{
		"零":      {PerSource: 0, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8},
		"區塊大於全站": {PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 9, BlockSources: 8},
	} {
		if _, err := newSourceLimits(limitsConfig(conn)); !errors.Is(err, sourcelimit.ErrConfig) {
			t.Errorf("%s：newSourceLimits 得 %v，要 ErrConfig", name, err)
		}
		if _, err := New(limitsConfig(conn), slog.New(slog.DiscardHandler), clock.Real{}); !errors.Is(err, sourcelimit.ErrConfig) {
			t.Errorf("%s：New 得 %v，要 ErrConfig", name, err)
		}
	}
}

// 驗收 CS8：老虎機沒有指標端點，每來源上限的計數印進日誌（platform/sourcelimit README 第 6 步）：
// 拒絕、擠掉、登入被擋、表滿擠掉的累計次數變多才印一行警告，帶上全部計數；沒變就不印，平常不洗日誌。
func TestSourceLimitsReport(t *testing.T) {
	t.Parallel()
	l, err := newSourceLimits(limitsConfig(config.ConnLimits{PerSource: 1, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	prev := l.report(t.Context(), logger, limitCounts{})
	if buf.Len() != 0 {
		t.Fatalf("什麼都沒發生也印了：%s", buf.String())
	}

	a := netip.MustParseAddr("203.0.113.1")
	tk, err := l.conns.Acquire(a)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.Release()
	if _, err := l.conns.Acquire(a); !errors.Is(err, sourcelimit.ErrPerSource) {
		t.Fatalf("同一個來源的第二條：%v", err)
	}
	now := time.Unix(1_800_000_000, 0)
	l.guests.Allow(a, now)
	l.guests.Allow(a, now) // 每分鐘 1 次，第二次被擋
	prev = l.report(t.Context(), logger, prev)
	out := buf.String()
	for _, want := range []string{"rejected_per_source=1", "guest_limited=1", "conns=1", "pending=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("日誌沒有 %q：%s", want, out)
		}
	}

	buf.Reset()
	prev = l.report(t.Context(), logger, prev)
	if buf.Len() != 0 {
		t.Errorf("計數沒變也印了：%s", buf.String())
	}

	// 演練登入每個請求先扣（#199、L-504）：到了上限之後被擋的請求也計數、也印
	for range drillFailsPerMin + 1 {
		l.drillFails.Allow(a, now)
	}
	l.report(t.Context(), logger, prev)
	if out := buf.String(); !strings.Contains(out, "drill_fail_limited=1") {
		t.Errorf("演練登入到上限被擋，日誌沒有 drill_fail_limited=1：%s", out)
	}
}
