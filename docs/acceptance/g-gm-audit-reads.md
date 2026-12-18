# G GM 後台：讀稽核紀錄只取要的那幾筆：驗收條件

來源：協調線 2026-12-18 指派（GM 登入寫進稽核紀錄那張的審查後續）。[g-gm-audit-file](g-gm-audit-file.md) 的筆數上限量的是常駐的記憶體；這一項管每次讀要複製多少。

範圍：`platform/gm` 的稽核紀錄介面（兩種儲存）與服務的讀取路徑。
不在這一項：定時驗整條雜湊鏈（要讀每一筆，一個間隔一次，不隨開頁的人數增加）；稽核紀錄頁（已經分頁）。

| # | 條件 | 檢查方式 |
|---|---|---|
| AR1 | 列稽核紀錄多兩個條件：只列申請的進展（提出、核准、駁回與套用的紀錄）、只列懸著的意圖（決定記帳、同一個編號還沒有結果）；兩種儲存結果一樣 | `gmtest.RunAudit` 的「只列申請的進展與懸著的意圖」，記憶體版與檔案版都跑 |
| AR2 | 待決申請、卡住的調整、玩家明細、直接調整（算累計門檻）與核准只讀要的那幾筆：查詢、登入與無關的指令不複製 | `read_test.go` 的 `TestReadsTakeOnlyWhatTheyNeed`；改之前的程式跑這條是紅的 |
| AR3 | 頁面與指令的結果和以前一樣 | 既有的 `TestPlayerShowsEffectiveAdjustments`、`TestDanglingIntentsAreListed`、`TestThresholdIsCumulative`、`TestReject`、`TestSameRequestIDInBothLogs` 與接手的測試照過 |
| AR4 | 兩份紀錄三類都滿（原因與玩家碼放到最長）、三個人同時打開待決申請、卡住的調整與玩家明細，堆積最高在 `GOMEMLIMIT`（96 MiB）之內，數字記在 `auditlog.MaxRecords` 的說明 | 實測：改之前開一次這三頁配置約 180 MiB、三個人同時開最高約 81 MiB；改之後約 17 MiB、約 54 MiB |
