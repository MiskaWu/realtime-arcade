package opsmetrics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

var (
	currentKey  = strings.Repeat("c", 32)
	previousKey = strings.Repeat("p", 32)
	auth        = "Bearer " + currentKey
)

// fakeBackend 記下收到的請求與排除條件；gate 不是 nil 時查詢停在上面，用來占住同時查詢的名額。
type fakeBackend struct {
	mu      sync.Mutex
	calls   int
	got     *pb.QueryStatsRequest
	ex      Exclusion
	res     *pb.QueryStatsResponse
	err     error
	entered chan struct{}
	gate    chan struct{}
}

func (*fakeBackend) Describe() *pb.DescribeResponse {
	return &pb.DescribeResponse{GameId: "g", TheoreticalRtps: []*pb.TheoreticalRtp{{RtpVersion: "v1", BetType: "only-humans"}}}
}

func (b *fakeBackend) Query(_ context.Context, req *pb.QueryStatsRequest, ex Exclusion) (*pb.QueryStatsResponse, error) {
	b.mu.Lock()
	b.calls++
	b.got, b.ex = req, ex
	gate, res, err := b.gate, b.res, b.err
	b.mu.Unlock()
	if gate != nil {
		b.entered <- struct{}{}
		<-gate
	}
	if err != nil {
		return nil, err
	}
	if res == nil {
		return &pb.QueryStatsResponse{}, nil
	}
	out, _ := proto.Clone(res).(*pb.QueryStatsResponse)
	return out, nil
}

func (b *fakeBackend) seen() (int, *pb.QueryStatsRequest, Exclusion) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls, b.got, b.ex
}

// mustKeys 建一組營運金鑰；測試用的金鑰都夠長，失敗就是測試寫錯了。
func mustKeys(keys ...[]byte) *Keys {
	k, err := NewKeys(keys...)
	if err != nil {
		panic(err)
	}
	return k
}

// newTestShell 是掛著目前與上一把營運金鑰的一個監聽的處理程式。
func newTestShell(b Backend, logs *bytes.Buffer) svclink.Handler {
	if logs == nil {
		logs = &bytes.Buffer{}
	}
	return keyed{newShell(b, slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))), mustKeys([]byte(currentKey), []byte(previousKey))}
}

// nilBackend 的查詢回 (nil, nil)：遊戲寫錯時外殼也要回 §7 的錯誤本文，不斷線。
type nilBackend struct{}

func (nilBackend) Describe() *pb.DescribeResponse { return &pb.DescribeResponse{} }

func (nilBackend) Query(context.Context, *pb.QueryStatsRequest, Exclusion) (*pb.QueryStatsResponse, error) {
	return nil, nil //nolint:nilnil // 刻意模擬寫錯的遊戲
}

func send(h svclink.Handler, scope svclink.Scope, method, path, ctype, authz string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, body)
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	if authz != "" {
		r.Header.Set("Authorization", authz)
	}
	w := httptest.NewRecorder()
	h.ServeScoped(w, r, scope)
	return w
}

func post(h svclink.Handler, scope svclink.Scope, path, ctype, authz string, body []byte) *httptest.ResponseRecorder {
	return send(h, scope, http.MethodPost, path, ctype, authz, bytes.NewReader(body))
}

