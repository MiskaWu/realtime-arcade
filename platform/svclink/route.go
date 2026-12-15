package svclink

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Scope 是監聽的資料範圍（ADR-0006 決策 3）。註冊監聽時一定要帶；零值是最窄：這個監聽上的路由一律 404。
// 範圍的語意由處理程式解讀（統計端點的範圍由 platform/opsmetrics 強制），svclink 只負責把它綁在監聽上、交給處理程式。
// 可以用 == 比較。
type Scope struct{ k scopeKind }

type scopeKind uint8

const (
	scopeNone scopeKind = iota
	scopeBackoffice
	scopeInternal
	scopeControl
)

// ScopeBackoffice 是營運後台的統計監聽：只拿得到演練 bot 的資料（SPEC §2）。
func ScopeBackoffice() Scope { return Scope{scopeBackoffice} }

// ScopeInternal 是 internal 身分的監聽：不限範圍，可以查真人的統計彙總；只在要用它的那次部署出現。
func ScopeInternal() Scope { return Scope{scopeInternal} }

// ScopeControl 是 GM 監聽：不看資料範圍的控制端點（寫入與查狀態），由遊戲端自己設上限（ADR-0006 決策 6）。
func ScopeControl() Scope { return Scope{scopeControl} }

// caller 是這個範圍唯一收的呼叫端名稱（身分的第一段）。範圍和呼叫端是同一張表，監聽設定寫錯一邊就建立失敗，
// 例如把營運後台的身分掛到 internal 範圍，拿到的不是不限形狀的資料，而是 ErrConfig（ADR-0006 決策 3）。
func (s Scope) caller() string {
	switch s.k {
	case scopeBackoffice:
		return "backoffice"
	case scopeInternal:
		return "internal"
	case scopeControl:
		return "gm"
	case scopeNone:
	}
	return ""
}

func (s Scope) String() string {
	switch s.k {
	case scopeBackoffice:
		return "backoffice"
	case scopeInternal:
		return "internal"
	case scopeControl:
		return "control"
	case scopeNone:
	}
	return "none"
}

// Handler 是掛在監聽上的處理程式：每個請求連同監聽的資料範圍一起交給它，範圍不靠處理程式自己記得去拿。
type Handler interface {
	ServeScoped(w http.ResponseWriter, r *http.Request, s Scope)
}

// HandlerFunc 讓普通函式當 Handler 用。
type HandlerFunc func(w http.ResponseWriter, r *http.Request, s Scope)

// ServeScoped 呼叫 f。
func (f HandlerFunc) ServeScoped(w http.ResponseWriter, r *http.Request, s Scope) { f(w, r, s) }

// Plain 把不看範圍的 http.Handler 包成 Handler。只能掛在控制範圍的監聽上：掛在別的範圍，NewServer 失敗，
// 統計端點不會因為忘了看範圍就把全量交出去。
func Plain(h http.Handler) Handler { return plain{h} }

type plain struct{ h http.Handler }

func (p plain) ServeScoped(w http.ResponseWriter, r *http.Request, _ Scope) { p.h.ServeHTTP(w, r) }

// Route 是一條路由：讀取或寫入。用 Read、Write 建立。
type Route struct {
	pattern string
	h       Handler
	write   bool
}

// Read 是讀取的路由：可以重送、可以換位子。pattern 照 net/http.ServeMux 的寫法；不寫方法時由處理程式自己判斷（例如統計端點在驗完金鑰之後才回 404）。
// 控制範圍上的讀取只收 GET 或 HEAD 開頭的樣式：控制範圍的寫入一定要走 Write，才不會繞過前置條件。
func Read(pattern string, h Handler) Route { return Route{pattern: pattern, h: h} }

// Write 是寫入的路由：一定要帶 Idempotency-Key 與預期的（位子、開機編號），對不上就在呼叫 h 之前拒絕（ADR-0006 決策 7）。
// pattern 要以 POST、PUT、PATCH 或 DELETE 開頭。
func Write(pattern string, h Handler) Route { return Route{pattern: pattern, h: h, write: true} }

// 寫入前置條件的標頭與錯誤標記（決策 7）。
const (
	HeaderIdempotencyKey = "Idempotency-Key"
	HeaderExpectSlot     = "Svclink-Expect-Slot"
	HeaderExpectBoot     = "Svclink-Expect-Boot"
	HeaderError          = "Svclink-Error"
	// HeaderSlot、HeaderBoot 是每個回應都帶的回應者位子與開機編號：讀取端靠它分出回應來自哪一次啟動
	// （SPEC §4 記憶體儲存的遊戲，裁決 D-2026-12-11-D-02）。只用來分辨，不拿來做授權。
	HeaderSlot = "Svclink-Slot"
	HeaderBoot = "Svclink-Boot"

	errorPreconditionRequired = "precondition-required"
	errorTargetChanged        = "target-changed"

	maxIdempotencyKey = 128
)

// TargetPath 是查目前位子與開機編號的路由，每個監聽都有（零值範圍除外）。
const TargetPath = "/svclink/v1/target"

