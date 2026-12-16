package gamelink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// 局紀錄的轉接器（ADR-0005 決策 11）：把 gm.MatchRecords 接到遊戲 GM 監聽上唯讀的兩個端點，
// GET <MatchesPath>（清單）與 GET <MatchesPath>/<局號>（明細），經 svclink 讀，兩個位子任一個回就用（讀取不綁位子）。
// 形狀由兩邊共用的樣例定，platform/gm/testdata/matchlink_examples.json；只認樣例上的形狀，其他一律是 ErrUnknown。

// MatchesPath 是局紀錄清單的路徑；一局的明細在 MatchesPath/<局號>。
const MatchesPath = rootPath + "/matches"

// MaxMatchReply 是局紀錄一個回應本文的上限：明細最多 500 筆，一筆一百位元組上下。接局紀錄的 svclink 呼叫端，回應上限要不小於它。
const MaxMatchReply = 256 << 10

const (
	maxPageMatches = 50  // 清單一頁最多幾局
	maxDetailRows  = 500 // 一局的結算加退款最多幾筆（遊戲讀出更多回 503 unavailable）
	maxLabel       = 64  // 目標種類與版本的長度上限
)

// Reader 是局紀錄轉接器用到的 svclink 讀取（*svclink.Client 的 Do）：依序試每個位子，直到有一個握手成功。
type Reader interface {
	Do(ctx context.Context, req svclink.Request) (*svclink.Response, error)
}

// Matches 是一款遊戲經 GM 監聽提供的局紀錄；實作 gm.MatchRecords。可以同時使用。
type Matches struct{ client Reader }

var _ gm.MatchRecords = (*Matches)(nil)

// NewMatches 建局紀錄的轉接器。
func NewMatches(c Reader) *Matches { return &Matches{client: c} }

// Matches 見 gm.MatchRecords。起訖日兩個都給或都不給（服務驗過）；Before 是上一頁的 Next。
func (m *Matches) Matches(ctx context.Context, p gm.PlayerID, r gm.MatchRange) (gm.MatchPage, error) {
	q := url.Values{"player": {string(p)}}
	if r.From != "" || r.To != "" {
		q.Set("from", r.From)
		q.Set("to", r.To)
	}
	if r.Before != "" {
		q.Set("before", r.Before)
	}
	var page struct {
		Matches *[]summary `json:"matches"`
		Next    *string    `json:"next"`
	}
	if err := m.get(ctx, MatchesPath+"?"+q.Encode(), listFailures, &page); err != nil {
		return gm.MatchPage{}, fmt.Errorf("查 %s 的局：%w", p, err)
	}
	if page.Matches == nil || len(*page.Matches) > maxPageMatches || (page.Next != nil && !gm.ValidCursor(*page.Next)) {
		return gm.MatchPage{}, fmt.Errorf("查 %s 的局：清單的形狀不在樣例上：%w", p, ErrUnknown)
	}
	out := gm.MatchPage{Matches: make([]gm.MatchSummary, 0, len(*page.Matches))}
	for _, s := range *page.Matches {
		v, ok := s.value()
		if !ok {
			return gm.MatchPage{}, fmt.Errorf("查 %s 的局：一局的形狀不在樣例上：%w", p, ErrUnknown)
		}
		out.Matches = append(out.Matches, v)
	}
	if page.Next != nil {
		out.Next = *page.Next
	}
	return out, nil
}

// Match 見 gm.MatchRecords。
func (m *Matches) Match(ctx context.Context, p gm.PlayerID, id gm.MatchID) (gm.MatchDetail, error) {
	if !gm.ValidID(string(id)) {
		return gm.MatchDetail{}, fmt.Errorf("局號 %q：%w", id, gm.ErrInvalid)
	}
	var d struct {
		summary
		Settlements *[]settlement `json:"settlements"`
		Refunds     *[]refund     `json:"refunds"`
	}
	path := MatchesPath + "/" + url.PathEscape(string(id)) + "?" + url.Values{"player": {string(p)}}.Encode()
	if err := m.get(ctx, path, detailFailures, &d); err != nil {
		return gm.MatchDetail{}, fmt.Errorf("查 %s 在局 %s：%w", p, id, err)
	}
	head, ok := d.value()
	if !ok || d.Settlements == nil || d.Refunds == nil || len(*d.Settlements)+len(*d.Refunds) > maxDetailRows {
		return gm.MatchDetail{}, fmt.Errorf("查 %s 在局 %s：明細的形狀不在樣例上：%w", p, id, ErrUnknown)
	}
	out := gm.MatchDetail{MatchSummary: head, Settlements: make([]gm.Settlement, 0, len(*d.Settlements)), Refunds: make([]gm.Refund, 0, len(*d.Refunds))}
	for _, s := range *d.Settlements {
		if s.Seq == nil || s.AtMs == nil || s.Bet == nil || s.Payout == nil || !label(s.Target) || !label(s.Build) {
			return gm.MatchDetail{}, fmt.Errorf("查 %s 在局 %s：一筆結算的形狀不在樣例上：%w", p, id, ErrUnknown)
		}
		out.Settlements = append(out.Settlements, gm.Settlement{Seq: *s.Seq, AtMs: *s.AtMs, Bet: *s.Bet, Payout: *s.Payout, Target: *s.Target, Build: *s.Build})
	}
	for _, r := range *d.Refunds {
		if r.Seq == nil || r.AtMs == nil || r.Amount == nil || !label(r.Build) {
			return gm.MatchDetail{}, fmt.Errorf("查 %s 在局 %s：一筆退款的形狀不在樣例上：%w", p, id, ErrUnknown)
		}
		out.Refunds = append(out.Refunds, gm.Refund{Seq: *r.Seq, AtMs: *r.AtMs, Amount: *r.Amount, Build: *r.Build})
	}
	return out, nil
}

