# G GM 後台：登入寫進稽核紀錄、頁首顯示上次登入：驗收條件

來源：協調線 2026-12-18 指派（GM 正式站決策的 B6）；[g-gm-audit-file](g-gm-audit-file.md) 上線之後，「上次登入」才撐得過重新部署。

範圍：`platform/gm` 的服務、HTTP API 與登入後的畫面；只影響收正式帳號的環境（本機與預備站）。
不在這一項：登入失敗寫進稽核紀錄（照舊記在日誌：任何人都能製造失敗，會把上限灌滿）；第二道登入驗證；示範身分的登入（人人可登，沒有「上次」）。

| # | 條件 | 檢查方式 |
|---|---|---|
| SA1 | 正式帳號每次登入成功寫一筆稽核紀錄（時間、帳號、角色），算進雜湊鏈；登入失敗、示範登入不寫 | `signin_test.go` 的 `TestSignInIsAudited`、`TestSignInIsForRealAccountsOnly`；`internal/api` 的 `TestSignInShowsLastTime` |
| SA2 | 登入回應與 `GET /v1/me` 帶這個帳號自己上一次登入的時間；第一次登入、示範身分沒有這一欄；別人的登入不算。找上一次時只讀這個帳號的登入，不複製整份紀錄（稽核紀錄多了「帳號」「動作」兩個篩選條件） | `TestSignInShowsLastTime`、`TestSignInIsAudited`；`gmtest.RunAudit` 的「依條件列出」，兩種儲存都跑 |
| SA3 | 頁首寫「上次登入 月/日 時:分」，第一次寫「沒有更早的登入紀錄」；重新整理、重新部署之後照樣對；示範身分不顯示 | `signin.spec.ts` |
| SA4 | 稽核紀錄寫不進去時不發權杖（503）：沒有留下紀錄的登入不放行。只有登入的筆數滿了例外：照樣登入並記 Error，否則所有人都被鎖在外面 | `TestSignInWhenAuditFails` |
| SA5 | 登入另算一份筆數上限，灌滿了擋不住調整、申請與查詢 | `gmtest.RunAudit` 的上限那一組，兩種儲存都跑 |
| SA6 | 稽核紀錄頁列出登入，動作寫「登入」；登入不在權限表上，送不進指令 | `console_test.go`、`signin.spec.ts`、`TestSignInIsForRealAccountsOnly` |
| SA7 | 三種尺寸的頁首不超出、不蓋到登出與換身分；登入紀錄已滿時那一句也一樣 | `layout.spec.ts`、`make gm-shots` 的截圖 |
| SA8 | 登入紀錄已滿時照樣登入（SA4），登入回應與 `GET /v1/me` 帶 `sign_ins_full`，頁首寫「登入紀錄已滿，上次登入不準」 | `TestSignInWhenAuditFails`、`TestSignInShowsLastTime`；`signin.spec.ts` |
| SA9 | 發權杖失敗時記一行日誌，帶帳號與原因 | `TestSignInLogsWhenNoToken` |
