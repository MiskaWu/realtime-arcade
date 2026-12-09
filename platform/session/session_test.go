package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var (
	testKey = []byte(strings.Repeat("k", MinKeyBytes))
	t0      = time.Unix(1_800_000_000, 0)
)

// seatClaims 是遊戲自訂的 token 型別：平台欄位之外多帶房間與座位（形狀同搶記憶體的房間 token）。
type seatClaims struct {
	Claims
	Room string `json:"room,omitempty"`
	Seat uint32 `json:"seat"`
}

// shadowClaims 用了平台的 JSON 名稱，會蓋掉平台欄位，Sign 必須拒絕。
type shadowClaims struct {
	Claims
	Issuer string `json:"iss"`
}

func mustNew(t *testing.T, issuer string, key []byte) *Signer {
	t.Helper()
	s, err := New(issuer, key)
	if err != nil {
		t.Fatalf("New(%q) = %v", issuer, err)
	}
	return s
}

func mustSign(t *testing.T, s *Signer, tok Token, ttl time.Duration) string {
	t.Helper()
	raw, err := s.Sign(tok, t0, ttl)
	if err != nil {
		t.Fatalf("Sign = %v", err)
	}
	return raw
}

func TestNewRejectsBadConfig(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		issuer string
		key    []byte
	}{
		{"沒有簽發者", "", testKey},
		{"密鑰太短", "demo", testKey[:MinKeyBytes-1]},
		{"沒有密鑰", "demo", nil},
	}
	for _, c := range cases {
		if _, err := New(c.issuer, c.key); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：err = %v，應為 ErrConfig", c.name, err)
		}
	}
}

func TestNewCopiesKey(t *testing.T) {
	t.Parallel()
	key := append([]byte(nil), testKey...)
	s := mustNew(t, "demo", key)
	raw := mustSign(t, s, &Claims{Kind: KindAccess, Sub: "p1"}, AccessTTL)
	key[0] = 'z' // 呼叫端事後改了自己的切片，不得影響已建立的簽發器
	if err := s.Verify(raw, KindAccess, t0, &Claims{}); err != nil {
		t.Fatalf("呼叫端改了密鑰切片後驗證失敗：%v", err)
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "demo", testKey)
	in := &seatClaims{Claims: Claims{Kind: "seat", Sub: "p1", Name: "阿明"}, Room: "r1", Seat: 2}
	raw := mustSign(t, s, in, time.Minute)
	if in.Iss != "demo" || in.Iat != t0.Unix() || in.Exp != t0.Add(time.Minute).Unix() {
		t.Fatalf("Sign 應填入 iss、iat、exp，實際 %+v", in.Claims)
	}
	var out seatClaims
	if err := s.Verify(raw, "seat", t0.Add(59*time.Second), &out); err != nil {
		t.Fatalf("Verify = %v", err)
	}
	if out != *in {
		t.Fatalf("Verify 讀回 %+v，應為 %+v", out, *in)
	}
}

func TestVerifyFailures(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "demo", testKey)
	good := mustSign(t, s, &seatClaims{Claims: Claims{Kind: "seat", Sub: "p1"}, Room: "r1"}, time.Minute)
	parts := strings.Split(good, ".")
	cases := []struct {
		name string
		tok  string
		kind string
		at   time.Time
		want error
	}{
		{"剛好到期", good, "seat", t0.Add(time.Minute), ErrExpired},
		{"用途不符", good, KindAccess, t0, ErrKind},
		{"沒指定用途", good, "", t0, ErrKind},
		{"竄改內容", parts[0] + "." + reencode(t, parts[1], "room", "r2") + "." + parts[2], "seat", t0, ErrSignature},
		{"別把密鑰簽的", mustSign(t, mustNew(t, "demo", []byte(strings.Repeat("z", MinKeyBytes))), &Claims{Kind: "seat", Sub: "p1"}, time.Minute), "seat", t0, ErrSignature},
		{"別款遊戲簽的（同一把密鑰）", mustSign(t, mustNew(t, "other", testKey), &Claims{Kind: "seat", Sub: "p1"}, time.Minute), "seat", t0, ErrMalformed},
		{"沒有玩家", signRaw(t, s, `{"knd":"seat","sub":"","iss":"demo","iat":0,"exp":9999999999}`), "seat", t0, ErrMalformed},
		{"段數不對", "abc", "seat", t0, ErrMalformed},
		{"header 不是 HS256", "eyJhbGciOiJub25lIn0." + parts[1] + "." + parts[2], "seat", t0, ErrMalformed},
		{"本文不是 base64", signRawPayload(s, "!!!"), "seat", t0, ErrMalformed},
		{"本文不是 JSON", signRaw(t, s, `not json`), "seat", t0, ErrMalformed},
	}
	for _, c := range cases {
		var out seatClaims
		if err := s.Verify(c.tok, c.kind, c.at, &out); !errors.Is(err, c.want) {
			t.Errorf("%s：err = %v，應為 %v", c.name, err, c.want)
		}
	}
}

