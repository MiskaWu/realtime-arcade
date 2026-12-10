# H 百家樂同一來源的座位上限：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（高）：一個來源用訪客登入就能拿到足夠的憑證坐滿整桌，其他人只看到「牌桌滿了」。擁有者 12/10 決定上正式前修。修法分兩半：接上平台的每來源連線上限（[h-sourcelimit](h-sourcelimit.md)，模組是 [p-sourcelimit](p-sourcelimit.md)），以及這裡的百家樂自己的規則「同一來源在同一桌最多幾個座位」。

規格：[table.md](../../games/baccarat/docs/spec/table.md) §1「同一來源的座位上限」、§3 `SEATS_PER_SOURCE`；[protocol.md](../../games/baccarat/docs/spec/protocol.md) §3 第 4 步、§6.2 的 4005。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 同一來源在同一桌已經坐了 `SEATS_PER_SOURCE`（2）位時，第 3 位以 4005（`ERROR_CODE_TABLE_FULL`）關線：不入座、帳本沒有他的帳戶（沒發新玩家的積分）、也不記為在座 | `TestSeatsPerSource`（帳本餘額是 0）；L3 `TestSeatsPerSourceWithLiveConnections`（沒收到快照、4005） |
| S2 | 同時間別的來源照常入座、照常下注 | `TestSeatsPerSource`；L3 `TestSeatsPerSourceWithLiveConnections`（乙入座並下注被接受） |
| S3 | 同一來源有一位離座之後，被擋的那位重連就坐得進來 | `TestSeatsPerSource`；L3 `TestSeatsPerSourceWithLiveConnections` |
| S4 | 以玩家計：同一位玩家從已經坐滿上限的同一來源開新連線，照常取代舊連線（舊連線以 4009 關），不被擋 | `TestSeatsPerSourceCountsPlayers`；L3 `TestSeatsPerSourceWithLiveConnections` |
| S5 | 換來源的取代：新連線的來源在這桌已經坐了 2 位其他玩家時，新連線被擋（4005），舊連線不受影響、照常在座、押得了注 | `TestSeatsPerSourceCountsPlayers`；L3 `TestSeatsPerSourceWithLiveConnections`（乙的舊連線在下一局下注被接受） |
| S6 | 來源的認定和每來源連線上限用同一個鍵（平台模組給的票）：IPv4 以單一位址；IPv6 同一個 /64 的兩個位址算同一個來源、不同 /64 算不同；只有受信任的代理送來的 `X-Real-IP` 才採用，直接連進來的連線帶 `X-Real-IP` 換不了來源 | `TestSeatsPerSourceKeys`；L3 `TestSeatsPerSourceWithLiveConnections`（經 edge 帶 IPv6 位址）；偽造的 `X-Real-IP`：api 的 `TestWSGoesThroughSourceLimit`（同一個掛載） |
| S7 | `MR_SEATS_PER_SOURCE` 沒給時是 2；給 1 到 `TABLE_SEATS` 的整數照收；0、負數、超過 `TABLE_SEATS`、不是整數都啟動失敗；啟動日誌的設定摘要寫出實際的值 | config 的 `TestSeatsPerSource`；app 的 `TestSeatsPerSourceUpTo`（上界由 app 檢查：座位數定義在牌桌） |
| S8 | 被這條規則擋下的次數有指標（`baccarat_table_source_full_total`），和桌滿分開計 | `TestSeatsPerSource` |
| S9 | 演練與本機多 bot 照常跑：演練腳本把 `MR_SEATS_PER_SOURCE` 調高；百家樂既有的多玩家 L3 不因這條規則變紅 | `make verify-l3`（百家樂全綠）；`tools/gameday/run.sh` 的 diff |
| S10 | 改壞檢查：拿掉入座前的檢查、改成以連線計（同一位玩家的舊連線也算）、連線不記來源時，各有測試會紅 | PR 證據欄的改壞實驗 |