func errorOf(t *testing.T, w *httptest.ResponseRecorder) *pb.Error {
	t.Helper()
	var e pb.Error
	var err error
	if strings.HasPrefix(w.Header().Get("Content-Type"), typeJSON) {
		err = protojson.Unmarshal(w.Body.Bytes(), &e)
	} else {
		err = proto.Unmarshal(w.Body.Bytes(), &e)
	}
	if err != nil {
		t.Fatalf("錯誤本文解不開（%d %q）：%v", w.Code, w.Body.String(), err)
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

func mustJSON(t *testing.T, m proto.Message) []byte {
	t.Helper()
	b, err := protojson.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ptr(s string) *string { return &s }

// botQuery 是 backoffice 範圍收的形狀：演練 bot、依 drill_id 分組。
func botQuery() *pb.QueryStatsRequest {
	return &pb.QueryStatsRequest{
		Filter:  &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_BOT},
		GroupBy: []pb.Dimension{pb.Dimension_DIMENSION_DRILL_ID},
	}
}

// 驗收 SL10：沒有金鑰、金鑰錯、格式錯一律 401 且回應相同；目前與上一把都收；驗證在讀本文之前；GET 在驗完金鑰之後 404。
func TestShellNeedsTheOpsKey(t *testing.T) {
	t.Parallel()
	logs := &bytes.Buffer{}
	b := &fakeBackend{}
	h := newTestShell(b, logs)
	bo := svclink.ScopeBackoffice()
	body := mustProto(t, &pb.DescribeRequest{})
	var first []byte
	for _, a := range []string{"", "Bearer " + strings.Repeat("x", 32), "Basic " + currentKey, "Bearer", currentKey, "Bearer " + currentKey + "x"} {
		w := post(h, bo, DescribePath, typeProto, a, body)
		if w.Code != http.StatusUnauthorized || errorOf(t, w).GetCode() != pb.ErrorCode_ERROR_CODE_UNAUTHENTICATED {
			t.Fatalf("Authorization %q：得 %d", a, w.Code)
		}
		if first == nil {
			first = w.Body.Bytes()
		} else if !bytes.Equal(first, w.Body.Bytes()) {
			t.Fatal("缺少與不符的回應要相同（不透露是哪一種）")
		}
	}
	for _, key := range []string{currentKey, previousKey} {
		if w := post(h, bo, DescribePath, typeProto, "Bearer "+key, body); w.Code != http.StatusOK {
			t.Fatalf("Describe 用正確的金鑰得 %d", w.Code)
		}
		if w := post(h, bo, StatsPath, typeProto, "Bearer "+key, mustProto(t, botQuery())); w.Code != http.StatusOK {
			t.Fatalf("QueryStats 用正確的金鑰得 %d %s", w.Code, w.Body.String())
		}
	}
	// 沒有金鑰時，本文過大、格式不收、方法不對都還是 401：驗證在一切之前。
	for _, c := range []struct{ method, ctype string }{{http.MethodPost, typeProto}, {http.MethodPost, "text/plain"}, {http.MethodGet, ""}} {
		if w := send(h, bo, c.method, StatsPath, c.ctype, "", bytes.NewReader(make([]byte, 64<<10))); w.Code != http.StatusUnauthorized {
			t.Fatalf("沒有金鑰 %s（%s）得 %d，應該是 401", c.method, c.ctype, w.Code)
		}
	}
	for _, path := range []string{DescribePath, StatsPath} {
		if w := send(h, bo, http.MethodGet, path, "", auth, nil); w.Code != http.StatusNotFound {
			t.Fatalf("GET %s 得 %d，應該是 404", path, w.Code)
		}
	}
	if strings.Contains(logs.String(), currentKey) || strings.Contains(logs.String(), previousKey) {
		t.Fatal("日誌不得記營運金鑰")
	}
	if !mustKeys().Empty() || mustKeys([]byte(currentKey)).Match("") || (*Keys)(nil).Match(currentKey) {
		t.Fatal("沒有金鑰時什麼都不收")
	}
	// 最短長度在外殼這裡檢查一次（SPEC §2：至少 32 位元組），各遊戲不用各自記得；空的略過（沒設上一把）。
	if _, err := NewKeys([]byte(currentKey), []byte(strings.Repeat("s", 31))); !errors.Is(err, ErrKeyTooShort) {
		t.Fatalf("31 位元組的金鑰要被拒：%v", err)
	}
	if k, err := NewKeys([]byte(currentKey), nil); err != nil || !k.Match(currentKey) {
		t.Fatalf("空的上一把要略過：%v", err)
	}
}

// 驗收 SL10：protobuf 與 protojson 都收、回應用同一種；本文上限；錯誤本文；回應不給快取；遊戲回的錯誤照原樣。
func TestShellTransport(t *testing.T) {
	t.Parallel()
	b := &fakeBackend{res: &pb.QueryStatsResponse{EconomyRows: []*pb.EconomyRow{{Dimensions: &pb.Dimensions{DrillId: "d1"}}}}}
	h := newTestShell(b, nil)
	bo := svclink.ScopeBackoffice()

	w := post(h, bo, StatsPath, typeProto, auth, mustProto(t, botQuery()))
	var res pb.QueryStatsResponse
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.GetEconomyRows()) != 1 {
		t.Fatalf("protobuf 查詢：%d %v", w.Code, &res)
	}
	if w.Header().Get("Content-Type") != typeProto || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("回應標頭：%v", w.Header())
	}
	w = post(h, bo, StatsPath, "application/json; charset=utf-8", auth, mustJSON(t, botQuery()))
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
		{"不收的內容格式", "text/plain", mustProto(t, botQuery()), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"沒有內容格式", "", mustProto(t, botQuery()), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"本文超過 4 KiB", typeProto, make([]byte, 4<<10+1), http.StatusRequestEntityTooLarge, pb.ErrorCode_ERROR_CODE_PAYLOAD_TOO_LARGE},
		{"本文解不開", typeProto, []byte{0xff, 0xff, 0xff}, http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
		{"JSON 解不開", typeJSON, []byte("{"), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT},
	}
	for _, c := range cases {
		cw := post(h, bo, StatsPath, c.ctype, auth, c.body)
		if cw.Code != c.status || errorOf(t, cw).GetCode() != c.code {
			t.Fatalf("%s：得 %d %s，應該是 %d %s", c.name, cw.Code, errorOf(t, cw).GetCode(), c.status, c.code)
		}
	}
	// 剛好 4 KiB 的本文照收（解不開是另一回事：這裡用可解的填充）。
	big := botQuery()
	for n := maxBodyBytes; n > 0 && len(mustProto(t, big)) != maxBodyBytes; n-- {
		big.Filter.DrillId = ptr(strings.Repeat("d", n))
	}
	if n := len(mustProto(t, big)); n != maxBodyBytes {
		t.Fatalf("填充算錯：%d 位元組", n)
	}
	if bw := post(h, bo, StatsPath, typeProto, auth, mustProto(t, big)); bw.Code != http.StatusOK {
		t.Fatalf("剛好 4 KiB：得 %d %s", bw.Code, bw.Body.String())
	}

	// 遊戲回 *Error（含包過一層的）照它的狀態碼與錯誤碼；其他錯誤回 503，不把內部訊息交出去。
	tooMany := &Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS, Message: "列數過多"}
	for _, err := range []error{tooMany, fmt.Errorf("查詢：%w", tooMany)} {
		b.mu.Lock()
		b.err = err
		b.mu.Unlock()
		ew := post(h, bo, StatsPath, typeProto, auth, mustProto(t, botQuery()))
		if e := errorOf(t, ew); ew.Code != http.StatusBadRequest || e.GetCode() != pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS || e.GetMessage() != "列數過多" {
			t.Fatalf("遊戲的錯誤：%d %v", ew.Code, e)
		}
	}
	b.mu.Lock()
	b.err = errors.New("資料庫連線 10.0.0.5 斷了")
	b.mu.Unlock()
	w = post(h, bo, StatsPath, typeProto, auth, mustProto(t, botQuery()))
	if e := errorOf(t, w); w.Code != http.StatusServiceUnavailable || e.GetCode() != pb.ErrorCode_ERROR_CODE_UNAVAILABLE || e.GetRetryAfterMs() == 0 || strings.Contains(e.GetMessage(), "10.0.0.5") {
		t.Fatalf("其他錯誤：%d %v", w.Code, e)
	}
}

