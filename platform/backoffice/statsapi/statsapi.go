// Package statsapi 是營運後台呼叫各遊戲統計端點的連接埠（ADR-0002 §2；統計介面規格 platform/opsmetrics/SPEC.md §2、§7）。
//
// 介面定義在使用端（後台），HTTP 轉接器與契約替身（statsfake）都實作它。
package statsapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// InterfaceVersion 是後台支援的統計介面版本（SPEC §8）。
const InterfaceVersion = 1

// Client 是一款遊戲的 GameStatsService。
type Client interface {
	Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error)
	QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error)
}

// Synthetic 是「這個用戶端回的是示範資料」的標記：契約替身實作它，真的統計端點不實作。
// 後台只要有一款的用戶端是示範資料，整頁就走示範模式，頁首標明不是實際營運數字（見 backoffice.DemoNotice）。
// 標記跟著資料來源走，進入點不用另外記得打開示範模式。
type Synthetic interface {
	Synthetic() bool
}

// ErrResponseTooLarge 是回應本文超過上限。
var ErrResponseTooLarge = errors.New("統計端點的回應過大")

// Error 是統計端點回的錯誤（SPEC §7）。以 HTTP 狀態碼為準；本文解不開時 Code 是 UNSPECIFIED。
type Error struct {
	HTTPStatus int
	Code       opsv1.ErrorCode
	Message    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("統計端點回 %d %s：%s", e.HTTPStatus, e.Code, e.Message)
}

// IsVersionMismatch 回報這個錯誤是否表示「介面版本不符」（SPEC §4 顯示狀態第 1 列）：
// 不支援的 interface_version，或遊戲不認得後台送的值（INVALID_ARGUMENT）。
func IsVersionMismatch(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	if e.HTTPStatus != http.StatusBadRequest {
		return false
	}
	return e.Code == opsv1.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION || e.Code == opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT
}

// 回應本文的上限：列數上限 10,000（SPEC §4）乘上每列不到 1 KiB 的量級，留足餘裕。
const maxResponseBytes = 32 << 20

// HTTPClient 經統計監聽埠呼叫一款遊戲（SPEC §2：POST、application/x-protobuf、Bearer 營運金鑰）。
type HTTPClient struct {
	BaseURL string // 例如 http://memory-rush:9100；只走本專案的內部網路
	Key     string // 營運金鑰；不寫進日誌
	HTTP    *http.Client
}

// NewHTTPClient 建立一個帶等待上限的用戶端。
func NewHTTPClient(baseURL, key string) *HTTPClient {
	return &HTTPClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Key:     key,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Describe 呼叫 /arcadeops/v1/describe。
func (c *HTTPClient) Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	out := &opsv1.DescribeResponse{}
	if err := c.call(ctx, "/arcadeops/v1/describe", req, out); err != nil {
		return nil, err
	}
	return out, nil
}

// QueryStats 呼叫 /arcadeops/v1/stats。
func (c *HTTPClient) QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	out := &opsv1.QueryStatsResponse{}
	if err := c.call(ctx, "/arcadeops/v1/stats", req, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *HTTPClient) call(ctx context.Context, path string, in, out proto.Message) error {
	body, err := proto.Marshal(in)
	if err != nil {
		return fmt.Errorf("編碼請求: %w", err)
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("建立請求: %w", err)
	}
	hreq.Header.Set("Content-Type", "application/x-protobuf")
	hreq.Header.Set("Accept", "application/x-protobuf")
	hreq.Header.Set("Authorization", "Bearer "+c.Key)
	resp, err := c.HTTP.Do(hreq)
	if err != nil {
		return fmt.Errorf("呼叫統計端點 %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("讀取回應 %s: %w", path, err)
	}
	if len(raw) > maxResponseBytes {
		return fmt.Errorf("%w: %s 超過 %d 位元組", ErrResponseTooLarge, path, maxResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		e := &Error{HTTPStatus: resp.StatusCode}
		var pe opsv1.Error
		// 本文解不開（例如前面的共用中介層回它自己的本文）時，照狀態碼處理（SPEC §2、§7）。
		if proto.Unmarshal(raw, &pe) == nil {
			e.Code, e.Message = pe.GetCode(), pe.GetMessage()
		}
		return e
	}
	if err := proto.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解碼回應 %s: %w", path, err)
	}
	return nil
}
