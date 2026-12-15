package statsapi

import (
	"context"
	"fmt"
	"net/http"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// MaxResponseBytes 是回應本文的上限：列數上限 10,000（SPEC §4）乘上每列不到 1 KiB 的量級，留足餘裕。
// 建 svclink.ClientConfig 時帶這個值（svclink 的預設 8 MiB 不夠）。
const MaxResponseBytes = 32 << 20

// LinkClient 經 platform/svclink 呼叫一款遊戲的統計監聽（ADR-0006 決策 2、3；SPEC §2：POST、application/x-protobuf、Bearer 營運金鑰）。
// 雙向憑證確認對方是那一款、對方確認我們是營運後台；營運金鑰是第二道（ADR-0006 決策 7）。
type LinkClient struct {
	link *svclink.Client
	key  string // 營運金鑰；不寫進日誌與錯誤
}

// NewLinkClient 用一條已經設定好身分與位子別名的 svclink 連線建立用戶端。
func NewLinkClient(link *svclink.Client, key string) *LinkClient {
	return &LinkClient{link: link, key: key}
}

// Describe 呼叫 /arcadeops/v1/describe。
func (c *LinkClient) Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	out := &opsv1.DescribeResponse{}
	if err := c.call(ctx, opsmetrics.DescribePath, req, out); err != nil {
		return nil, err
	}
	return out, nil
}

// QueryStats 呼叫 /arcadeops/v1/stats。
func (c *LinkClient) QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	out := &opsv1.QueryStatsResponse{}
	if err := c.call(ctx, opsmetrics.StatsPath, req, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *LinkClient) call(ctx context.Context, path string, in, out proto.Message) error {
	body, err := proto.Marshal(in)
	if err != nil {
		return fmt.Errorf("編碼請求: %w", err)
	}
	res, err := c.link.Do(ctx, svclink.Request{
		Method: http.MethodPost,
		Path:   path,
		Header: http.Header{
			"Content-Type":  {"application/x-protobuf"},
			"Accept":        {"application/x-protobuf"},
			"Authorization": {"Bearer " + c.key},
		},
		Body: body,
	})
	if err != nil {
		return fmt.Errorf("呼叫統計監聽 %s: %w", path, err)
	}
	ReportOrigin(ctx, Origin{Slot: res.Header.Get(svclink.HeaderSlot), Boot: res.Header.Get(svclink.HeaderBoot)})
	if res.Status != http.StatusOK {
		e := &Error{HTTPStatus: res.Status}
		var pe opsv1.Error
		// 本文解不開時照狀態碼處理（SPEC §2、§7）。
		if proto.Unmarshal(res.Body, &pe) == nil {
			e.Code, e.Message = pe.GetCode(), pe.GetMessage()
		}
		return e
	}
	if err := proto.Unmarshal(res.Body, out); err != nil {
		return fmt.Errorf("解碼回應 %s: %w", path, err)
	}
	return nil
}

// Origin 是一個回應的回應者：svclink 的位子與開機編號（svclink.HeaderSlot、HeaderBoot）。
// 記憶體儲存的遊戲靠開機編號分出回應來自哪一次啟動（SPEC §4）；沒經過 svclink 的用戶端（替身、示範）留空。
type Origin struct {
	Slot, Boot string
}

type originKey struct{}

// WithOrigin 讓這個 context 底下的下一個呼叫把回應者記進回傳的 Origin（遊戲回錯誤時也記）。一個 Origin 只給一個呼叫用。
func WithOrigin(ctx context.Context) (context.Context, *Origin) {
	o := &Origin{}
	return context.WithValue(ctx, originKey{}, o), o
}

// ReportOrigin 是用戶端回報這個呼叫的回應者；ctx 沒有 WithOrigin 時什麼都不做。
func ReportOrigin(ctx context.Context, o Origin) {
	if p, ok := ctx.Value(originKey{}).(*Origin); ok {
		*p = o
	}
}
