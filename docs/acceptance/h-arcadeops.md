# H 百家樂的 arcadeops 統計端點：驗收條件

來源：[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §9「各遊戲要做的事」與 §10 給 H 線的那一列（#93）。這一版是最小集，協調線同意的三個預設：資料放記憶體、完整界線照 §4 過渡規則（記憶體儲存的做法見 [h-ops-boundary.md](h-ops-boundary.md)）；玩家維度從簽發的玩家編號讀，演練 bot 只能經演練登入取得（見 [h-ops-drill.md](h-ops-drill.md)），訪客永遠是真人；公開頁 /ops/ 不放百家樂。工作階段、在線取樣、延遲、用戶端回報標 `SOURCE_KIND_NOT_PROVIDED`。看得到數字的只有內部途徑（營運金鑰直接打統計端點）與演練對帳。

規格：[RULES.md](../../games/baccarat/RULES.md)「營運統計」一節；[game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §10 的 `rtp_version`。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 統計監聽的設定、憑據與開關：改由 [h-ops-svclink.md](h-ops-svclink.md) B1 規定（`MR_STATS_PORT` 加 svclink 的設定；`MR_STATS_ADDR` 拆掉）。管理埠的位址規則照舊：主機只收本機或私有網段的 IP 字面值或 localhost，開始服務前再驗實際綁到的位址；日誌只寫有幾把金鑰 | `TestStatsConfig`、`TestBindAddressGuards`（config）；`TestServeChecksBoundAddrs`（app，L3） |
| S2 | 統計監聽只有 `POST /arcadeops/v1/describe` 與 `/stats`（opsmetrics 外殼）；公開埠與管理埠打這兩個路徑 404 | `TestServeOpensStatsLink`（app，L3 經真的 `Serve`） |
| S3 | 金鑰、本文上限、同時查詢的名額、protobuf 與 protojson：改由 `platform/opsmetrics` 外殼處理（它的測試在 `platform/opsmetrics/shell_test.go`）；百家樂這一側驗金鑰缺少與不符都回 401、範圍不合回 403 | `TestStatsLink`（app，L3） |
| S4 | 查詢形狀照 SPEC §4、§7：兩端不在 0 到 2^53 毫秒之間（含貼近 int64 極值、相減會溢位的範圍，四種分桶都不 panic）、未對齊、範圍過大、列數過多（不截斷）、不認得或重複的維度、不認得的分桶、不合格式的維度字串、不支援的 interface_version 各有被拒的例子；不在 group_by 的維度是零值；營運列兩個經濟維度恆空；filter 指定 RTP 版本或下注種類時營運列為空；全零的列不回；每桶一筆 buckets；列照 §4 排序；分桶依台北時間 | `TestQueryShape`、`TestQueryRejectsTooManyRows`、`TestQueryShapes`（opsstats） |
| S5 | 金額：一組結算寫入後押注、派彩、筆數與寫入值相等；和局時閒、莊的注退回算派彩；同一個 `bet_id` 重送不多算；已扣款、還沒結算的注不進任何一側；作廢局的押注進純退款（帳本依局列出的押注分錄），不進筆數 | `TestAmounts`（opsstats）；`TestTableWritesStats`（table） |
| S6 | 容許帶：同一手同一區的注先加總再平方；列不是單一（RTP 版本, 下注種類）時不帶；分鐘桶相加等於 `BUCKET_ALL`；下注與發完牌跨分鐘時注全部歸發完牌那一分鐘 | `TestEventWagerSquares`（opsstats） |
| S7 | 局數：一手有押注開出結果才算 1，歸發完牌的時刻；作廢與沒人押的手不算；同一手多位玩家只算 1，分組後每列各算一次 | `TestRounds`（opsstats） |
| S8 | 重複結算從資料查（不用寫入時的計數）：同一分鐘、跨分鐘、跨部署版本各 1；兩位玩家同一個 `bet_id` 得 0；一筆押注加一筆結果得 0；SPEC §9 的來源換手例子 | `TestDuplicates`（opsstats，繞過寫入路徑直接寫紀錄） |
| S9 | 帳本對帳：帳本分錄與結算紀錄是兩份紀錄、由不同程式路徑寫入（帳本寫分錄、牌桌寫結算紀錄）；少一筆分錄、多一筆孤兒分錄差額都不為 0；結果類分錄的種類和結算紀錄不符是孤兒；SPEC §9 作廢局不存注的例子；新玩家的起始積分不進任何帳本值 | `TestLedgerReconciliation`（opsstats）；`TestLedgerJournal`（ledger） |
| S10 | Describe：`metric_sources` 涵蓋三個訊息的每一個欄位（用反射列，不手抄）；沒提供的欄位在每一列都不帶；`refund_total` 有一筆 `SOURCE_KIND_LEDGER_QUERY`；三區的理論 R 等於 game-rules §7.3 的分數、σ² 等於同節的變異數；`settlement_scope` 是 `SHARED_ROUND` | `TestDescribe`、`TestNotProvidedFieldsAreAbsent`（opsstats）；`TestRTPExhaustive`（sim：rules 的理論值等於窮舉） |
| S11 | 完整界線照 SPEC §4 記憶體儲存的過渡規則，RULES.md 寫明（條件見 [h-ops-boundary.md](h-ops-boundary.md)） | `TestBoundaryProperties`、`TestAmounts`（opsstats）；RULES.md |
| S12 | 兩份紀錄存在同一份統計紀錄裡、有上界：灌滿後整塊丟最舊的，堆積增量在上界內；丟過時 Describe 的來源說明寫明 | `TestJournalBounded`（opsstats） |
| S13 | 封閉環境對帳（F2 的現況版本）：只有 bot 的牌桌，bot 端記下的押注、派彩總和等於 `BUCKET_ALL` 不分組的值，帳本那一側也相等、重複 0 | `TestStatsMatchBots`（app，L3） |
| S14 | 規格與規章同步：RULES.md 寫「局」「結算事件」、用戶端鍵、下注種類、帳本對帳的兩個來源、界線的做法；game-rules 定 RTP 版本名稱 | `make check-docs`；審查者比對 |
| A | 07 A 節：A1、A2、A6、A7；沒有畫面，A3、A4、A5、A8 不適用 | CI；流程審查 |
