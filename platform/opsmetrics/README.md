# platform/opsmetrics　統計端點的 HTTP 外殼

各款遊戲的 `Describe` 與 `QueryStats` 端點，營運金鑰、內容格式、本文上限、資料範圍、同時查詢的名額與錯誤本文都在這裡做一次，遊戲只實作查詢本身。規格在同目錄的 [SPEC.md](SPEC.md) §2、§4、§7；監聽與認人在 [svclink](../svclink/README.md)（ADR-0006）。驗收條件：[p-svclink](../../docs/acceptance/p-svclink.md) SL11、SL12。

## 保證

1. **順序**（SPEC §2）：驗營運金鑰（401）、讀本文（至多 4 KiB，超過 413）、內容格式與解開本文（400）、資料範圍（403）、佔同時查詢的名額（每個執行個體至多 2 個，滿了 503 帶 `retry_after_ms` 與 `Retry-After`）、交給遊戲。沒帶金鑰的請求什麼都拿不到，也不佔名額；本文還沒送完的請求不佔名額；範圍外的請求不佔名額、不進遊戲。
2. **營運金鑰**：`Authorization: Bearer <金鑰>`；目前與上一把都收（輪替）；每把至少 32 位元組，短的在 `NewKeys` 就失敗（`ErrKeyTooShort`），各遊戲不用各自檢查；比較前把兩邊做成固定長度的 HMAC 再以固定時間比較；缺少與不符的回應完全相同；日誌不記標頭與金鑰。
3. **格式**：`application/x-protobuf` 或 `application/json`（protojson），回應用同一種；其他格式 400；回應一律 `Cache-Control: no-store`。錯誤本文是 `arcadeops.v1.Error`。
4. **資料範圍綁在監聽上**：範圍從 svclink 的監聽來，處理程式不自己判斷。
   - `backoffice`：`filter.player_kind` 要是 `PLAYER_KIND_BOT`（不認得的數字也 403）；`filter.drill_id` 有值時不得是空字串，沒有值時 `group_by` 要含 `DIMENSION_DRILL_ID`；不合回 403 `ERROR_CODE_FORBIDDEN`。合的請求交給遊戲時帶「排除 `drill_id` 為空的紀錄」（`Exclusion.EmptyDrill()`）。回應再核對一次：依 `drill_id` 分組時丟掉 `drill_id` 為空的列，`buckets` 原樣。
   - `internal`：不限形狀、不排除、不濾列。
   - 零值與控制範圍：兩個端點都 404，有沒有金鑰都一樣。
5. **遊戲的錯誤**：遊戲回 `*Error`（可以包過幾層、狀態碼是 4xx 或 5xx）照它的狀態碼與錯誤碼；其他錯誤、狀態碼不合理、回應是 nil，都回 503 `ERROR_CODE_UNAVAILABLE`，不斷線、不把內部訊息交出去，只記日誌（所以遊戲的錯誤字串不要帶金鑰、查詢參數或玩家的資料）。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `Backend` | 遊戲實作：`Describe()` 與 `Query(ctx, req, Exclusion)`。`req` 已經解開、範圍檢查過，遊戲照 §3、§4 驗欄位（400），照 `Exclusion` 在累加與計算列數上限之前排除 |
| `NewShell(Backend, *slog.Logger) *Shell`、`(*Shell).Routes(*Keys) []svclink.Route` | 每個執行個體建一個外殼；每個監聽呼叫一次 `Routes`，帶那個監聽的營運金鑰，兩條讀取路由交給 `svclink.NewServer`。同時查詢的名額在外殼上：統計監聽與 `internal` 監聽掛同一個外殼，合計 2 個（SPEC §4）；金鑰各是各的（SPEC §2：`internal` 監聽另用一把），一邊的金鑰在另一邊得 401 |
| `NewKeys(keys...) (*Keys, error)`、`(*Keys).Match`、`Empty` | 營運金鑰（目前與上一把）。空的略過，短於 `MinKeyBytes`（32）回 `ErrKeyTooShort` |
| `Exclusion.EmptyDrill()` | 要不要排除 `drill_id` 為空的紀錄（補位 bot 與真人）。只作用在帶玩家維度的紀錄，§6.4 的取樣時刻不受影響 |
| `CheckScope(scope, req) error` | 範圍檢查本身（`errors.Is(err, ErrOutOfScope)`），營運後台的白名單測試直接呼叫（SPEC §11） |
| `Error` | 對外的錯誤：狀態碼、錯誤碼、訊息、重試毫秒 |
| `Key(訊息, 欄位)`、`SourceFields()`、`DefaultOf(欄位)`、`ReturnOf(*EconomyValues)` | 欄位名（`metric_sources` 的「訊息名.欄位名」，SPEC §9 第 2 項）：取用端與替身經 `Key` 取名字、不手寫，拼錯在套件載入時 panic；`SourceFields` 是各款一定要列來源的欄位，`DefaultOf` 是有預設值的欄位（回報總額），各款的 Describe 測試讀這兩個；`ReturnOf` 是一列的回報總額（SPEC §6.1） |

`Backend` 兩個方法、`Keys` 兩個、`Shell` 一個（ADR-0003「模組的規矩」第 2 條）。

## 怎麼接

```go
srv, err := svclink.NewServer(svclink.ServerConfig{
	Bundle: bundle, Addr: addr, Edge: edge, Caller: "backoffice.<專案>.internal",
	Scope: svclink.ScopeBackoffice(), Slot: slot, PerSource: 4, Now: time.Now,
}, shell.Routes(keys)...) // shell := opsmetrics.NewShell(stats, logger)；keys 來自 opsmetrics.NewKeys(cur, prev)，錯誤在讀設定時就擋下；internal 監聽另給 internal 專用的金鑰
```

遊戲原本的 `internal/opsstats/http.go` 與 `keys.go` 在接上之後刪掉；期限在 `scripts/platform-modules.tsv`。

## 使用者

三款遊戲的統計監聽（百家樂、老虎機、搶記憶體，各線改用中）。

## 不做什麼

- 不驗 §3 的時間範圍、桶、維度，也不驗 §4 不認得的值：那些在遊戲佔到名額之後檢查（400）。
- 不查資料、不排除資料：排除由遊戲在查詢裡做，外殼只交條件、再濾一次回應。
- 不管用戶端回報（`/arcadeops/v1/client-reports`）：那條在遊戲的公開埠，認的是連線憑證。
- 不限縮 `Describe`：回應是全部內容（SPEC §2，ADR-0006 後續待決）。
- 不管 svclink 的 `GET /svclink/v1/target`：那條回位子與開機編號（不是秘密），不經營運金鑰，只經雙向憑證。
