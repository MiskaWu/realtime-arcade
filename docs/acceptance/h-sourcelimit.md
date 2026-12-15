# H 百家樂接上每來源上限（platform/sourcelimit）：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（高：WebSocket 沒有每來源的連線上限，一個來源就能開滿牌桌的連線；未完成握手的連線沒有上限）、P-02（中：IPv6 的登入限流以單一位址為鍵，換位址就繞過）、P-03 的限流表那一半（表沒有筆數上限）。
做法照 [platform/sourcelimit README「怎麼接」](../../platform/sourcelimit/README.md#怎麼接)的六步；數值用 README 建議值「百家樂、老虎機」那一欄。
「同一來源在同一桌最多幾席」是百家樂自己的規則，另一個分支做，不在這裡。

| # | 條件 | 檢查方式 |
|---|---|---|
| HS1 | 數值寫進規格：protocol.md §5.3 寫五個連線上限與登入的限流表上限，§3 寫明超量在升級之前回 429／503、未完成握手被擠掉時直接斷線，用戶端照斷線（1006）退避重連；規章 RULES.md 有一列指向測試 | `scripts/check-doc-tests.sh`；人工看 diff |
| HS2 | 設定：五個上限讀 `MR_CONN_*` 環境變數，預設是規格的正式值（16、1,024、128、128、16；2026-12-15 每來源由 4 調成 16，來源數同步降到 1/4）；零、負數、非數字、區塊的大於全站的都讓啟動失敗；啟動日誌印出生效的值；預設的最壞連線總數 `Pending + MaxSources × PerSource` 不超過 3,072，區塊的兩個值是全站的 1/8 | `TestConnLimits`、`TestConnLimitsKeepMemoryBound` |
| HS3 | 取來源照驗收 E4：連線的對端；對端是受信任的代理時才採用它的 `X-Real-IP`；直連的人自己帶的 `X-Real-IP` 不算；IPv6 取 /64 | `TestWSGoesThroughSourceLimit`、`TestGuestLimit` |
| HS4 | 登入限流換成平台模組：同一個 /64 的不同 IPv6 位址共用一份額度，不同的 /64 各自一份；舊的權杖桶刪掉，不留兩份 | `TestGuestLimit`；`git grep -n newLimiter games/baccarat` 沒有結果 |
| HS5 | 同一來源超過上限的連線在升級之前就被拒（429），不進牌桌；別的來源照常進 | `TestWSPerSourceRejectedBeforeUpgrade`；L3 `TestSourceLimitWithLiveConnections` |
| HS6 | 用真連線、在連線還活著時量（經受信任的代理帶 `X-Real-IP`）：同一來源兩條入座後第三條被拒，別的來源照常入座；同一區塊的未完成握手超過上限時，最舊的那條被直接關掉、之前收不到任何下行，也不是等到握手逾時；握手完成後不再算未完成握手；全部斷線之後計數全部歸零 | L3 `TestSourceLimitWithLiveConnections` |
| HS7 | 牌桌在驗完憑證之後、入座之前回報握手完成；回報失敗（這條在驗憑證的同時被擠掉，或完成握手的來源數已滿）就不入座、不佔帳本 | L3 `TestSourceLimitWithLiveConnections`（拿掉回報時來源數是 0、未完成握手 3 條，測試會紅） |
| HS8 | 指標：來源數、區塊數、連線數、未完成握手數、拒絕次數（依原因）、擠掉次數（依範圍）、登入被擋的次數與限流表的來源數、表滿擠掉的次數都在管理埠的指標上 | `TestSourceLimitMetrics` |
| HS9 | 沒設定受信任的代理、又不是測試模式時，啟動印警告（在 edge 後面時全站會算成同一個來源） | 人工看 diff（app 啟動時的 `logger.Warn`） |
| HS10 | 測試與演練調高上限：L3 與演練的用戶端都從同一個位址連，設定放寬到不會擋；演練腳本帶 `MR_CONN_*` | L3 全套綠；`tools/gameday/run.sh` 的 diff |
| HS11 | 改壞就會紅：拿掉 `/v1/ws` 的掛載，或拿掉握手完成的回報，L3 都會紅 | PR 證據欄的改壞實驗 |