// 驗收 SL10：同時處理的查詢最多 2 個，第 3 個回 503 並帶 retry_after_ms；沒帶金鑰的請求不占名額；Describe 不占名額；放出來之後照常。
func TestShellLimitsConcurrentQueries(t *testing.T) {
	t.Parallel()
	b := &fakeBackend{entered: make(chan struct{}), gate: make(chan struct{})}
	h := newTestShell(b, nil)
	bo := svclink.ScopeBackoffice()
	body := mustProto(t, botQuery())
	var wg sync.WaitGroup
	codes := make(chan int, maxConcurrent)
	for range maxConcurrent {
		wg.Go(func() { codes <- post(h, bo, StatsPath, typeProto, auth, body).Code })
		<-b.entered
	}
	if w := post(h, bo, StatsPath, typeProto, "", body); w.Code != http.StatusUnauthorized {
		t.Fatalf("名額滿了時，沒帶金鑰仍是 401，得 %d", w.Code)
	}
	w := post(h, bo, StatsPath, typeProto, auth, body)
	e := errorOf(t, w)
	if w.Code != http.StatusServiceUnavailable || e.GetCode() != pb.ErrorCode_ERROR_CODE_UNAVAILABLE || e.GetRetryAfterMs() == 0 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("第 3 個查詢：得 %d %v，標頭 %v", w.Code, e, w.Header())
	}
	if w := post(h, bo, DescribePath, typeProto, auth, nil); w.Code != http.StatusOK {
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
	b.mu.Lock()
	b.gate = nil
	b.mu.Unlock()
	if w := post(h, bo, StatsPath, typeProto, auth, body); w.Code != http.StatusOK {
		t.Fatalf("名額放出來之後得 %d", w.Code)
	}
}

