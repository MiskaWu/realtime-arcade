# G GM 後台：轉接器測試不靠時間決定先後：驗收條件

來源：GM 後續待辦第 10 件（協調線排定，2026-12-15）：`platform/gm/gamelink` 的 `TestMaybeDeliveredRetriesSameSlot` 在 g/gm-stage-review-2 的 L3 偶發紅（同一顆重跑全過）。查下去同一種寫法在 `platform/svclink` 的測試還有兩處、等待上限偏短的一處，一起處理。

範圍：`platform/gm/gamelink`、`platform/svclink` 的測試與一個掃描測試；不改產品程式。
不在這一項：伺服器端的握手逾時測試（`TestHandshakeTimeout` 的 200 毫秒是伺服器自己的設定，上限給 3 秒，方向相反、不會因為負載變紅）。

| # | 條件 | 檢查方式 |
|---|---|---|
| T1 | 「可能已送到」由事件造成：假遊戲收到那一次請求之後，測試才取消請求；不靠呼叫端的等待上限先到。轉接器測試取位子時只開位子 a，標記一定是 a，之後才開位子 b | `TestMaybeDeliveredRetriesSameSlot`、`TestWriteNeverSwitchesAddress` |
| T2 | 測試本身要測等待上限（處理程式一直不回、第一個位址卡住換下一個）時用整秒：讀取有兩個位址時，每個位址的撥號與握手分到至少 1 秒 | `platform/svclink/client_test.go` |
| T3 | 卡住的假遊戲在關位子之前一定被放開：測試中途失敗也不會卡在關機 | `gamelink_test.go` 的 `world.game` |
| T4 | 機械擋：repo 內所有測試建 svclink 呼叫端時，等待上限只能不寫或寫成整秒的常數；掃描先用片段對照確認抓得到與放得過，且至少看到一個呼叫端設定，掃不到就紅 | `platform/svclink/timeout_guard_test.go` |
| T5 | 證據：改之前的三處在撥號加握手慢 0.2～0.6 秒時都紅（取到位子 b，或變成沒送到）；改之後在同樣的延遲下全過；改過的測試在 `-race` 下連跑 100～200 次全過 | PR 說明 |
