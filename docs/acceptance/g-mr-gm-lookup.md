# G 搶記憶體接 GM：唯讀的局紀錄查詢：驗收條件

來源：協調線分派（2026-12-16）：搶記憶體是 GM 後台剩下最大的缺口。GM 線盤點後回報搶記憶體沒有跨局的積分（每局每人從 1000 起算），協調線定方向「只接查詢」，另要求寫清楚三件事：(a) 查詢只回這款自己的局紀錄（座位快照、押注、派彩、退款），不回能識別真人的資料（例如連線位址、裝置資訊），查詢本身寫進 GM 稽核；(b) 一次查詢的筆數與時間範圍上限；(c) GM 畫面對搶記憶體的「調整」改成白話說明、按鈕不出現（不是按了才報錯）。

設計：[搶記憶體 protocol.md](../../games/memory-rush/docs/spec/protocol.md) §9（遊戲那一側）、[ADR-0005](../adr/0005-gm-backoffice.md) 決策 11（GM 那一側）、[ADR-0006](../adr/0006-platform-to-game-link.md) 類 B 的影響範圍。

分三張 PR，照順序：設計（ML1）→ GM 那一側（ML2–ML8，只動 `platform/`）→ 搶記憶體的唯讀監聽與部署表的列（ML9–ML17，只動搶記憶體與 `deploy/`，排在 D 線搶記憶體統計那張合併之後，共用它加的 `MR_PROJECT`、`MR_EDGE_NET`、`MR_SLOT` 與 `svc_memory_rush`）。第二張先合也安全：沒給 `MR_GM_MEMORY_RUSH_PORT` 時搶記憶體的列只有說明，畫面標沒接上。

不在這一項：跨局錢包（擁有者 2026-12-16 拍板：搶記憶體維持只查詢，不加跨局積分）；在遊戲畫面露出玩家編號或局號（介面變更，照 `docs/ui-design.md` 另立）；正式站的查詢（正式環境的 GM 不接遊戲，ADR-0005 決策 5）。

