# H 百家樂：內部連線的憑據過期時照常收玩家：驗收條件

來源：協調線 2026-12-18 分派。內部連線的憑據 90 天到期（[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 10）；營運後台線同日在百家樂實測，憑據過期後遊戲一重啟就起不來，真人玩不到。
規格是 [protocol.md](../../games/baccarat/docs/spec/protocol.md) §8「憑據過期」與 RULES.md「營運統計」的「存取」、「GM 監聽」兩列。

| # | 條件 | 檢查方式 |
|---|---|---|
| LE1 | 憑據過期（葉憑證，或葉憑證與 CA 都過期）時伺服器照常啟動：`/readyz` 是 200，訪客登得進去、進得了牌桌；設定了的統計與 GM 監聽都不開；恰好一筆 Error，寫明過期與到期時刻。只設統計、只設 GM、兩個都設都一樣 | `TestExpiredBundleStillServesPlayers`（app，L3；兩個埠先占住，真的去開就會失敗） |
| LE2 | 只放寬過期這一種：還沒生效、身分或用途不對、私鑰對不上、不是包裡的 CA 簽的、少一塊或有雜訊、找不到 edge 位址，照舊不開始服務、牌桌不開，就算憑據同時也過期 | `TestOnlyExpiryIsTolerated`（app，L3）；憑據沒過期時的同一組 `TestStatsLinkFailsFast` |
| LE3 | 規格與規章同步：protocol §8、RULES.md 的兩列、[h-ops-svclink.md](h-ops-svclink.md) B1 | 審查者比對 |
