// Package statsapi 是營運後台呼叫各遊戲統計端點的連接埠（ADR-0002 §2；統計介面規格 platform/opsmetrics/SPEC.md §2、§7）。
//
// 介面定義在使用端（後台）。經 platform/svclink 的轉接器（LinkClient，ADR-0006）與契約替身（statsfake）都實作它。
package statsapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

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
