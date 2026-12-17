# C 老虎機：服務連線憑據過期時照常開門：驗收條件

來源：裁決 [D-2026-12-18-Z-01](../decisions/2026-12-18-Z-01.md)。正式站的統計監聽即將打開，憑據 90 天到期；到期之後容器只要重啟，老虎機就整個起不來，玩家也進不來。
規格：[game-rules.md](../../games/slots/docs/spec/game-rules.md) §17「統計監聽」、§18「開不開」；[RULES.md](../../games/slots/RULES.md)「營運統計」；[ADR-0006](../adr/0006-platform-to-game-link.md) 的「後果」。平台那一半是 [p-svclink](p-svclink.md) SL17（`svclink.ErrExpired`），三款遊戲共用。

| # | 條件 | 檢查方式 |
|---|---|---|
| LE1 | 葉憑證過期、葉憑證與 CA 都過期（部署腳本發的兩張同一天到期），統計與 GM 監聽都有設定：伺服器照常啟動，玩家登入、進場、轉得了一局 | `TestExpiredLinkStillServesPlayers`（L3，真的 listener） |
| LE2 | 同一個情況下兩個監聽都不開（兩個埠都沒有人去綁），關機照常 | 同上：測試先占住那兩個埠，去綁就會啟動失敗 |
| LE3 | 恰好記一筆 Error，寫明憑據過期、幾號到期；不分兩個監聽各記一筆 | 同上 |
| LE4 | 只放寬過期這一種。還沒生效的照舊不啟動；過期而且另有一處不對的也照舊不啟動：憑據是別款的、用戶端憑證、私鑰對不上、CA 沒簽它、檔案後面有雜訊、找不到 edge 位址、專案名稱寫錯、營運金鑰太短、GM 上限不合規定。統計與 GM 單獨開各驗一次 | `TestExpiredLinkOnlyExcusesExpiry`（L3） |
| LE5 | 既有的啟動失敗條件不變 | `TestStatsLinkFailsFast`、`TestGMLinkFailsFast`（L3，不改） |
