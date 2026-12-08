# FA 搶記憶體掛在網址前綴底下：驗收條件

來源：協調線 2026-12-08 給 FA 線的工作說明。擁有者同日決定第一個對外網址是 `https://<網域>/memory-rush/`，之後大廳接手網站根目錄時遊戲網址不變；部署時 edge-caddy 以 `handle_path /memory-rush/*` 剝掉前綴再轉給伺服器（部署線 `deploy/README.md`「多款遊戲的網址怎麼分」）。規則寫在 [protocol.md §4「網址的基準」](../../games/memory-rush/docs/spec/protocol.md)。

| # | 條件 | 檢查方式 |
|---|---|---|
| P1 | 頁面在 `https://host/memory-rush/` 時，訪客登入與配對打到 `https://host/memory-rush/v1/…`，WebSocket 連到 `wss://host/memory-rush/v1/ws`；頁面在根目錄時，網址和改之前相同 | Vitest（`games/memory-rush/web/src/net/api.test.ts`） |
| P2 | 伺服器給的 `ws_url` 是對服務根解析的相對參照；Go 與 Python bot 照同一條規則解析；4 個 Go bot 經過剝前綴的代理打完一整局 | Go 單元測試、pytest、L3（`prefix_integration_test.go`） |
| P3 | 瀏覽器經過剝前綴的代理（前綴以外一律 404）打完一整局：頁面資產、API、WebSocket 都在前綴底下，去同步 0、錯誤計數 0、驗牌六項全過 | L4（`prefix.spec.ts`） |
| P4 | 根目錄部署照舊能玩：既有的 L3、L4 全過；本機開發的 Vite 代理照舊可用 | `make verify-l3`、`make verify-l4` |
| P5 | 前端用到的瀏覽器儲存鍵帶遊戲 id；伺服器的 Origin 檢查、Cookie、轉址在前綴底下正確 | 審查者核對（目前前端沒有用到儲存鍵，伺服器沒有設 Cookie、沒有絕對轉址） |
