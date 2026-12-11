# platform/session　訪客登入的憑證與取名

[ADR-0003](../../docs/adr/0003-platform-modules.md) 列出的第一個模組。從搶記憶體的 `internal/token` 與 `internal/api` 的取名規則抽出。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `New(issuer, key) (*Signer, error)` | 建立簽發器。`issuer` 通常是遊戲 id；`key` 至少 32 位元組（`MinKeyBytes`），會複製一份。不合格回 `ErrConfig` |
| `(*Signer).Sign(t, now, ttl) (string, error)` | 簽發 token，並把 `Iss`、`Iat`、`Exp` 填回 `t`。`Sub`、`Kind` 不得為空、`ttl` 要是正數，否則 `ErrClaims` |
| `(*Signer).Verify(tok, kind, now, into) error` | 依序檢查格式、簽章、簽發者與玩家、用途、到期；通過才把內容寫進 `into`。失敗時 `into` 的平台欄位清空 |
| `DisplayName(raw, n) string` | 整理玩家取的名字（去控制與格式字元、前後空白，截到 16 字）；清完是空的給 `Guest-NNNN`（`n` 的末四位，由遊戲的安全亂數給） |
| `Claims`、`Token` | 平台管的欄位（`knd`、`sub`、`name`、`iss`、`iat`、`exp`）；`Token` 是 `*Claims` 或嵌入 `Claims` 的遊戲型別的指標 |
| `KindAccess`、`AccessTTL` | 登入 token 的用途與效期（24 小時） |

驗證失敗的錯誤：`ErrMalformed`（格式、簽發者、玩家）、`ErrSignature`、`ErrKind`、`ErrExpired`，以 `errors.Is` 比對。

### 遊戲自己的欄位

遊戲要多帶欄位時，定義一個嵌入 `session.Claims` 的 struct，把指標交給 `Sign` 與 `Verify`：

```go
type TokenClaims struct { // 搶記憶體的房間 token（games/memory-rush/internal/room/token.go）
	session.Claims
	Room  string `json:"room,omitempty"`
	Match string `json:"match,omitempty"`
	Seat  uint32 `json:"seat"`
}
```

遊戲的欄位不得用平台的 JSON 名稱；用了會蓋掉平台欄位，`Sign` 讀回比對後回 `ErrClaims`。

### 線上格式

header 固定 `{"alg":"HS256","typ":"JWT"}`；本文欄位名由 `session_test.go` 的線上格式測試釘住。搶記憶體改用前簽出的 token 仍驗得過（同檔的舊格式測試），部署當下線上的玩家不必重新登入。
老虎機、百家樂原本的 token 沒有 `knd`，改用本模組後舊 token 驗不過（`ErrKind`）。兩款改用時已在正式站試營運，但帳本在記憶體裡、重新部署積分本來就歸零；舊 token 在握手時得到 4001：百家樂前端照協定自動換新訪客（protocol §6.2），玩家不用做任何事；老虎機前端還沒玩過就自動換新訪客，玩過的顯示「測試版更新了，積分已經重設」，重新整理就換新訪客。

## 使用者

| 使用者 | 狀態 |
|---|---|
| 搶記憶體 | 已改用：訪客登入、配對簽房間 token、WebSocket 握手驗房間 token |
| 百家樂 | 已改用：訪客登入簽 access token（`iss` 是 baccarat）、WebSocket 握手驗 access token、取名規則 |
| 老虎機 | 已改用：訪客登入與演練登入簽 access token（`iss` 是 slots）、WebSocket 握手驗 access token |

期限記在 `scripts/platform-modules.tsv`，由 `scripts/check-game-conformance.sh` 檢查。

## 不做什麼

- 不管登入的 HTTP 路由、請求與回應格式、玩家存檔：那是各遊戲的協定。
- 不碰亂數來源與時間來源：玩家 id、訪客編號的亂數與 `now` 都由呼叫端給。
- 不做撤銷、續期、刷新 token：訪客 token 24 小時到期，重新登入即可。
- 不支援 HS256 以外的演算法，也不讀 header 決定演算法（避免 `alg: none` 這類降級）。