const reservedPrefix = "/svclink/"

// Target 是一個監聽目前的位子與開機編號。寫入之前先用 Client.Target 取得，每個寫入都帶著它（決策 7）。
type Target struct {
	Slot string `json:"slot"`
	Boot string `json:"boot"`
	addr string // 取得時連到的位址；Write 只打這個位址
}

type peerKey struct{}

// Peer 是這個請求的呼叫端身分（握手時已驗過）。沒有經過 svclink 的請求回空字串。
func Peer(r *http.Request) Identity {
	id, _ := r.Context().Value(peerKey{}).(Identity)
	return id
}

func withPeer(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, peerKey{}, id)
}

// mux 組出監聽的路由表。範圍與路由在這裡就檢查完，跑起來之後不再判斷。
func newMux(scope Scope, t Target, routes []Route) (http.Handler, error) {
	mux := http.NewServeMux()
	seen := map[string]bool{}
	for _, rt := range routes {
		if rt.h == nil {
			return nil, fmt.Errorf("%w：路由 %q 沒有處理程式", ErrConfig, rt.pattern)
		}
		if _, isPlain := rt.h.(plain); isPlain && scope != ScopeControl() {
			return nil, fmt.Errorf("%w：%q 用 Plain 掛在 %s 範圍；只有控制範圍可以掛不看範圍的處理程式", ErrConfig, rt.pattern, scope)
		}
		method, path, hasMethod := strings.Cut(rt.pattern, " ")
		if !hasMethod {
			method, path = "", rt.pattern
		}
		if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, reservedPrefix) || seen[path] {
			return nil, fmt.Errorf("%w：路徑 %q 不合規則、重複，或在保留給 svclink 的 %s 底下", ErrConfig, rt.pattern, reservedPrefix)
		}
		seen[path] = true
		h := scoped(rt.h, scope)
		if !rt.write && scope == ScopeControl() && method != http.MethodGet && method != http.MethodHead {
			return nil, fmt.Errorf("%w：控制範圍的讀取路由 %q 要以 GET 或 HEAD 開頭；寫入用 Write", ErrConfig, rt.pattern)
		}
		if rt.write {
			switch method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				return nil, fmt.Errorf("%w：寫入路由 %q 要以 POST、PUT、PATCH 或 DELETE 開頭", ErrConfig, rt.pattern)
			}
			h = preconditions(t, h)
		}
		if err := handle(mux, rt.pattern, h); err != nil {
			return nil, err
		}
	}
	if scope == (Scope{}) { // 路由照樣檢查完（設定錯了一樣建立失敗），但一條都不開
		return http.NotFoundHandler(), nil
	}
	mux.Handle("GET "+TargetPath, targetHandler(t))
	return withTarget(t, mux), nil
}

// handle 掛上一條路由。net/http 遇到不合法或互相衝突的樣式會 panic，這裡轉成 ErrConfig：設定錯了是建立失敗，不是當機。
func handle(mux *http.ServeMux, pattern string, h http.Handler) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w：路由樣式 %q：%v", ErrConfig, pattern, r)
		}
	}()
	mux.Handle(pattern, h)
	return nil
}

func scoped(h Handler, s Scope) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeScoped(w, r, s) })
}

// preconditions：寫入沒帶 Idempotency-Key 或預期的（位子、開機編號）回 428；對不上回 412。都在呼叫 next 之前，帶 Svclink-Error 標頭。
func preconditions(t Target, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, slot, boot := r.Header.Get(HeaderIdempotencyKey), r.Header.Get(HeaderExpectSlot), r.Header.Get(HeaderExpectBoot)
		if !validKey(key) || slot == "" || boot == "" {
			w.Header().Set(HeaderError, errorPreconditionRequired)
			http.Error(w, "寫入要帶 Idempotency-Key 與預期的位子、開機編號", http.StatusPreconditionRequired)
			return
		}
		if slot != t.Slot || boot != t.Boot {
			w.Header().Set(HeaderError, errorTargetChanged)
			http.Error(w, "位子或開機編號不同", http.StatusPreconditionFailed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// validKey：1 到 128 個可見的 ASCII 字元。
func validKey(k string) bool { return visibleASCII(k, maxIdempotencyKey) }

// 呼叫端請求的方法與路徑（含查詢字串）的長度上限。
const (
	maxMethod = 16
	maxPath   = 2048
)

// visibleASCII：1 到 limit 個可見的 ASCII 字元（不含空白與換行）。
func visibleASCII(s string, limit int) bool {
	if s == "" || len(s) > limit {
		return false
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

func targetHandler(t Target) http.Handler {
	body, _ := json.Marshal(t) //nolint:errchkjson // 兩個字串欄位，不會失敗
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
	})
}

// withTarget 讓每個回應（含錯誤與 404）帶上這個監聽的位子與開機編號，讀取也帶（HeaderSlot、HeaderBoot）。
func withTarget(t Target, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(HeaderSlot, t.Slot)
		w.Header().Set(HeaderBoot, t.Boot)
		next.ServeHTTP(w, r)
	})
}
