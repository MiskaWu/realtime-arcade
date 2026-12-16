package gamelink_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// matchCase 是 platform/gm/testdata/matchlink_examples.json 的一筆：遊戲的處理程式測試與這裡讀同一份。
type matchCase struct {
	Name   string            `json:"name"`
	Path   string            `json:"path"`
	Query  map[string]string `json:"query"`
	Status int               `json:"status"`
	Reply  json.RawMessage   `json:"reply"`
	Result string            `json:"result"`
}

func loadMatchCases(t *testing.T) []matchCase {
	t.Helper()
	b, err := os.ReadFile("../testdata/matchlink_examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		About string      `json:"about"`
		Cases []matchCase `json:"cases"`
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil || len(f.Cases) == 0 {
		t.Fatalf("讀樣例：%v（%d 筆）", err, len(f.Cases))
	}
	return f.Cases
}

// fakeReader 是假的 svclink 讀取：記下請求，回固定的狀態碼與本文（或錯誤）。
type fakeReader struct {
	status int
	body   []byte
	err    error
	got    []svclink.Request
}

func (f *fakeReader) Do(_ context.Context, req svclink.Request) (*svclink.Response, error) {
	f.got = append(f.got, req)
	if f.err != nil {
		return nil, f.err
	}
	return &svclink.Response{Status: f.status, Body: f.body}, nil
}

// call 照樣例的路徑呼叫轉接器：/gm/v1/matches 是清單，/gm/v1/matches/<局號> 是明細。
func call(t *testing.T, m *gamelink.Matches, c matchCase) (any, error) {
	t.Helper()
	p := gm.PlayerID(c.Query["player"])
	if id, ok := strings.CutPrefix(c.Path, gamelink.MatchesPath+"/"); ok {
		return m.Match(t.Context(), p, gm.MatchID(id))
	}
	if c.Path != gamelink.MatchesPath {
		t.Fatalf("%s：樣例的路徑 %q 不是清單也不是明細", c.Name, c.Path)
	}
	return m.Matches(t.Context(), p, gm.MatchRange{From: c.Query["from"], To: c.Query["to"], Before: c.Query["before"]})
}

// 驗收 ML8：每一筆樣例照順序送：轉接器只送 GET、路徑與查詢參數和樣例相同；成功的回應讀出來再照樣例的形狀寫回去，
// 和樣例的本文一模一樣（每個欄位都對到）；失敗的對到 gm 的哨兵錯誤，unavailable 是查不到確定的結果。
func TestMatchExamples(t *testing.T) {
	t.Parallel()
	errs := map[string]error{"not_found": gm.ErrMatchNotFound, "invalid": gm.ErrInvalid, "busy": gm.ErrMatchesBusy, "unavailable": gamelink.ErrUnknown}
	for _, c := range loadMatchCases(t) {
		f := &fakeReader{status: c.Status, body: c.Reply}
		got, err := call(t, gamelink.NewMatches(f), c)
		if len(f.got) != 1 {
			t.Fatalf("%s：送了 %d 個請求", c.Name, len(f.got))
		}
		req := f.got[0]
		path, raw, _ := strings.Cut(req.Path, "?")
		q, perr := url.ParseQuery(raw)
		want := url.Values{}
		for k, v := range c.Query {
			want.Set(k, v)
		}
		if req.Method != http.MethodGet || len(req.Body) != 0 || path != c.Path || perr != nil || !reflect.DeepEqual(q, want) {
			t.Errorf("%s：送出 %s %s（本文 %d 位元組），要 GET %s?%s", c.Name, req.Method, req.Path, len(req.Body), c.Path, want.Encode())
		}
		switch c.Result {
		case "page", "detail":
			if err != nil {
				t.Errorf("%s：%v", c.Name, err)
				continue
			}
			var back, orig any
			_ = json.Unmarshal(encode(t, got), &back)
			_ = json.Unmarshal(c.Reply, &orig)
			if !reflect.DeepEqual(back, orig) {
				t.Errorf("%s：讀出來寫回去是 %s，樣例是 %s", c.Name, encode(t, got), c.Reply)
			}
		default:
			if want, ok := errs[c.Result]; !ok || !errors.Is(err, want) {
				t.Errorf("%s：要 %v，得到 %v", c.Name, want, err)
			}
		}
	}
}

// encode 把轉接器讀出來的值照樣例的形狀寫成 JSON（測試自己寫，不用轉接器的型別：漏讀一個欄位這裡就對不上）。
func encode(t *testing.T, v any) []byte {
	t.Helper()
	row := func(s gm.MatchSummary) map[string]any {
		return map[string]any{
			"match": s.Match, "ended_at": s.EndedAt.UTC().Format("2006-01-02T15:04:05.000Z"), "rules_version": s.RulesVersion,
			"seat": s.Seat, "score": s.Score, "chips": s.Chips, "wagered": s.Wagered, "paid_out": s.PaidOut,
		}
	}
	var out map[string]any
	switch x := v.(type) {
	case gm.MatchPage:
		rows := make([]any, 0, len(x.Matches))
		for _, s := range x.Matches {
			rows = append(rows, row(s))
		}
		out = map[string]any{"matches": rows}
		if x.Next != "" {
			out["next"] = x.Next
		}
	case gm.MatchDetail:
		out = row(x.MatchSummary)
		ss, rs := make([]any, 0, len(x.Settlements)), make([]any, 0, len(x.Refunds))
		for _, s := range x.Settlements {
			ss = append(ss, map[string]any{"seq": s.Seq, "at_ms": s.AtMs, "bet": s.Bet, "payout": s.Payout, "target": s.Target, "build": s.Build})
		}
		for _, r := range x.Refunds {
			rs = append(rs, map[string]any{"seq": r.Seq, "at_ms": r.AtMs, "amount": r.Amount, "build": r.Build})
		}
		out["settlements"], out["refunds"] = ss, rs
	default:
		t.Fatalf("不認得的結果 %T", v)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 驗收 ML8：不在樣例上的回應一律是查不到確定的結果（ErrUnknown），不猜、不回半截。
func TestMatchUnknownRepliesAreUnknown(t *testing.T) {
	t.Parallel()
	var page, detail matchCase
	for _, c := range loadMatchCases(t) {
		switch {
		case c.Result == "page" && page.Name == "":
			page = c
		case c.Result == "detail" && detail.Name == "":
			detail = c
		}
	}
	edit := func(c matchCase, f func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(c.Reply, &m); err != nil {
			t.Fatal(err)
		}
		f(m)
		b, _ := json.Marshal(m)
		return b
	}
	first := func(m map[string]any, list string) map[string]any { return m[list].([]any)[0].(map[string]any) }
	many := func(n int, item func(i int) any) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = item(i)
		}
		return out
	}
	cases := []struct {
		name   string
		c      matchCase
		status int
		body   []byte
	}{
		{"清單多一個欄位", page, 200, edit(page, func(m map[string]any) { m["total"] = 2 })},
		{"清單少了 matches", page, 200, edit(page, func(m map[string]any) { delete(m, "matches") })},
		{"matches 是 null", page, 200, edit(page, func(m map[string]any) { m["matches"] = nil })},
		{"一局多一個欄位（例如名稱）", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["name"] = "小明" })},
		{"一局少了座位", page, 200, edit(page, func(m map[string]any) { delete(first(m, "matches"), "seat") })},
		{"分數不是整數", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["score"] = 1.5 })},
		{"分數是字串", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["score"] = "1840" })},
		{"結束時間不是 UTC", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["ended_at"] = "2026-12-16T11:12:45.123+08:00" })},
		{"結束時間沒有毫秒", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["ended_at"] = "2026-12-16T03:12:45Z" })},
		{"局號不合格式", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["match"] = "a/b" })},
		{"局號是 ..", page, 200, edit(page, func(m map[string]any) { first(m, "matches")["match"] = ".." })},
		{"游標是空字串", page, 200, edit(page, func(m map[string]any) { m["next"] = "" })},
		{"游標不合格式", page, 200, edit(page, func(m map[string]any) { m["next"] = "a b" })},
		{"超過 50 局", page, 200, edit(page, func(m map[string]any) {
			m["matches"] = many(51, func(int) any { return first(m, "matches") })
		})},
		{"成功卻帶 result", page, 200, edit(page, func(m map[string]any) { m["result"] = "ok" })},
		{"明細少了退款", detail, 200, edit(detail, func(m map[string]any) { delete(m, "refunds") })},
		{"結算多一個欄位", detail, 200, edit(detail, func(m map[string]any) { first(m, "settlements")["ip"] = "192.0.2.1" })},
		{"結算的目標種類是空的", detail, 200, edit(detail, func(m map[string]any) { first(m, "settlements")["target"] = "" })},
		{"退款少了版本", detail, 200, edit(detail, func(m map[string]any) { delete(first(m, "refunds"), "build") })},
		{"結算加退款超過 500 筆", detail, 200, edit(detail, func(m map[string]any) {
			m["settlements"] = many(501, func(i int) any {
				return map[string]any{"seq": i, "at_ms": 1, "bet": 1, "payout": 0, "target": "ssd", "build": "v1"}
			})
		})},
		{"本文後面還有東西", page, 200, append(append([]byte{}, page.Reply...), []byte(` {}`)...)},
		{"本文超過上限", page, 200, []byte(`{"matches":[],"next":"` + strings.Repeat("a", 300<<10) + `"}`)},
		{"清單回 404", page, 404, []byte(`{"result":"not_found"}`)},
		{"不認得的代碼", detail, 503, []byte(`{"result":"later"}`)},
		{"錯誤帶多的欄位", detail, 400, []byte(`{"result":"invalid","why":"x"}`)},
		{"500", detail, 500, []byte(`{"result":"unavailable"}`)},
		{"看不懂的本文", detail, 200, []byte(`<html>`)},
	}
	for _, k := range cases {
		f := &fakeReader{status: k.status, body: k.body}
		if _, err := call(t, gamelink.NewMatches(f), k.c); !errors.Is(err, gamelink.ErrUnknown) {
			t.Errorf("%s：要 ErrUnknown，得到 %v", k.name, err)
		}
	}
	f := &fakeReader{err: svclink.ErrNotDelivered}
	if _, err := call(t, gamelink.NewMatches(f), page); !errors.Is(err, gamelink.ErrUnknown) {
		t.Errorf("連不上：要 ErrUnknown，得到 %v", err)
	}
}

