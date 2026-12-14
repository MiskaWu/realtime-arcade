package botclient

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 驗收 D6：演練登入帶演練憑證（Authorization）、演練編號與族群；本文和訪客登入一樣是顯示名稱。
func TestDrillLoginRequest(t *testing.T) {
	t.Parallel()
	var got *http.Request
	var name string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(r.Context())
		b, _ := io.ReadAll(r.Body)
		var req pb.GuestLoginRequest
		_ = proto.Unmarshal(b, &req)
		name = req.GetDisplayName()
		out, _ := proto.Marshal(&pb.GuestLoginResponse{PlayerId: "bot.d1.a.x", WsUrl: "v1/ws"})
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	c := &Client{Base: srv.URL + "/baccarat", HTTP: srv.Client(), Drill: &Drill{Key: "drill-key", ID: "d1", Cohort: "a"}}
	base, err := c.BaseURL()
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Login(t.Context(), base, "bot-1")
	if err != nil || res.GetPlayerId() != "bot.d1.a.x" {
		t.Fatalf("演練登入：%v %v", res, err)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/baccarat/v1/auth/drill" || got.URL.Query().Get("drill_id") != "d1" ||
		got.URL.Query().Get("bot_cohort") != "a" || got.Header.Get("Authorization") != "Bearer drill-key" || name != "bot-1" {
		t.Fatalf("演練登入的請求：%s %s，Authorization %q，名稱 %q", got.Method, got.URL, got.Header.Get("Authorization"), name)
	}
	// 沒有演練身分就是訪客登入，不帶 Authorization。
	c.Drill = nil
	if _, err := c.Login(t.Context(), base, "bot-1"); err != nil || got.URL.Path != "/baccarat/v1/auth/guest" || got.Header.Get("Authorization") != "" {
		t.Fatalf("訪客登入：%s %q %v", got.URL, got.Header.Get("Authorization"), err)
	}
}

// 驗收 D6：演練憑證不以明文送到別台機器：不是本機就要 https，送出任何請求之前就拒絕。
func TestDrillKeyOnlyOverHTTPSOrLoopback(t *testing.T) {
	t.Parallel()
	sent := false
	never := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { sent = true; return nil, errors.New("沒有伺服器") })}
	d := &Drill{Key: "drill-key", ID: "d1", Cohort: "a"}
	for _, b := range []string{"http://example.com/baccarat", "http://10.0.0.5:8080", "ftp://example.com", "http://localhost.example.com"} {
		c := &Client{Base: b, HTTP: never, Drill: d}
		base, err := c.BaseURL()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Login(t.Context(), base, "bot"); !errors.Is(err, ErrInsecure) || sent {
			t.Fatalf("%s 帶演練憑證要在送出前拒絕，得 %v（送出了：%v）", b, err, sent)
		}
	}
	for _, b := range []string{"http://127.0.0.1:1", "http://localhost:1", "http://[::1]:1", "https://example.com/baccarat"} {
		sent = false
		c := &Client{Base: b, HTTP: never, Drill: d}
		base, err := c.BaseURL()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Login(t.Context(), base, "bot"); errors.Is(err, ErrInsecure) || !sent {
			t.Fatalf("%s 可以帶演練憑證，得 %v（送出了：%v）", b, err, sent)
		}
	}
}

// 驗收 D6：演練登入不跟轉址。Go 的用戶端轉到同一台主機時照樣帶 Authorization（https 轉成 http 也是），
// 被轉走的演練憑證會以明文送出；收到轉址就當登入失敗，憑證只送到最初那個網址。給了自己的用戶端也一樣。
func TestDrillLoginNoRedirect(t *testing.T) {
	t.Parallel()
	var leaked bool
	mux := http.NewServeMux()
	mux.HandleFunc("/baccarat/v1/auth/drill", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, r *http.Request) {
		leaked = leaked || r.Header.Get("Authorization") != ""
		out, _ := proto.Marshal(&pb.GuestLoginResponse{PlayerId: "bot.d1.a.x", WsUrl: "v1/ws"})
		_, _ = w.Write(out)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for _, hc := range []*http.Client{nil, srv.Client()} {
		c := &Client{Base: srv.URL + "/baccarat", HTTP: hc, Drill: &Drill{Key: "drill-key", ID: "d1", Cohort: "a"}}
		base, err := c.BaseURL()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Login(t.Context(), base, "bot-1"); !errors.Is(err, ErrLogin) || leaked {
			t.Fatalf("演練登入收到轉址要當失敗、不跟過去：%v（憑證送到轉址目標：%v）", err, leaked)
		}
	}
}