| # | 條件 | 檢查方式 |
|---|---|---|
| ML1 | 設計寫進 protocol.md §9、ADR-0005 決策 11、ADR-0006 類 B；不改規則（`rules_version`）與玩家的協定（proto） | 審查；`make verify-l0`（文件連結） |
| ML2 | 遊戲清單每一列宣告功能 `features`（`points`、`matches`，沒寫是 `[points]`）與說明 `note`；載入時驗：功能只收這兩個、不重複、不空；`matches` 要有 `link`；沒有 `points` 的列要有 `note`。搶記憶體的列是 `{id: memory-rush, …, link: {game: memory-rush}, features: [matches], note: …}` | `games_test.go` 表格測試 |
| ML3 | 沒有 `points` 的遊戲：工作台不出現調整按鈕與抽屜（元素不存在，不是停用），原地顯示 `note`；`/v1/info` 的遊戲帶功能與說明；`POST /v1/adjust` 回 `not_adjustable` 並寫一筆被拒的稽核紀錄；不建帳本與替身 | 服務的單元測試；`platform/gm/e2e` 斷言元素不存在、三個尺寸截圖 |
| ML4 | 服務名稱收連字號：`memory-rush` 組出 `MR_GM_MEMORY_RUSH_PORT`、位子別名 `<專案>-memory-rush-a`／`-b`、身分 `memory-rush.<專案>.internal`；連字號開頭或結尾、大寫、超過 40 字拒絕；和 `per-env.sh` 的換法用同一組例子綁住 | `games_test.go`、`deploy/bundle/check.test.sh` |
| ML5 | `match.view` 動作：客服、營運允許；檢視、核准、示範身分拒絕（`forbidden`、`demo_game`）；README 權限表同步；`player.view` 的說明改成只有帳本 | `TestMatrixMatchesSpec`、`perm_test.go` |
| ML6 | 每次查詢先寫一筆稽核紀錄再問遊戲：輸入含遊戲、玩家、範圍或局號、原因；原因照決策 8 驗；寫不進去（`store_full`）不問遊戲；遊戲失敗或逾時紀錄照樣在；結果不進稽核；新欄位沒有值時雜湊和改之前相同（固定的舊紀錄雜湊當測試向量） | 服務的單元測試（假遊戲數呼叫次數）、`record_test.go` |
| ML7 | 每個帳號每小時 60 次，第 61 次回 429、稽核紀錄筆數不變、遊戲沒被呼叫 | `api_test.go` |
| ML8 | 局紀錄的轉接器經 svclink 讀，兩個位子任一個回就用；只認 `platform/gm/testdata/matchlink_examples.json` 上的形狀，其他一律是「查不到確定的結果」；正式環境搶記憶體的列沒有查詢 | `gamelink` 的測試、`config_test.go` |
| ML9 | 開關：有 `MR_GM_PORT` 且 `MR_STAGE=next` 才開；`prod` 或沒設不開並記警告；`MR_STAGE` 其他值與 `MR_GM_LOOKUPS_PER_HOUR` 不合（非正整數、超過 3,600）伺服器不啟動 | `config` 的表格測試 |
| ML10 | 只收 GM 的身分（其他身分握手失敗）；綁在 edge 位址；公開埠與管理埠沒有 `/gm/v1/` 的路徑（404）；收到停機訊號時先關 | L3 整合測試 |
| ML11 | 只讀：只有 GET 路由；查詢在 `READ ONLY` 交易、帶 2 秒等待上限，整個請求另有 2 秒總期限、包含向連線池借連線的等待（#308 設計審查第 4 點）；L3 對真的 PostgreSQL 查清單與明細各一次，前後各表的列數與內容雜湊相同 | L3 整合測試 |
| ML12 | 回應的鍵集合逐欄比對 §9 的表：沒有連線位址、裝置資訊、名稱、建立時間、演練欄位、種子、其他座位；同局其他真人的座位查不到（用他的局號加別人的玩家編號回 404） | L3 整合測試 |
| ML13 | 上限：範圍超過 7 天、早於 90 天、晚於今天、只給一個日期、`from` 晚於 `to` 回 400；清單 50 局與游標接得上、不重不漏，偽造或別人的游標只會縮小結果；明細的局也受 90 天限制（#308 設計審查第 5 點）；局號與玩家編號的 `.`、`..` 不碰資料庫（#316 資安審查）；明細超過 500 筆回 503；同時第 3 個查詢回 503 `busy`；每小時上限到了回 503 | 處理程式的單元測試、L3 |
| ML14 | 進行中的局查不到；局落庫之後查得到；被統計守門擋下的局照樣查得到；bot 座位查不到；演練玩家照樣查得到、回應不帶演練欄位，寫進 protocol.md §9（#308 設計審查第 7 點） | L3 整合測試 |
| ML15 | 用正式的兩個查詢在 PostgreSQL 18 跑 `EXPLAIN (ANALYZE, BUFFERS)`，清單走 `match_players_day_idx`、明細走 `mr_settlements_key` 與 `mr_refunds_key`，結果存進 `games/memory-rush/perf/explain/` | 檔案與 PR 說明 |
| ML16 | 部署：預備站加 `memory-rush MR_STAGE next`、`memory-rush MR_GM_PORT` 與 GM 的 `MR_GM_MEMORY_RUSH_PORT`（同一個值、成對）；不另加 `MR_PROJECT`、`MR_EDGE_NET`、`MR_SLOT`、`svc_memory_rush`（D 線那張已有）；正式包沒有任何一列；`check.test.sh` 原本「搶記憶體不帶 `MR_STAGE`」改成「預備有、正式沒有」 | `deploy/bundle/check.test.sh`、`per-env.sh` |
| ML17 | RULES.md 加「GM 監聽（唯讀）」一列指向上面的測試；撤回只要刪掉 ML16 那一對埠（protocol.md §9「撤回」） | `scripts/check-game-conformance.sh` |