// 驗證失敗時，平台欄位不得留著上一次（或呼叫端預填）的值，免得呼叫端忽略錯誤時誤用。
func TestVerifyClearsClaimsOnFailure(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "demo", testKey)
	out := Claims{Kind: KindAccess, Sub: "stale", Iss: "demo", Exp: 1 << 40}
	if err := s.Verify("abc", KindAccess, t0, &out); err == nil {
		t.Fatal("格式錯誤的 token 應驗證失敗")
	}
	if out != (Claims{}) {
		t.Fatalf("驗證失敗後平台欄位應清空，實際 %+v", out)
	}
}

func TestSignRejectsBadClaims(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "demo", testKey)
	cases := []struct {
		name string
		tok  Token
		ttl  time.Duration
	}{
		{"沒有玩家", &Claims{Kind: KindAccess}, AccessTTL},
		{"沒有用途", &Claims{Sub: "p1"}, AccessTTL},
		{"效期不是正數", &Claims{Kind: KindAccess, Sub: "p1"}, 0},
		{"遊戲欄位蓋到平台的 iss", &shadowClaims{Claims: Claims{Kind: KindAccess, Sub: "p1"}, Issuer: "evil"}, AccessTTL},
	}
	for _, c := range cases {
		if _, err := s.Sign(c.tok, t0, c.ttl); !errors.Is(err, ErrClaims) {
			t.Errorf("%s：err = %v，應為 ErrClaims", c.name, err)
		}
	}
}

// 線上格式：平台欄位的 JSON 名稱是 knd、sub、name、iss、iat、exp（搶記憶體 protocol.md §4 的 token 表）。
// 改了名稱，部署當下已簽出的 token 全部失效，所以釘住。
func TestWireFieldNames(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "demo", testKey)
	raw := mustSign(t, s, &Claims{Kind: KindAccess, Sub: "p1", Name: "n"}, AccessTTL)
	body, err := base64.RawURLEncoding.DecodeString(strings.Split(raw, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"knd": KindAccess, "sub": "p1", "name": "n", "iss": "demo", "iat": float64(t0.Unix()), "exp": float64(t0.Add(AccessTTL).Unix())}
	if len(m) != len(want) {
		t.Fatalf("本文欄位 %v，應為 %v", m, want)
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("本文 %s = %v，應為 %v", k, m[k], v)
		}
	}
	if h, _ := base64.RawURLEncoding.DecodeString(strings.Split(raw, ".")[0]); string(h) != `{"alg":"HS256","typ":"JWT"}` {
		t.Errorf("header = %s", h)
	}
}

// 舊版（搶記憶體 internal/token）簽的 token 在改用平台後仍驗得過：部署當下線上的玩家不必重新登入。
func TestVerifiesLegacyMemoryRushToken(t *testing.T) {
	t.Parallel()
	s := mustNew(t, "memoryrush", testKey)
	legacy := signRaw(t, s, `{"knd":"room","sub":"p1","room":"r1","match":"m1","seat":3,"iss":"memoryrush","iat":1800000000,"exp":1800000180}`)
	var out seatClaims
	if err := s.Verify(legacy, "room", t0, &out); err != nil {
		t.Fatalf("舊格式 token 驗證失敗：%v", err)
	}
	if out.Sub != "p1" || out.Room != "r1" || out.Seat != 3 {
		t.Fatalf("讀回 %+v", out)
	}
}

func TestDisplayName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in string
		n        uint64
		want     string
	}{
		{"原樣", "ok", 7, "ok"},
		{"去前後空白", "  阿明 ", 7, "阿明"},
		{"去控制字元與格式字元", "a\u0000b\u200bc\td", 7, "abcd"},
		{"截到 16 個字", "記憶體大亨記憶體大亨記憶體大亨記憶體", 7, "記憶體大亨記憶體大亨記憶體大亨記"},
		{"截完再去尾端空白", strings.Repeat("a", 15) + " b", 7, strings.Repeat("a", 15)},
		{"不合法的 UTF-8 去掉", "a\xffb", 7, "ab"},
		{"空白就給訪客名", " \t ", 7, "Guest-0007"},
		{"訪客名取末四位", "", 1234567, "Guest-4567"},
	}
	for _, c := range cases {
		if got := DisplayName(c.in, c.n); got != c.want {
			t.Errorf("%s：DisplayName(%q, %d) = %q，應為 %q", c.name, c.in, c.n, got, c.want)
		}
	}
}

// reencode 改掉本文的一個欄位、不重簽，用來測竄改。
func reencode(t *testing.T, payload, key, val string) string {
	t.Helper()
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err = json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	m[key] = val
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(out)
}

// signRaw 用 s 的密鑰替任意本文簽章，用來造出 Sign 不會簽的 token。
func signRaw(t *testing.T, s *Signer, body string) string {
	t.Helper()
	return signRawPayload(s, base64.RawURLEncoding.EncodeToString([]byte(body)))
}

func signRawPayload(s *Signer, payload string) string {
	p := header + "." + payload
	return p + "." + s.mac(p)
}
