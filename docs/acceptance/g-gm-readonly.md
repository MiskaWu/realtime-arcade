# G GM 後台：給訪客看的唯讀示範頁（第一版）：驗收條件

來源：擁有者 2026-12-10「展示用的 所以可以給對方進去」、2026-12-11「先用最快的方式讓GM上 然後再補功能」（協調線轉述）；部署線的需求（營運後台 #160 的部署形狀）；[ADR-0005](../adr/0005-gm-backoffice.md)「後果」的唯讀示範頁一條。

範圍：`platform/gm/cmd/server` 一支，伺服器產生的一頁：權限表與示範稽核紀錄。
不在這一版：玩家查詢、待核准的申請、各畫面分頁、可切換角色的展示身分、任何寫入動作（之後補，見 PR 的已知限制）；四種網路條件（伺服器產生的靜態頁，沒有連線狀態）；uicheck（ui-kit 元件程式還沒有）。

| # | 條件 | 檢查方式 |
|---|---|---|
| GR1 | 根路徑與帶 `/gm` 前綴的 `/readyz`、`/healthz` 回 200（GET、HEAD） | `platform/gm/cmd/server/server_test.go` 的 `TestHealthAtRoot` |
| GR2 | edge 剝掉 `/gm` 前綴轉來的請求與直接帶前綴的請求都拿得到頁面與樣式表，頁面裡的連結帶 `/gm/`；`/gm` 轉到 `/gm/` | `TestPageWithAndWithoutPrefix` |
| GR3 | 頁首標「示範資料」；權限表 36 格每一格和 `gm.Allowed` 一致；每個動作與角色都有中文名稱 | `TestPageShowsPermissionTableAndDemoLabel`、`TestEveryActionAndRoleHasLabel` |
| GR4 | 示範稽核紀錄是服務寫出來的：鏈驗得過、四種結果都有例子、每一筆都在頁面上；駁回寫「已駁回」不寫「生效」；鏈被改過時頁面寫驗證失敗 | `TestPageShowsDemoAuditChain` |
| GR5 | 不存在的路徑回 404；只收 GET、HEAD，其他方法回 405 並帶 `Allow` | `TestUnknownPathIs404`、`TestOnlyGetAndHead` |
| GR6 | 回應帶安全標頭（CSP 不准腳本與外部資源、只准同源的樣式表與圖、不准被嵌進框架、`nosniff`、`no-referrer`）；頁面沒有腳本、表單與內嵌樣式 | `TestSecurityHeaders` |
| GR7 | 監聽位址讀 `MR_ADDR`，沒設只聽 `127.0.0.1:8080`；不需要秘密或資料庫 | `TestListenAddr` |
| GR8 | 手機直拿（390×844）、手機橫放（844×390）、桌面（1280×800）截圖，交 PR 前 ux-reviewer 審過一輪 | PR 附截圖與審查結論 |
| GR9 | 外觀和營運後台、大廳同一套（擁有者 2026-12-11）：頁首插圖用平台素材（讀屏略過），由頁面自己送（同源），內容與 `platform/web/ui-kit/assets/` 那份一致；樣式表引用的每張圖都送得出來；樣式表的符記值與平台符記檔一致，`:root` 以外不寫死顏色 | `TestHeaderIllustrationServedFromUIKit`、`TestStyleIllustration`、`TestStyleUsesPlatformTokens`；截圖在 `platform/gm/screens/` |
| GR10 | 正式環境收到停止訊號：`/readyz` 先回 503（`/healthz` 與頁面照常），等排空時間到了才關監聽（docs/backend.md §8 第 1 步）；本機與預備環境帶前綴的 `/gm/readyz` 跟著 GM 服務的排空狀態，和根路徑的 `/readyz` 答案一樣 | `TestReadyzFailsWhileDraining`、`TestServeDrainsBeforeShutdown`、`TestStagingPageReadyzFollowsService` |
| GR11 | 打開寫入的地方都是登記過的例外（示範服務、GM 服務讀環境的那一處）：`platform/gm` 裡 `Policy.Writes` 不是寫死 `false` 的地方都要登記理由，過期的登記也會紅（ADR-0005 決策 5） | `platform/gm/writes_guard_test.go` 的 `TestWritesOpenOnlyWhereRegistered`、`TestWritesSettingsFindsEveryForm` |
| A | 07 A 節：A1、A2、A6、A7 | CI；流程審查 |