// 驗收 SL10：本文還沒送完的查詢不占名額。
func TestShellSlowBodyHoldsNoSlot(t *testing.T) {
	t.Parallel()
	h := newTestShell(&fakeBackend{}, nil)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for range maxConcurrent {
		body := &stalledBody{reading: make(chan struct{}), gate: gate}
		wg.Go(func() { send(h, svclink.ScopeBackoffice(), http.MethodPost, StatsPath, typeProto, auth, body) })
		<-body.reading
	}
	if w := post(h, svclink.ScopeBackoffice(), StatsPath, typeProto, auth, mustProto(t, botQuery())); w.Code != http.StatusOK {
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

// 驗收 SL11：外殼的順序是金鑰 401、本文 413、解開 400、範圍 403、名額 503。名額滿了時，範圍外的請求仍是 403、解不開的仍是 400。
func TestShellOrder(t *testing.T) {
	t.Parallel()
	b := &fakeBackend{entered: make(chan struct{}), gate: make(chan struct{})}
	h := newTestShell(b, nil)
	bo := svclink.ScopeBackoffice()
	human := mustProto(t, &pb.QueryStatsRequest{Filter: &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_HUMAN}})
	var wg sync.WaitGroup
	for range maxConcurrent {
		wg.Go(func() { post(h, bo, StatsPath, typeProto, auth, mustProto(t, botQuery())) })
		<-b.entered
	}
	cases := []struct {
		name   string
		authz  string
		body   []byte
		status int
	}{
		{"沒金鑰、本文過大", "", make([]byte, 64<<10), http.StatusUnauthorized},
		{"本文過大、解不開", auth, make([]byte, 4<<10+1), http.StatusRequestEntityTooLarge},
		{"解不開", auth, []byte{0xff}, http.StatusBadRequest},
		{"範圍外，名額滿", auth, human, http.StatusForbidden},
		{"範圍內，名額滿", auth, mustProto(t, botQuery()), http.StatusServiceUnavailable},
	}
	for _, c := range cases {
		if w := post(h, bo, StatsPath, typeProto, c.authz, c.body); w.Code != c.status {
			t.Errorf("%s：得 %d，應該是 %d", c.name, w.Code, c.status)
		}
	}
	// 內容格式在讀完本文之後才判斷：本文過大又是不收的格式，回的是 413。
	if w := send(h, bo, http.MethodPost, StatsPath, "text/plain", auth, bytes.NewReader(make([]byte, 4<<10+1))); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("本文過大、格式不收：得 %d，應該是 413", w.Code)
	}
	close(b.gate)
	wg.Wait()
	if calls, _, _ := b.seen(); calls != maxConcurrent {
		t.Fatalf("只有占住名額的兩個查詢進到遊戲，得 %d 次", calls)
	}
}

