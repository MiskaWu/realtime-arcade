# H 百家樂同一區塊的座位上限：驗收條件

來源：[#222](https://github.com/MiskaWu/realtime-arcade/issues/222)（[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) P-01 剩下的那塊）。接上平台的每來源連線上限（[h-sourcelimit](h-sourcelimit.md)）之後，座位只受連線數間接限制，連線上限調高時一個區塊能佔的座位跟著變多。這裡加上百家樂自己的規則「同一區塊在同一張真人桌最多幾位」。

規格：[table.md](../../games/baccarat/docs/spec/table.md) §1「同一區塊的座位上限」、§3 `SEATS_PER_BLOCK`；[protocol.md](../../games/baccarat/docs/spec/protocol.md) §3 第 4 步、§5.3、§6.2 的 4005。

| # | 條件 | 檢查方式 |
|---|---|---|
| B1 | 同一個 IPv4 /24 的不同位址在同一張真人桌已經坐了 `SEATS_PER_BLOCK`（16）位時，同一區塊的下一位以 4005（`ERROR_CODE_TABLE_FULL`）關線：不入座、帳本沒有他的帳戶（沒發新玩家的積分）、也不記為在座 | L3 `TestSeatsPerBlockWithLiveConnections`（規格值 16、真連線、經受信任的代理帶 `X-Real-IP`，沒收到快照、4005）；`TestSeatsPerBlock`（帳本餘額是 0） |
| B2 | 同時間別的區塊照常入座 | `TestSeatsPerBlock`；L3 `TestSeatsPerBlockWithLiveConnections` |
| B3 | 同一區塊有一位離座之後，被擋的那位重連就坐得進來 | `TestSeatsPerBlock`；L3 `TestSeatsPerBlockWithLiveConnections` |
| B4 | 以玩家計：同一位玩家從已經坐滿的區塊開新連線，照常取代舊連線（舊連線以 4009 關），不被擋；新連線換到已經坐了 `SEATS_PER_BLOCK` 位其他玩家的區塊時被擋（4005），舊連線不受影響、照常在座 | `TestSeatsPerBlockCountsPlayers` |
| B5 | 區塊和平台每來源上限的區塊相同：IPv4 /24、IPv6 /48，IPv4 映射與 NAT64 公定前綴當成裡面的 IPv4；對端位址解不開的連線全部算同一個區塊；平台改了區塊的範圍時測試會紅 | `TestSeatsPerBlockKeys`、`TestBlockMatchesSourceLimit` |
| B6 | 只管真人桌：演練桌同一個位址的演練 bot 多於 `SEATS_PER_BLOCK` 位照常入座；沒經過每來源上限的連線（沒有票）不在範圍內，正式的 `/v1/ws` 一定經過它 | L3 `TestSeatsPerBlockWithLiveConnections`；`TestSeatsPerBlockZeroMeansNoCap`、`TestSeatsPerBlockKeys` |
| B7 | `MR_SEATS_PER_BLOCK` 沒給時用規格值 16；給 1 到 `TABLE_SEATS` 的整數照收；0、負數、超過 `TABLE_SEATS`、不是整數都啟動失敗；啟動日誌的設定摘要寫出來（沒給時寫「規格值」）；規格的值和程式的常數一致 | config 的 `TestSeatsPerBlock`；app 的 `TestSeatsPerBlockUpTo`；`TestParamsMatchTableSpec` |
| B8 | 被這條規則擋下的次數有指標（`baccarat_table_block_full_total`），和桌滿分開計 | `TestSeatsPerBlock` |
| B9 | 本機演練與多 bot 照常跑：演練腳本與 L4 把 `MR_SEATS_PER_BLOCK` 調高；百家樂既有的多玩家 L3 不因這條規則變紅 | `make verify-l3`、`make verify-l4`；`tools/gameday/run.sh`、`playwright.config.ts` 的 diff |
| B10 | 改壞檢查：拿掉入座前的檢查、改成以連線計、連線不記區塊、演練桌也套上限時，各有測試會紅 | PR 證據欄的改壞實驗 |
