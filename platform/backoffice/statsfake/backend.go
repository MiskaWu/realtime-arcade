package statsfake

import (
	"context"
	"errors"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// Backend 把替身交給 opsmetrics 的外殼（opsmetrics.NewShell），掛在真的 svclink 監聽上：
// 後台的用戶端測試走的是和遊戲一樣的監聽、外殼、金鑰與範圍檢查，只有統計的實作換成替身。
// 範圍檢查與排除由外殼做；這裡只照外殼交來的排除條件回答。
func (f *Fake) Backend() opsmetrics.Backend { return backend{f} }

type backend struct{ f *Fake }

func (b backend) Describe() *opsv1.DescribeResponse {
	d, _ := b.f.Describe(context.Background(), nil) // 替身的 Describe 不會失敗
	return d
}

func (b backend) Query(_ context.Context, req *opsv1.QueryStatsRequest, ex opsmetrics.Exclusion) (*opsv1.QueryStatsResponse, error) {
	b.f.mu.Lock()
	n := len(b.f.requests)
	b.f.requests = append(b.f.requests, proto.Clone(req).(*opsv1.QueryStatsRequest))
	fail := b.f.fail
	b.f.mu.Unlock()
	if fail != nil {
		if err := fail(n, req); err != nil {
			return nil, toShell(err)
		}
	}
	res, err := b.f.query(req, ex.EmptyDrill())
	if err != nil {
		return nil, toShell(err)
	}
	return res, nil
}

// toShell 把替身的錯誤換成外殼認得的 *opsmetrics.Error；其他錯誤原樣交給外殼（它回 503）。
func toShell(err error) error {
	var e *statsapi.Error
	if errors.As(err, &e) {
		return &opsmetrics.Error{Status: e.HTTPStatus, Code: e.Code, Message: e.Message}
	}
	return err
}
