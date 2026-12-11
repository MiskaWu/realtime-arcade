# C 老虎機的統計端點（arcadeops 第一輪）：驗收條件

來源：[`platform/opsmetrics/SPEC.md`](../../platform/opsmetrics/SPEC.md) §2–§9、[07](../handoff/07-acceptance-criteria.md) 的 F1～F3、老虎機路線圖第 8 項。開工前寫（2026-12-09 23:40 台北）。

範圍是 SPEC 的最小集：押注、派彩、局數、玩家數（真人與 bot 分開）、每個（RTP 版本, 款式）的實際 RTP 所需的原始數字、重複結算、帳本對帳值，依時間範圍與維度回傳。
工作階段、在線取樣、下注確認延遲、用戶端回報不在這一輪，`Describe` 標 `SOURCE_KIND_NOT_PROVIDED`。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 統計端點只在獨立的統計監聽埠：公開埠打 `/arcadeops/v1/describe`、`/arcadeops/v1/stats` 得 404；統計埠沒有營運金鑰或金鑰錯得 401，兩種回應相同；目前與上一把金鑰都收；驗證在讀本文之前 | L3（`games/slots/internal/app`） |
| S2 | 查詢形狀照 SPEC §4、§7：未對齊、超過範圍、列數超過上限被拒且不截斷；不認得的維度、分桶、玩家種類與重複的 `group_by` 被拒；維度字串格式不合被拒；不在 `group_by` 的維度回零值；`OperationsRow` 的版本與下注種類恆為空字串；`filter` 指定版本或下注種類時 `operations_rows` 是空的；全零的列不回；`buckets` 每桶一筆；排序照 §4；分桶依台北時間；本文超過 4 KiB 得 413；同時超過 2 個查詢得 503 並帶 `retry_after_ms` | L1（`games/slots/internal/opsstats`）；本文與並行的上限改由 platform/opsmetrics 的外殼負責（[c-slots-ops-svclink](c-slots-ops-svclink.md)） |
| S3 | 金額：已知一組局寫入後，`wager_total`、`payout_total`、`settlements`、`event_wager_sq_sum`、`distinct_players` 與手算完全相等；`refund_total` 為 0；分鐘桶相加等於 `BUCKET_ALL`；同一局號重送不多算 | L1 |
| S4 | 統計不受記憶體儲存的修剪與移除影響：玩家的舊局被修剪、玩家被整個移除之後，`BUCKET_ALL` 的數字不變 | L1（`games/slots/internal/settle` 接統計紀錄） |
| S5 | 重複結算照 SPEC §6.2：繞過寫入路徑寫入的重複，同一分鐘、跨分鐘、跨部署版本各算 1；兩位玩家或兩款同一個局號算 0；一筆押注加一筆結果算 0；§9 的來源換手例子逐分鐘相符，照「取最多的那一種來源」寫的錯誤實作會失敗 | L1 |
| S6 | 帳本對帳照 SPEC §6.3：正常資料三個差額逐桶為 0；少寫一筆分錄、多寫一筆孤兒分錄、派彩分錄對上沒有贏分的局，差額都不為 0；開戶發放不進任何帳本值 | L1 |
| S7 | 玩家維度（F3 第一部分）：真人、兩次演練、兩個族群跨演練分布的資料，四種過濾各等於手算子集；訪客登入拿不到 bot 身分；演練登入要演練憑證，錯了被拒並計入失敗限流 | L1（`opsstats`、`drill`、`api`）、L3 |
| S8 | F2：bot 以演練登入、轉 N 局，自己記的押注與派彩總額等於 `QueryStats`（`PLAYER_KIND_BOT`、該演練、該族群、`BUCKET_ALL`）的 `wager_total`、`payout_total`，`refund_total` 為 0，逐位相等 | L3 |
| S9 | `Describe`：`metric_sources` 涵蓋三個訊息的每個欄位，沒做的標 `SOURCE_KIND_NOT_PROVIDED`；`theoretical_rtps` 列出每個（RTP 版本, 款式），RTP 等於款式資料的宣告值，σ² 等於數學報告的精確值；`settlement_scope` 是 `PER_WAGER`；`complete_until_unix_ms` 回 0（SPEC §4 過渡規則） | L1 |
| S10 | 不洩漏：回應與 `Describe` 裡沒有玩家 id、局號、憑證；日誌不記營運金鑰與演練憑證 | L1、審查者比對 |
| S11 | 統計紀錄塞滿時的堆積在預算內（另計，不吃記憶體儲存的 48 MB） | L1（`TestJournalFitsItsBudget`） |
| A | 07 A 節：A1、A2、A6、A7 適用；沒有畫面，A3、A4、A5、A8 不適用 | CI；流程審查 |
