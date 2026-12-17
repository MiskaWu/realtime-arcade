# G GM 後台：正式帳號的稽核紀錄存成檔案：驗收條件

來源：[D-2026-12-18-G-01](../decisions/2026-12-18-G-01.md)；ADR-0005 決策 9「示範與正式資料不放在同一份稽核紀錄」。

範圍：`platform/gm` 的稽核紀錄連接埠、記憶體版與新的檔案版、服務與組裝；只影響預備站（正式站沒有正式帳號）。
不在這一項：GM 的卷與每日備份（部署線）；登入寫進稽核紀錄；停用帳號懸著的意圖由別人接手。

| # | 條件 | 檢查方式 |
|---|---|---|
| AF1 | 記憶體版與檔案版跑同一套契約：只能附加、序號連續、雜湊串得起來、一個編號最多一筆意圖與一筆結果、每個欄位原樣存得回來、拿出來的是副本、筆數上限 | `gmtest.RunAudit`，兩個套件的 `TestAuditContract` |
| AF2 | 重新部署之後，正式帳號的稽核紀錄與還沒決定的申請都在，申請核准得了；登入照舊要重來 | `audits_test.go` 的 `TestRealAuditSurvivesRedeploy`、`filestore` 的 `TestReopenKeepsEverything` |
| AF3 | 兩份同時在跑：一份寫的另一份馬上看得到、接在它後面，一筆不掉、一條鏈 | `TestTwoServicesShareTheFile` |
| AF4 | 兩份同時在跑時，判斷與寫入之間有別人先寫，就重新判斷：同一筆申請只有一個人決定得了、累計門檻不會被兩份各算一半、同一道指令只記一次帳 | `twoservices_test.go` |
| AF5 | 寫到一半當機：最後一行停在任何一個位元組都打得開，只少那一筆還沒回覆成功的；真的把程序殺掉，回覆成功過的每一筆都在 | `TestHalfWrittenLastLine`、`TestOtherServiceDiesMidWrite`、`TestKilledProcessLosesNothingAcknowledged` |
| AF6 | 檔案壞掉（改內容、少一行、多一行、換順序、亂碼、不認得的欄位）：服務不啟動，檔案一個位元組都不動；執行中被改，定期重讀抓得到 | `TestCorruptFileIsRefusedUntouched`、`TestFileChangedWhileRunning`、`TestCorruptAuditStopsStartup`、`TestChainWatchRereadsStoredAudit` |
| AF7 | 磁碟寫不進去（完全寫不進、寫一部分、落盤失敗、退不回原本的長度）：那一筆回錯、記一行 Error，之前的都在；磁碟好了用同一個編號再送就成功。資料夾寫不進去時服務不啟動 | `disk_test.go`、`TestOpenNeedsAWritableDirectory` |
| AF8 | 示範身分的紀錄不進檔案，每次部署清空；示範灌滿自己那一份，正式帳號照常；正式帳號的稽核紀錄頁只有正式的 | `TestRealAuditSurvivesRedeploy`、`TestDemoSeesOnlyDemoRecords`、`TestDemoFullDoesNotBlockReal` |
| AF9 | 沒設 `MR_STATE_DIR` 時照舊放在記憶體；不是絕對路徑就不啟動 | `TestLoadRejects`；其他組裝測試都沒設 |
| AF10 | 兩份都滿時的記憶體在單元上限之內 | PR 說明的實測 |
| AF11 | AF3–AF7 的防護逐一拿掉，測試會失敗 | PR 說明 |
