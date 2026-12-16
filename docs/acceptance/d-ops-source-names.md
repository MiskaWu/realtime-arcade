# D 營運後台照規格的欄位名找來源：驗收條件

來源：協調線 2026-12-16 指派（回報總額那張 #300 的已知限制）。統計介面規格 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §9 第 2 項規定 `metric_sources` 的 `field` 寫成「訊息名.欄位名」，三款都照寫；
營運後台卻用短名字（`wager_total`）找，真實頁面點「來源」都顯示「遊戲沒有說明這個欄位的來源」，標了沒提供的欄位也不顯示「無資料」。後台的測試替身與示範資料也寫短名字，所以測試沒抓到。

| # | 條件 | 檢查方式 |
|---|---|---|
| SN1 | 欄位名只有一個來源：「訊息名.欄位名」由 `platform/opsmetrics` 的 `Key` 照協定的描述產生，不是值訊息的欄位就 panic；後台、示範資料、測試替身都經它取名字，不手寫 | `TestKey` |
| SN2 | 後台照規格的名字找來源：頁面上每個數字的來源都顯示遊戲寫的說明；同一欄位列多筆就都列出；標 `SOURCE_KIND_NOT_PROVIDED` 的欄位顯示「無資料」；回報總額沒列來源時用派彩的來源。測試裡的名字照 SPEC 逐字寫，不從程式取 | `TestSourcesBySpecNames` |
| SN3 | 三款真實的 `Describe` 走後台實際的查法，公開頁會查的每個欄位都找得到來源；後台改回短名字時三款都紅 | 三款的 `TestBackofficeFindsEverySource` |
| SN4 | （#310 資安審查建議併入）每款用自己的營運金鑰：兩款各一把不同的金鑰、各自的統計監聽只收自己那把，兩款都查得到；部署把兩把對調時兩款都查不到。預備站設定開頭的前提第 3 條寫明演練憑證 `drill_key_<遊戲>` 要同一把放兩處 | `TestLinkClientsUseEachGamesOwnKey`（把後台改成每款讀同一把金鑰時紅）；`platform/backoffice/sites/next.yaml` 開頭註解 |