// 驗收 SL11：同時查詢的名額是每個執行個體 2 個（SPEC §4）：同一個 Shell 掛在 backoffice 與 internal 兩個監聽上，兩邊共用；
// 營運金鑰是每個監聽各一組（SPEC §2：internal 監聽另用一把），營運後台的金鑰打 internal 監聽得 401。
func TestShellSlotsSharedAcrossListeners(t *testing.T) {
	t.Parallel()
	const (
		game       = svclink.Identity("baccarat.arcade-next.internal")
		backoffice = svclink.Identity("backoffice.arcade-next.internal")
		internal   = svclink.Identity("internal.arcade-next.internal")
	)
	ca := svclinktest.NewCA(t)
	b := &fakeBackend{entered: make(chan struct{}), gate: make(chan struct{})}
	internalKey := strings.Repeat("i", 32)
	sh := NewShell(b, slog.New(slog.DiscardHandler))
	listen := func(caller svclink.Identity, scope svclink.Scope, keys *Keys) *svclink.Client {
		s, err := svclink.NewServer(svclink.ServerConfig{
			Bundle: ca.Bundle(t, game, svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: netip.MustParsePrefix("127.0.0.0/24"),
			Caller: caller, Scope: scope, Slot: "a", PerSource: 4, Now: svclinktest.Now,
		}, sh.Routes(keys)...)
		if err != nil {
			t.Fatal(err)
		}
		addr, err := s.Start()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = s.Shutdown(ctx)
		})
		ap := netip.MustParseAddrPort(addr.String())
		c, err := svclink.NewClient(svclink.ClientConfig{
			Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: game, Hosts: []string{"a"}, Port: ap.Port(), Now: svclinktest.Now,
			Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	bo := listen(backoffice, svclink.ScopeBackoffice(), mustKeys([]byte(currentKey)))
	in := listen(internal, svclink.ScopeInternal(), mustKeys([]byte(internalKey)))
	query := func(key string) svclink.Request {
		return svclink.Request{Method: http.MethodPost, Path: StatsPath, Header: http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {typeProto}}, Body: mustProto(t, botQuery())}
	}
	if res, err := in.Do(context.Background(), query(currentKey)); err != nil || res.Status != http.StatusUnauthorized {
		t.Fatalf("營運後台的金鑰打 internal 監聽要 401：%v %v", res, err)
	}
	var wg sync.WaitGroup
	for range maxConcurrent {
		wg.Go(func() { _, _ = bo.Do(context.Background(), query(currentKey)) })
		<-b.entered
	}
	res, err := in.Do(context.Background(), query(internalKey))
	close(b.gate)
	wg.Wait()
	if err != nil || res.Status != http.StatusServiceUnavailable {
		t.Fatalf("營運後台占滿 2 個名額時，internal 監聽的查詢要 503：%v %v", res, err)
	}
}

// 驗收 SL11：遊戲回 nil 回應，或 *Error 的狀態碼不是 4xx、5xx，外殼回 503 加錯誤本文，不斷線。
func TestShellBackendMisbehaves(t *testing.T) {
	t.Parallel()
	for name, b := range map[string]Backend{
		"回應是 nil":      nilBackend{},
		"狀態碼是 0":       &fakeBackend{err: &Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: "x"}},
		"狀態碼是 200":     &fakeBackend{err: &Error{Status: http.StatusOK, Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: "x"}},
		"狀態碼是 1000":    &fakeBackend{err: &Error{Status: 1000, Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: "x"}},
		"錯誤是空的 *Error": &fakeBackend{err: (*Error)(nil)},
	} {
		for _, scope := range []svclink.Scope{svclink.ScopeBackoffice(), svclink.ScopeInternal()} {
			w := post(newTestShell(b, nil), scope, StatsPath, typeProto, auth, mustProto(t, botQuery()))
			if w.Code != http.StatusServiceUnavailable || errorOf(t, w).GetCode() != pb.ErrorCode_ERROR_CODE_UNAVAILABLE {
				t.Errorf("%s（%s）：得 %d，應該是 503", name, scope, w.Code)
			}
		}
	}
}

