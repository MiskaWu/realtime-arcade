# G GM 後台：每個來源的限流改用共用模組：驗收條件

來源：#114 資安清單對帳（2026-12-17，協調線排定）。GM 的每來源限流是自己寫的權杖桶，三款遊戲與營運後台都已改用 `platform/sourcelimit`。

範圍：`platform/gm/internal/api` 的限流與來源判斷；不改數值、路由與回應。
不在這一項：各服務各有一份「從請求取來源」的函式，收成共用的一份（提給協調線）。

| # | 條件 | 檢查方式 |
|---|---|---|
| GS1 | 以來源為鍵的三道（請求、登入、寫入）用 `sourcelimit.Rate`：來源和共用模組同一套（IPv4 一個位址、IPv6 一段 /64），經受信任代理的 `X-Real-IP` 與直接連上的對端位址都一樣；另一段 /64 不受影響 | `api_test.go` 的 `TestRateLimitSourceIsIPv6Prefix` |
| GS2 | 每個來源的限流表有筆數上限（1 萬）：同一分鐘內來了更多來源，表也不超過 | `api_test.go` 的 `TestRateLimitTablesAreBounded` |
| GS3 | 數值、429 與 `Retry-After`、不信任的代理帶的標頭不算、被限流的寫入不寫紀錄，行為都不變；鍵是帳號（查局紀錄每小時）與全體（寫入合計）的兩道照舊 | `TestRateLimits`、`TestWriteRateLimit`、`TestAccountSignInIsRateLimited`、`TestLookupHourlyLimitPerAccount` |
| GS4 | GS1、GS2 的測試在改之前的實作上失敗過 | PR 說明 |
