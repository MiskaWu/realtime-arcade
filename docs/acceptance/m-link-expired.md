# M 搶記憶體：內部連線的憑據過期時照常收玩家：驗收條件

來源：裁決 [D-2026-12-18-Z-01](../decisions/2026-12-18-Z-01.md)，協調線分派（2026-12-18）。正式站的營運後台要接真的統計，三款都會帶一份 90 天到期的內部連線憑據（[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 10）。改之前，憑據過期後伺服器一重啟就起不來：統計與 GM 是輔助，卻把玩家一起擋在外面。

分界線是「部署當下發現得了嗎」：設定缺漏、檔案壞掉、身分不對，部署時就會失敗，舊版照常服務，所以照舊不啟動；過期是部署成功之後過了一段時間才發生，下一次重啟可能是主機重開，沒有人在看，所以不能拖著遊戲停。

「過期」由 `platform/svclink` 判斷（`svclink.ErrExpired`，[p-svclink.md](p-svclink.md) SL17），三款共用同一個判斷；遊戲不自己解憑證檔、不比錯誤文字。

| # | 條件 | 檢查方式 |
|---|---|---|
| LE1 | 憑據過期（葉憑證過期，或葉憑證與 CA 都過期）時伺服器照常啟動，公開埠收得到玩家；統計監聽與 GM 監聽都不開，伺服器沒有去綁它們的埠；關機照常 | `TestExpiredLinkStillServesPlayers`（兩個埠由測試占住，伺服器要綁就起不來；啟動日誌沒有它們的位址；lessons L-916） |
| LE2 | 記恰好一筆 Error，寫明過期、哪些監聽沒開、要整組重發並重新部署；兩個監聽共用一份憑據，不各記一筆；不記憑據的內容 | `TestExpiredLinkStillServesPlayers` |
| LE3 | 只放寬過期：還沒生效，或過期之外另有一處不對（別款的身分、用戶端憑證、私鑰對不上、CA 沒簽它、檔案壞掉、找不到 edge 位址），照舊不啟動。統計與 GM 各自單獨開時都一樣 | `TestExpiredLinkOnlyExcusesExpiry` |
| LE4 | 憑據沒過期時行為不變 | `TestStatsLink`、`TestServeOpensStatsLink`、`TestStatsLinkFailsFast`、`TestServeOpensGMLinkAndClosesItFirst` |

不在這一項：到期提醒（ADR-0006 決策 10，另開一項）；不重啟就換上新憑據（換發照舊是整組重發加重新部署）；執行中途過期（監聽還開著，對方握手時就不收，遊戲本來就不受影響）。