// 驗收 SL12：backoffice 範圍的請求形狀（SPEC §2 第 1 步）。整張表用 protobuf 與 JSON 各送一次；不合的回 403、不進遊戲。
func TestBackofficeShapes(t *testing.T) {
	t.Parallel()
	bot, human := pb.PlayerKind_PLAYER_KIND_BOT, pb.PlayerKind_PLAYER_KIND_HUMAN
	drill, cohort, kind := pb.Dimension_DIMENSION_DRILL_ID, pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_PLAYER_KIND
	q := func(k pb.PlayerKind, d *string, by ...pb.Dimension) *pb.QueryStatsRequest {
		return &pb.QueryStatsRequest{Filter: &pb.DimensionFilter{PlayerKind: k, DrillId: d}, GroupBy: by}
	}
	denied := map[string]*pb.QueryStatsRequest{
		"不帶任何過濾":               {},
		"真人":                   q(human, ptr("d1")),
		"bot、不分組":              q(bot, nil),
		"bot、drill_id 為空字串":    q(bot, ptr("")),
		"bot、drill_id 為空字串且分組": q(bot, ptr(""), drill),
		"bot、依族群分組":            q(bot, nil, cohort),
		"不過濾種類、依種類與 drill 分組":  q(pb.PlayerKind_PLAYER_KIND_UNSPECIFIED, nil, kind, drill),
		"不認得的種類數字":             q(pb.PlayerKind(7), ptr("d1"), drill),
	}
	allowed := map[string]*pb.QueryStatsRequest{
		"bot、指定演練":          q(bot, ptr("d1")),
		"bot、依 drill 分組":    q(bot, nil, drill),
		"bot、依 drill 與族群分組": q(bot, nil, drill, cohort),
		"bot、指定演練、依族群分組":    q(bot, ptr("d1"), cohort),
	}
	for _, format := range []string{typeProto, typeJSON} {
		enc := mustProto
		if format == typeJSON {
			enc = mustJSON
		}
		for name, req := range denied {
			b := &fakeBackend{}
			w := post(newTestShell(b, nil), svclink.ScopeBackoffice(), StatsPath, format, auth, enc(t, req))
			if e := errorOf(t, w); w.Code != http.StatusForbidden || e.GetCode() != pb.ErrorCode_ERROR_CODE_FORBIDDEN {
				t.Errorf("%s %s：得 %d %v，應該是 403", format, name, w.Code, e)
			}
			if calls, _, _ := b.seen(); calls != 0 {
				t.Errorf("%s %s：403 不能進遊戲", format, name)
			}
			if err := CheckScope(svclink.ScopeBackoffice(), req); !errors.Is(err, ErrOutOfScope) {
				t.Errorf("CheckScope %s：%v", name, err)
			}
		}
		for name, req := range allowed {
			b := &fakeBackend{}
			w := post(newTestShell(b, nil), svclink.ScopeBackoffice(), StatsPath, format, auth, enc(t, req))
			calls, got, ex := b.seen()
			if w.Code != http.StatusOK || calls != 1 || !proto.Equal(got, req) || !ex.EmptyDrill() {
				t.Errorf("%s %s：得 %d，進遊戲 %d 次，請求 %v，排除空 drill_id %v", format, name, w.Code, calls, got, ex.EmptyDrill())
			}
			if err := CheckScope(svclink.ScopeBackoffice(), req); err != nil {
				t.Errorf("CheckScope %s：%v", name, err)
			}
		}
	}
	// JSON 的特殊寫法：明寫的空字串、種類寫成數字、不認得的數字照 403；不認得的名稱字串在解開時就 400。
	for raw, status := range map[string]int{
		`{"filter":{"playerKind":"PLAYER_KIND_BOT","drillId":""},"groupBy":["DIMENSION_DRILL_ID"]}`: http.StatusForbidden,
		`{"filter":{"playerKind":2},"groupBy":["DIMENSION_DRILL_ID"]}`:                              http.StatusOK,
		`{"filter":{"playerKind":1,"drillId":"d1"}}`:                                                http.StatusForbidden,
		`{"filter":{"playerKind":7,"drillId":"d1"}}`:                                                http.StatusForbidden,
		`{"filter":{"playerKind":"PLAYER_KIND_ROBOT","drillId":"d1"}}`:                              http.StatusBadRequest,
	} {
		if w := post(newTestShell(&fakeBackend{}, nil), svclink.ScopeBackoffice(), StatsPath, typeJSON, auth, []byte(raw)); w.Code != status {
			t.Errorf("%s：得 %d，應該是 %d", raw, w.Code, status)
		}
	}
}

