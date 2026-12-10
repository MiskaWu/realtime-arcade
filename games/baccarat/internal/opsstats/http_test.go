package opsstats

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

var (
	currentKey  = strings.Repeat("c", 32)
	previousKey = strings.Repeat("p", 32)
)

// gatedBackend 的查詢停在 gate 上，用來占住同時查詢的名額。
type gatedBackend struct {
	entered chan struct{}
	gate    chan struct{}
}

func (*gatedBackend) Describe() *pb.DescribeResponse { return &pb.DescribeResponse{GameId: GameID} }

func (b *gatedBackend) Query(*pb.QueryStatsRequest) (*pb.QueryStatsResponse, error) {
	if b.gate != nil {
		b.entered <- struct{}{}
		<-b.gate
	}
	return &pb.QueryStatsResponse{}, nil
}

func newHandler(b Backend, logs *bytes.Buffer) http.Handler {
	if logs == nil {
		logs = &bytes.Buffer{}
	}
	return Handler(b, NewKeys([]byte(currentKey), []byte(previousKey)), slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

func post(h http.Handler, path, contentType, auth string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, bytes.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func errorOf(t *testing.T, w *httptest.ResponseRecorder) *pb.Error {
	t.Helper()
	var e pb.Error
	var err error
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		err = protojson.Unmarshal(w.Body.Bytes(), &e)
	} else {
		err = proto.Unmarshal(w.Body.Bytes(), &e)
	}
	if err != nil {
		t.Fatalf("錯誤本文解不開：%v", err)
	}
	return &e
}

func mustProto(t *testing.T, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 驗收 S3：沒有金鑰、金鑰錯、格式錯一律 401 且回應相同；目前與上一把都收；驗證在讀本文之前；其他路徑 404。
func TestHandlerNeedsTheOpsKey(t *testing.T) {
	t.Parallel()
	logs := &bytes.Buffer{}
	h := newHandler(&gatedBackend{}, logs)
	body := mustProto(t, &pb.DescribeRequest{})
	var first []byte
	for _, auth := range []string{"", "Bearer " + strings.Repeat("x", 32), "Basic " + currentKey, "Bearer", currentKey, "Bearer " + currentKey + "x"} {
		w := post(h, DescribePath, typeProto, auth, body)
		if w.Code != http.StatusUnauthorized || errorOf(t, w).GetCode() != pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED {
			t.Fatalf("Authorization %q：得 %d", auth, w.Code)
		}
		if first == nil {
			first = w.Body.Bytes()
		} else if !bytes.Equal(first, w.Body.Bytes()) {
			t.Fatalf("缺少與不符的回應要相同（不透露是哪一種）")
		}
	}
	for _, key := range []string{currentKey, previousKey} {
		for _, path := range []string{DescribePath, StatsPath} {
			if w := post(h, path, typeProto, "Bearer "+key, mustProto(t, &pb.QueryStatsRequest{})); w.Code != http.StatusOK {
				t.Fatalf("%s 用正確的金鑰得 %d", path, w.Code)
			}
		}
	}
	// 沒有金鑰時，本文過大、格式不收、路徑不存在都還是 401：驗證在一切之前。
	for _, c := range []struct{ path, ctype string }{{StatsPath, typeProto}, {StatsPath, "text/plain"}, {"/arcadeops/v1/client-reports", typeProto}, {"/metrics", ""}} {
		if w := post(h, c.path, c.ctype, "", make([]byte, 64<<10)); w.Code != http.StatusUnauthorized {
			t.Fatalf("沒有金鑰打 %s（%s）得 %d，應該是 401", c.path, c.ctype, w.Code)
		}
	}
	for _, path := range []string{"/arcadeops/v1/client-reports", "/", "/arcadeops/v1/stats/"} {
		if w := post(h, path, typeProto, "Bearer "+currentKey, nil); w.Code != http.StatusNotFound {
			t.Fatalf("%s 得 %d，應該是 404", path, w.Code)
		}
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, DescribePath, nil)
	r.Header.Set("Authorization", "Bearer "+currentKey)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET 得 %d，應該是 404", w.Code)
	}
	if strings.Contains(logs.String(), currentKey) || strings.Contains(logs.String(), previousKey) {
		t.Fatal("日誌不得記營運金鑰")
	}
	if !NewKeys().Empty() || NewKeys([]byte(currentKey)).Match("") {
		t.Fatal("沒有金鑰時什麼都不收")
	}
}

// 驗收 S3：protobuf 與 protojson 都收、回應用同一種；本文上限；錯誤本文；回應不給快取。
func TestHandlerTransport(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.settle(hms(0, 30), rules.BankerWins, f.bet("r1", alice, rules.AreaBanker, 200))
	h := newHandler(NewService(f.j, "b1", noon), nil)
	auth := "Bearer " + currentKey

	w := post(h, StatsPath, typeProto, auth, mustProto(t, request(nil)))
	var res pb.QueryStatsResponse
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.GetEconomyRows()) != 1 {
		t.Fatalf("protobuf 查詢：%d %v", w.Code, &res)
	}
	if w.Header().Get("Content-Type") != typeProto || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("回應標頭：%v", w.Header())
	}
	js, err := protojson.Marshal(request(nil))
	if err != nil {
		t.Fatal(err)
	}
	w = post(h, StatsPath, "application/json; charset=utf-8", auth, js)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != typeJSON || protojson.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.GetEconomyRows()) != 1 {
		t.Fatalf("JSON 查詢：%d %s", w.Code, w.Body.String())
	}
	cases := []struct {
		name   string
		ctype  string
		body   []byte
		status int
		code   pb.ErrorCode
	}{
		{"不收的內容格式", "text/plain", mustProto(t, request(nil)), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"沒有內容格式", "", mustProto(t, request(nil)), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"本文超過 4 KiB", typeProto, make([]byte, 4<<10+1), http.StatusRequestEntityTooLarge, pb.ErrorCode_ERROR_CODE_PAYLOAD_TOO_LARGE},
		{"本文解不開", typeProto, []byte{0xff, 0xff, 0xff}, http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"範圍沒對齊", typeProto, mustProto(t, request(func(r *pb.QueryStatsRequest) { r.FromUnixMs++ })), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
	}
	for _, c := range cases {
		w := post(h, StatsPath, c.ctype, auth, c.body)
		if w.Code != c.status || errorOf(t, w).GetCode() != c.code {
			t.Fatalf("%s：得 %d %s，應該是 %d %s", c.name, w.Code, errorOf(t, w).GetCode(), c.status, c.code)
		}
	}
}

