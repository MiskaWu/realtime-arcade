# D 營運後台接真資料（預備站）：驗收條件

來源：協調線 2026-12-11 指派（擁有者：「不太可能用演的，缺的功能都要趕快補上」），[ADR-0002](../adr/0002-ops-backoffice.md) 決策 2、8，[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 2、3、5、7，
統計介面規格 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §2、§4、§10 D 列、§11，裁決 [D-2026-12-11-D-01](../decisions/2026-12-11-D-01.md)（預備站的允許版本）、[D-2026-12-11-D-02](../decisions/2026-12-11-D-02.md)（記憶體儲存的遊戲）。

分四顆交：A 後台程式（BR1–BR6、BR8）；B 部署包讓預備站的後台跑正式模式（BR7）；記憶體儲存的界線（BR9–BR11）；C 接上第一款遊戲（百家樂，BR13）；接著接老虎機（BR15；BR14 是部署後演練那一張）；BR12（狀態檔放進卷、人工清除指令）在接第一款之前單獨交。
不在這裡：各遊戲的統計監聽改用 `svclink`＋`opsmetrics` 外殼、完整界線、演練登入與不同房契約測試（各遊戲線）；ADR-0006 決策 4 的整棵比對。

| # | 條件 | 檢查方式 |
|---|---|---|
| BR1 | 營運後台經 `platform/svclink` 呼叫遊戲的統計監聽：出示 `backoffice.<專案>.internal`、只認 `<遊戲>.<專案>.internal`、依序試位子別名 `<專案>-<遊戲>-a`、`-b`，帶營運金鑰（`MR_OPS_KEY_<遊戲>`）；遊戲的錯誤照狀態碼與 `arcadeops.v1.Error` 解（401、403、介面版本不符、503）；對方身分不對時不送出。明文 HTTP 的用戶端與 `stats_url` 拆掉 | `TestLinkClientOverShell`、`TestLinkClientRejectsOtherGame`（真的 `svclink` 監聽＋`opsmetrics` 外殼＋測試 CA）、`TestLinkClientsFromConfig` |
| BR2 | 開放判斷與顯示送出的每一個查詢形狀都在 `backoffice` 範圍內（SPEC §11 L3：直接拿白名單逐一呼叫範圍檢查）；契約替身照 `backoffice` 範圍回答（範圍外 403、排除 `drill_id` 為空的紀錄） | `TestEveryQueryShapeInBackofficeScope`；替身改了之後 `public_test.go` 的開放判斷測試照常通過 |
| BR3 | 上線日自檢依 `drill_id` 分組、只看演練列（SPEC §11）：上線日之前只有補位 bot 與真人的資料時照常判斷，有演練列時標「設定錯誤」 | `TestPublicJudgmentErrors`、`TestPublicSelfCheckIgnoresFillBots` |
| BR4 | 部署的進入點（`cmd/server`）依 `MR_STAGE` 選模式：`next` 讀內嵌的預備站設定、跑正式模式（頁首沒有示範標示，未開放的款顯示「檢查中」）；沒設或 `prod` 是示範模式（ADR-0006 決策 5）；其他值不啟動。只剩這一個進入點 | `cmd/server` 的 `TestStageSelectsMode`、`TestLiveModeHasNoDemoLabel`；`TestSiteConfigs` |
| BR5 | 預備站的允許版本（裁決 D-2026-12-11-D-01）：`allow_deployed_build: true` 的遊戲把 `MR_BUILD_VERSION` 當成唯一允許的版本，它不是 `sha-` 加 7 位十六進位就不啟動；只有預備站的設定能寫、不能和手填清單並用；手填清單拒收 `dev`、`unknown`；頁面寫明只顯示目前部署版本上的演練；預備站打開開關的遊戲，`RULES.md` 要有指向測試的「演練與真人不同房」條目 | `TestDeployedBuild`、`TestSiteConfigs`、`TestConfigRejectsBadValues`、`TestPublicDeployedBuildOnly`、`TestSiteOpenGamesHaveIsolationRule` |
| BR6 | 憑證產生腳本寫進 Parameter Store 的名稱只有英數與底線（`/<專案>/svc_memory_rush`）：平台同步秘密時名稱不合會讓整次部署失敗；憑證的身分照舊帶連字號 | `scripts/svc-certs.test.sh`（`make test-scripts`） |
| BR7 | 預備站的營運後台單元帶 `MR_STAGE`（照專案代入 `next`）與 `MR_BUILD_VERSION`（映像標籤）；遊戲單元也帶同一個 `MR_BUILD_VERSION`；預備環境的值要是 `sha-` 加 7 位十六進位（打包時就擋）、標籤不能有兩個連續底線；正式環境的後台是 `prod`，照舊示範；兩邊都不拿秘密 | `deploy/bundle/check.test.sh`（B 顆與快審的補強） |
| BR8 | 遊戲給的文字一律限長度再顯示（SPEC §10 D 列；跳脫由範本做）；演練編號不合 SPEC §3 格式的列不公開 | `TestGameTextLimited` |
| BR9 | `platform/svclink` 的每個回應（讀取、寫入、查位子、錯誤與 404）帶這個監聽的位子與開機編號（`Svclink-Slot`、`Svclink-Boot`）；後台的用戶端把它交給要的呼叫端，遊戲回錯誤時也交（SPEC §4 記憶體儲存的遊戲） | `TestResponsesCarryTarget`、`TestLinkClientReportsOrigin` |
| BR10 | 設定標 `memory_store` 的遊戲（預備站的老虎機、百家樂）：換了開機編號就把 M 從零重記、不標倒退；同一個開機編號之內倒退照標；標記不因換了開機編號而清掉；回應沒帶開機編號照舊比較；一次刷新的回應來自不同的開機編號，這次「暫時無法判斷」；頁面寫明「伺服器重啟後從零重算」；打開開關時 `RULES.md` 要寫明「記憶體儲存」。落庫的遊戲照舊 | `TestMemoryStoreBootResetsBoundary`、`TestMemoryStoreMixedBootsHidden`、`TestSiteConfigs`、`TestSiteOpenGamesHaveIsolationRule` |
| BR11 | 遊戲的用戶端 `Describe` 回空值而且沒有錯誤時，那款這次「暫時無法判斷」，刷新不當掉 | `TestNilDescribeUnavailable` |
| BR12 | 接上第一款之前：界線倒退的標記改寫進部署給的卷（現在寫在暫存資料夾，後台重啟就清掉），進入點補上人工清除標記的指令（#181 審查提出） | `TestTrackerSharesStateFile`（兩個位子與清除指令開同一個檔：看得到彼此的標記、不互相蓋掉、同時寫不掉更新）、`TestOpenTrackerRemovesStaleTemp`（開檔時在鎖裡清掉寫到一半留下的暫存檔）、`TestStateDir`、`TestClearRegressedCommand`（打錯代號時列出狀態檔裡有的代號）；部署：`deploy/bundle/check.test.sh` 的狀態卷案例（只掛自己的卷、一定要掛、`MR_STATE_DIR` 指到掛載點、別的單元不掛它） |
| BR13 | 預備站接上百家樂的統計連線（ADR-0006 決策 5、裁決 [D-2026-12-15-D-01](../decisions/2026-12-15-D-01.md)）：統計連線是依環境的設定表的列（`deploy/bundle/secrets.tsv`、`vars.tsv`）：百家樂多 `MR_STATS_PORT=9100` 與自己的營運金鑰 `MR_OPS_KEY`，營運後台多自己的內部連線憑據與百家樂的營運金鑰 `MR_OPS_KEY_BACCARAT`；表的規則把營運金鑰與統計監聽綁成對、名稱與變數名逐字綁定，表沒給的憑據與營運金鑰在任何單元都擋；正式環境任何單元都沒有；表上接上統計的遊戲與預備站設定打開公開開關的遊戲相同、埠相同；後台打開了遊戲卻少了憑據或金鑰就不啟動；預備站部署後從外面確認後台就緒（憑據、營運金鑰與狀態檔的卷都要可用才會就緒） | `deploy/bundle/check.test.sh`、`TestSiteStatsLinkMatchesDeploy`、`TestLiveModeHasNoDemoLabel`、`TestOpenTrackerFailsOnReadOnlyDir`；部署後：`image.yml` deploy-next 的「營運後台經 edge 就緒」 |
| BR15 | 預備站接上老虎機的統計連線（協調線 2026-12-16 分派，照 BR13 的做法；和 GM 接老虎機的部署列同一張，見 [b-gm-deploy.md](b-gm-deploy.md) GD9）：老虎機多 `MR_STATS_PORT=9100` 與自己的營運金鑰 `MR_OPS_KEY`，監聽用的 `MR_PROJECT`、`MR_EDGE_NET`、`MR_SLOT` 和 GM 監聽共用；營運後台多老虎機的營運金鑰 `MR_OPS_KEY_SLOTS`；預備站設定打開老虎機的公開開關、寫上 `opened_at`；表上接上統計的遊戲（現在是百家樂與老虎機）與設定打開的相同；後台少了任一款的營運金鑰就不啟動；還沒接上的搶記憶體在任何單元都沒有統計連線的行；正式環境照 BR13 什麼都沒有。合併前擁有者已把 `/arcade-next/ops_key_slots` 放進 Parameter Store，內部連線憑據四份是同一次產生的 | `deploy/bundle/check.test.sh`（預備包的老虎機與營運後台那幾行、表少了老虎機的任一把金鑰、單元少了統計監聽或金鑰）、`TestSiteStatsLinkMatchesDeploy`、`TestLiveModeHasNoDemoLabel`（兩款各少一把）；部署後：`image.yml` deploy-next 的「營運後台經 edge 就緒」 |