// failure 是樣例上確定的失敗：狀態碼與代碼對到 gm 的哨兵錯誤。unavailable 不在表上：它就是沒有確定的結果（ErrUnknown）。
type failure struct {
	status int
	result string
	err    error
}

var listFailures = []failure{
	{http.StatusBadRequest, "invalid", gm.ErrInvalid},
	{http.StatusServiceUnavailable, "busy", gm.ErrMatchesBusy},
}

var detailFailures = append([]failure{{http.StatusNotFound, "not_found", gm.ErrMatchNotFound}}, listFailures...)

// get 送一個讀取：200 把本文嚴格解進 v（只能有表上的欄位、恰好一段 JSON）；其他狀態碼只收 {"result":…}，
// 對到 fails 的回那個錯，其餘（含 503 unavailable）是 ErrUnknown。
func (m *Matches) get(ctx context.Context, path string, fails []failure, v any) error {
	res, err := m.client.Do(ctx, svclink.Request{Method: http.MethodGet, Path: path})
	if err != nil {
		return fmt.Errorf("%w：%w", ErrUnknown, err)
	}
	if len(res.Body) > MaxMatchReply {
		return fmt.Errorf("回應 %d 位元組，超過上限：%w", len(res.Body), ErrUnknown)
	}
	if res.Status == http.StatusOK {
		if !strict(res.Body, v) {
			return fmt.Errorf("回 200，本文看不懂：%w", ErrUnknown)
		}
		return nil
	}
	var rep struct {
		Result string `json:"result"`
	}
	if strict(res.Body, &rep) {
		for _, f := range fails {
			if f.status == res.Status && f.result == rep.Result {
				return f.err
			}
		}
	}
	return fmt.Errorf("遊戲回 %d %q：%w", res.Status, shown(rep.Result), ErrUnknown)
}

// strict 把 b 解進 v：不認得的欄位與多餘的內容都不收。
func strict(b []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && !dec.More()
}

// summary 是清單的一列（明細的開頭也是這些欄位）；指標是為了分出「沒給」與零值，每個欄位都要有。
type summary struct {
	Match        *string `json:"match"`
	EndedAt      *string `json:"ended_at"`
	RulesVersion *int64  `json:"rules_version"`
	Seat         *int64  `json:"seat"`
	Score        *int64  `json:"score"`
	Chips        *int64  `json:"chips"`
	Wagered      *int64  `json:"wagered"`
	PaidOut      *int64  `json:"paid_out"`
}

// utcMillis 是樣例的時間格式：RFC 3339 的 UTC、恰好到毫秒。
var utcMillis = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func (s summary) value() (gm.MatchSummary, bool) {
	if s.Match == nil || s.EndedAt == nil || s.RulesVersion == nil || s.Seat == nil || s.Score == nil || s.Chips == nil || s.Wagered == nil || s.PaidOut == nil {
		return gm.MatchSummary{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, *s.EndedAt)
	if err != nil || !utcMillis.MatchString(*s.EndedAt) || !gm.ValidID(*s.Match) {
		return gm.MatchSummary{}, false
	}
	return gm.MatchSummary{
		Match: gm.MatchID(*s.Match), EndedAt: at.UTC(), RulesVersion: *s.RulesVersion, Seat: *s.Seat,
		Score: *s.Score, Chips: *s.Chips, Wagered: *s.Wagered, PaidOut: *s.PaidOut,
	}, true
}

type settlement struct {
	Seq    *int64  `json:"seq"`
	AtMs   *int64  `json:"at_ms"`
	Bet    *int64  `json:"bet"`
	Payout *int64  `json:"payout"`
	Target *string `json:"target"`
	Build  *string `json:"build"`
}

type refund struct {
	Seq    *int64  `json:"seq"`
	AtMs   *int64  `json:"at_ms"`
	Amount *int64  `json:"amount"`
	Build  *string `json:"build"`
}

// label 驗目標種類與版本：有給、不空、可見的 ASCII、不超過 maxLabel。
func label(s *string) bool {
	if s == nil || *s == "" || len(*s) > maxLabel {
		return false
	}
	for i := range len(*s) {
		if (*s)[i] < 0x21 || (*s)[i] > 0x7e {
			return false
		}
	}
	return true
}