// 驗收 S3：同時處理的查詢最多 2 個，第 3 個回 503 並帶 retry_after_ms；沒帶金鑰的請求不占名額；名額放出來之後照常。
func TestHandlerLimitsConcurrentQueries(t *testing.T) {
	t.Parallel()
	b := &gatedBackend{entered: make(chan struct{}), gate: make(chan struct{})}
	h := newHandler(b, nil)
	auth := "Bearer " + currentKey
	body := mustProto(t, request(nil))
	var wg sync.WaitGroup
	codes := make(chan int, maxConcurrent)
	for range maxConcurrent {
		wg.Go(func() { codes <- post(h, StatsPath, typeProto, auth, body).Code })
		<-b.entered
	}
	if w := post(h, StatsPath, typeProto, "", body); w.Code != http.StatusUnauthorized {
		t.Fatalf("名額滿了時，沒帶金鑰仍是 401，得 %d", w.Code)
	}
	w := post(h, StatsPath, typeProto, auth, body)
	e := errorOf(t, w)
	if w.Code != http.StatusServiceUnavailable || e.GetCode() != pb.ErrorCode_ERROR_CODE_UNAVAILABLE || e.GetRetryAfterMs() == 0 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("第 3 個查詢：得 %d %v，標頭 %v", w.Code, e, w.Header())
	}
	if w := post(h, DescribePath, typeProto, auth, nil); w.Code != http.StatusOK {
		t.Fatalf("Describe 不占查詢的名額，得 %d", w.Code)
	}
	close(b.gate)
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != http.StatusOK {
			t.Fatalf("占住名額的查詢得 %d", c)
		}
	}
	b.gate = nil
	if w := post(h, StatsPath, typeProto, auth, body); w.Code != http.StatusOK {
		t.Fatalf("名額放出來之後得 %d", w.Code)
	}
}

// 驗收 S3：本文還沒送完的查詢不占名額。先讀完本文（至多 4 KiB）才占同時查詢的名額，有金鑰的人慢慢送本文卡不住別人。
func TestHandlerSlowBodyHoldsNoSlot(t *testing.T) {
	t.Parallel()
	h := newHandler(&gatedBackend{}, nil)
	auth := "Bearer " + currentKey
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for range maxConcurrent {
		body := &stalledBody{reading: make(chan struct{}), gate: gate}
		wg.Go(func() {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, StatsPath, body)
			r.Header.Set("Content-Type", typeProto)
			r.Header.Set("Authorization", auth)
			h.ServeHTTP(httptest.NewRecorder(), r)
		})
		<-body.reading
	}
	if w := post(h, StatsPath, typeProto, auth, mustProto(t, request(nil))); w.Code != http.StatusOK {
		t.Fatalf("%d 個請求的本文還沒送完，另一個查詢要照常回 200，得 %d", maxConcurrent, w.Code)
	}
	close(gate)
	wg.Wait()
}

// stalledBody 第一次被讀時關掉 reading，之後停在 gate 上：模擬慢慢送本文的客戶端。
type stalledBody struct {
	reading chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (b *stalledBody) Read([]byte) (int, error) {
	b.once.Do(func() { close(b.reading) })
	<-b.gate
	return 0, io.EOF
}