// 驗收 SL12：internal 範圍不限形狀、不排除、不濾列。
func TestInternalScopeUnrestricted(t *testing.T) {
	t.Parallel()
	rows := withEmptyDrill()
	for _, req := range []*pb.QueryStatsRequest{{}, {Filter: &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_HUMAN}}, botQuery()} {
		b := &fakeBackend{res: rows}
		w := post(newTestShell(b, nil), svclink.ScopeInternal(), StatsPath, typeProto, auth, mustProto(t, req))
		var res pb.QueryStatsResponse
		_, _, ex := b.seen()
		if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil || ex.EmptyDrill() || !proto.Equal(&res, rows) {
			t.Fatalf("internal %v：得 %d，排除 %v，回應 %v", req, w.Code, ex.EmptyDrill(), &res)
		}
		if err := CheckScope(svclink.ScopeInternal(), req); err != nil {
			t.Fatalf("CheckScope internal：%v", err)
		}
	}
}

func withEmptyDrill() *pb.QueryStatsResponse {
	return &pb.QueryStatsResponse{
		EconomyRows: []*pb.EconomyRow{
			{Dimensions: &pb.Dimensions{DrillId: ""}}, {Dimensions: &pb.Dimensions{DrillId: "d1"}}, {Dimensions: &pb.Dimensions{DrillId: ""}},
		},
		OperationsRows: []*pb.OperationsRow{{Dimensions: &pb.Dimensions{DrillId: "d2"}}, {Dimensions: &pb.Dimensions{DrillId: ""}}},
		Buckets:        []*pb.BucketInfo{{BucketStartUnixMs: 0, OnlineSampleCount: 6}, {BucketStartUnixMs: 60_000, OnlineSampleCount: 6}},
	}
}

// 驗收 SL12：回應的第二次核對：依 drill_id 分組時丟掉 drill_id 為空的列（兩組都是），buckets 原樣；沒依 drill_id 分組時不動。
func TestBackofficeDropsEmptyDrillRows(t *testing.T) {
	t.Parallel()
	b := &fakeBackend{res: withEmptyDrill()}
	w := post(newTestShell(b, nil), svclink.ScopeBackoffice(), StatsPath, typeProto, auth, mustProto(t, botQuery()))
	var res pb.QueryStatsResponse
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("得 %d", w.Code)
	}
	if len(res.GetEconomyRows()) != 1 || res.GetEconomyRows()[0].GetDimensions().GetDrillId() != "d1" ||
		len(res.GetOperationsRows()) != 1 || res.GetOperationsRows()[0].GetDimensions().GetDrillId() != "d2" {
		t.Fatalf("drill_id 為空的列要丟掉：%v", &res)
	}
	if !proto.Equal(&pb.QueryStatsResponse{Buckets: res.GetBuckets()}, &pb.QueryStatsResponse{Buckets: withEmptyDrill().GetBuckets()}) {
		t.Fatalf("buckets 要原樣：%v", res.GetBuckets())
	}
	// 指定演練、依族群分組：維度裡的 drill_id 是「沒分組」的零值，不動。
	req := &pb.QueryStatsRequest{Filter: &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_BOT, DrillId: ptr("d1")}, GroupBy: []pb.Dimension{pb.Dimension_DIMENSION_BOT_COHORT}}
	w = post(newTestShell(&fakeBackend{res: withEmptyDrill()}, nil), svclink.ScopeBackoffice(), StatsPath, typeProto, auth, mustProto(t, req))
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil || !proto.Equal(&res, withEmptyDrill()) {
		t.Fatalf("沒依 drill_id 分組時不動：%d %v", w.Code, &res)
	}
}