// 驗收 ML8：經 svclink 讀，兩個位子任一個回就用：位子 a 的別名查不到時，查到位子 b 的結果。
func TestMatchesUseEitherSlot(t *testing.T) {
	t.Parallel()
	var page matchCase
	for _, c := range loadMatchCases(t) {
		if c.Result == "page" {
			page = c
			break
		}
	}
	w := newWorld(t)
	h := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write(page.Reply)
	})
	bundle := w.ca.Bundle(t, gameID, svclink.RoleServer)
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: bundle, Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Caller: gmID, Scope: svclink.ScopeControl(),
		Slot: "b", PerSource: 4, Now: svclinktest.Now,
	},
		svclink.Read("GET "+gamelink.MatchesPath, svclink.Plain(h)),
		svclink.Read("GET "+gamelink.MatchesPath+"/{match}", svclink.Plain(h)),
	)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	w.mu.Lock()
	w.hosts["b"] = netip.MustParseAddrPort(a.String())
	w.mu.Unlock()
	m := gamelink.NewMatches(w.client("a", "b"))
	got, err := m.Matches(t.Context(), gm.PlayerID(page.Query["player"]), gm.MatchRange{From: page.Query["from"], To: page.Query["to"]})
	if err != nil || len(got.Matches) == 0 {
		t.Fatalf("位子 a 不在、位子 b 在：%+v、%v", got, err)
	}
}
