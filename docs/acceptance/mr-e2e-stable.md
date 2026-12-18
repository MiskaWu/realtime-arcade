# M 搶記憶體 L4 不再看機器快慢：驗收條件

來源：追蹤單 #57 與 2026-12-09 四個不相干 PR 輪流紅的 `l4-e2e`（教訓 [L-902](../lessons/L-902.md)）。規格是 [netcode.md](../../games/memory-rush/docs/spec/netcode.md) §9、§12 與 [art-direction.md](../../games/memory-rush/docs/art-direction.md) §8。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 四人同房對帳整局每個快照點：比過且一致，或落在那一頁的斷線區間裡；斷線區間數等於成功接回的次數（一次斷線重試幾次都只算一次）；斷線落在第 t tick 的 Frame 之後、快照之前時，t 算在斷線區間裡；各頁同一 tick 的伺服器雜湊相同（tick 0 除外）；沒有門檻、對局中不從外面輪詢；一頁比過的點不到一成時報告標警告 | Vitest（`checkpoints.test.ts`）；L4（`four-players.spec.ts`） |
| S2 | 按住連射與冷卻中補開：發數在扳機回報靜下來之後才數；兩發間隔不短於伺服器冷卻，按住連射每一發都在本地間隔到期後頁面畫的第一幀開出（到期到開火之間頁面沒有畫過別的幀；不用固定的毫秒門檻，lessons L-917）；按住的長短看頁面開了幾發，不看測試端的秒數；失焦與轉直向（全部放開）靜下來時的發數不超過事件當下，觸控取消（一般放開）最多多 1 發 | Vitest（`trigger.test.ts`、`predict.test.ts`）；L4（`hold-fire.spec.ts`、`mobile.spec.ts`） |
| S3 | `e2e/**/*.spec.ts` 不得直接呼叫 `waitForTimeout`；固定等待只經 `atLeast`、`quietFor` | `eslint.config.js`（`no-restricted-syntax`）；實作前在 main 上被擋 |
| S4 | 在限 4 顆 CPU 的 Linux 容器裡，改前的四人同房重現失敗；改後連跑多次全綠 | 本機容器（Playwright v1.65.2 映像），次數與結果寫在 PR |
| S5 | CI 的 `l4-e2e` 在這個分支連跑多次全綠 | CI（workflow_dispatch），連結寫在 PR |
| S6 | 測試鉤子的成員與 `predictions()` 的欄位和 netcode §12 的表逐項相同 | Vitest（`test-hook.test.ts`）；實作前紅（表少 `checkpoints()`、`triggerIdle()`、`pressedAt`） |