// 驗收 SL12：零值範圍與控制範圍下兩個端點都 404，有沒有金鑰都一樣，不進遊戲；CheckScope 也不放行。
func TestZeroAndControlScopeNotFound(t *testing.T) {
	t.Parallel()
	for _, scope := range []svclink.Scope{{}, svclink.ScopeControl()} {
		b := &fakeBackend{}
		h := newTestShell(b, nil)
		for _, path := range []string{DescribePath, StatsPath} {
			for _, a := range []string{"", auth} {
				if w := post(h, scope, path, typeProto, a, mustProto(t, botQuery())); w.Code != http.StatusNotFound {
					t.Errorf("%s 範圍 %s（金鑰 %v）：得 %d，應該是 404", scope, path, a != "", w.Code)
				}
			}
		}
		if calls, _, _ := b.seen(); calls != 0 {
			t.Errorf("%s 範圍不能進遊戲", scope)
		}
		if err := CheckScope(scope, botQuery()); !errors.Is(err, ErrOutOfScope) {
			t.Errorf("CheckScope %s：%v", scope, err)
		}
	}
}

// 驗收 SL12：Describe 經外殼：要金鑰、本文要解得開、不受請求形狀限制（backoffice 拿到全部內容）。
func TestDescribeThroughShell(t *testing.T) {
	t.Parallel()
	h := newTestShell(&fakeBackend{}, nil)
	bo := svclink.ScopeBackoffice()
	if w := post(h, bo, DescribePath, typeProto, "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("沒金鑰：%d", w.Code)
	}
	if w := post(h, bo, DescribePath, typeProto, auth, []byte{0xff}); w.Code != http.StatusBadRequest {
		t.Fatalf("解不開：%d", w.Code)
	}
	w := post(h, bo, DescribePath, typeJSON, auth, []byte("{}"))
	var d pb.DescribeResponse
	if w.Code != http.StatusOK || protojson.Unmarshal(w.Body.Bytes(), &d) != nil || !proto.Equal(&d, (&fakeBackend{}).Describe()) {
		t.Fatalf("Describe：%d %s", w.Code, w.Body.String())
	}
}

// 驗收 SL12：Routes 經 svclink 掛上監聽之後，營運後台的用戶端憑證加金鑰查得到；別的身分在握手就失敗。
func TestRoutesOverListener(t *testing.T) {
	t.Parallel()
	const (
		game       = svclink.Identity("baccarat.arcade-next.internal")
		backoffice = svclink.Identity("backoffice.arcade-next.internal")
		gm         = svclink.Identity("gm.arcade-next.internal")
	)
	ca := svclinktest.NewCA(t)
	b := &fakeBackend{}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, game, svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: netip.MustParsePrefix("127.0.0.0/24"),
		Caller: backoffice, Scope: svclink.ScopeBackoffice(), Slot: "a", PerSource: 4, Now: svclinktest.Now,
	}, NewShell(b, slog.New(slog.DiscardHandler)).Routes(mustKeys([]byte(currentKey)))...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	ap := netip.MustParseAddrPort(addr.String())
	client := func(id svclink.Identity) *svclink.Client {
		c, cerr := svclink.NewClient(svclink.ClientConfig{
			Bundle: ca.Bundle(t, id, svclink.RoleClient), Server: game, Hosts: []string{"a"}, Port: ap.Port(), Now: svclinktest.Now,
			Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
		})
		if cerr != nil {
			t.Fatal(cerr)
		}
		return c
	}
	req := svclink.Request{Method: http.MethodPost, Path: StatsPath, Header: http.Header{"Content-Type": {typeProto}, "Authorization": {auth}}, Body: mustProto(t, botQuery())}
	res, err := client(backoffice).Do(t.Context(), req)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("營運後台：%v %v", res, err)
	}
	if calls, _, ex := b.seen(); calls != 1 || !ex.EmptyDrill() {
		t.Fatalf("進遊戲 %d 次，排除 %v", calls, ex.EmptyDrill())
	}
	if _, err = client(gm).Do(t.Context(), req); err == nil {
		t.Fatal("gm 身分連統計監聽要失敗")
	}
}
