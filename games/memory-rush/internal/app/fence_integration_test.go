//go:build integration

package app

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 完整界線（RULES.md）：落庫版開機就登記（之後寫的場過守門、續約推進水位），關機排空之後把自己標成下線，
// 界線不必等租約過期。四條性質本身在 store 的黑箱測試（TestCompleteUntilProperties 等）。
func TestAppRegistersAndRetiresWriter(t *testing.T) {
	ctx := t.Context()
	pg := storetest.OpenIsolated(t)
	a, err := New(ctx, testConfig(), discardLogger(), clockReal(), "l3", WithStore(pg))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	a.Start(ctx)
	if ok, aerr := pg.Advance(ctx, clockReal().Now().UnixMilli()); aerr != nil || !ok {
		t.Fatalf("開機後應已登記、續約得到：%v %v", ok, aerr)
	}
	a.fence.Tick(ctx)
	req := &pb.QueryStatsRequest{
		InterfaceVersion: opsstats.InterfaceVersion, Bucket: pb.Bucket_BUCKET_ALL,
		FromUnixMs: 0, ToUnixMs: 60_000,
	}
	res, err := opsstats.NewService(pg, "l3", clockReal().Now()).Query(ctx, req, opsmetrics.Exclusion{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetCompleteUntilUnixMs() == 0 {
		t.Error("落庫版應回非 0 的完整界線")
	}
	if err := a.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, aerr := pg.Advance(ctx, clockReal().Now().UnixMilli()); aerr != nil || ok {
		t.Errorf("關機後應已標成下線（續約不到）：%v %v", ok, aerr)
	}
}
