# M 搶記憶體接上每來源上限（platform/sourcelimit）：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（高：WebSocket 沒有每來源的連線上限；未完成握手的連線沒有上限）、P-02（中：IPv6 的登入限流以單一位址為鍵，換位址就繞過）、P-03 的限流表那一半（表沒有筆數上限）。
做法照 [platform/sourcelimit README「怎麼接」](../../platform/sourcelimit/README.md#怎麼接)；數值用 README 建議值「搶記憶體」那一欄。

| # | 條件 | 檢查方式 |
|---|---|---|
| MS1 | 數值寫進規格：protocol.md §5 寫三列連線上限與說明（來源與區塊的定義、設定名稱、連線總數的上界），§4 的登入列改成以來源為鍵並寫限流表上限，§3 寫明超量在升級之前回 429／503、未完成握手被擠掉時直接斷線，用戶端照斷線（1006）退避重連，§6 註明這兩種回應的本文是純文字；規章 RULES.md 有一列指向測試 | `scripts/check-doc-tests.sh`；人工看 diff |
| MS2 | 設定：五個上限讀 `MR_CONN_*` 環境變數，預設是規格的正式值（16、2,048、512、256、64；2026-12-15 每來源由 4 調成 16，來源數同步降到 1/4）；零、負數、非數字、區塊的大於全站的都讓啟動失敗；生效的值印在啟動日誌的設定裡；預設的最壞連線總數 `Pending + MaxSources × PerSource` 不超過 10,240，區塊的兩個值是全站的 1/8 | `TestConnLimits`、`TestConnLimitsKeepMemoryBound`；人工看 diff（`Masked` 的 `conn_*`） |
| MS3 | 取來源照驗收 E4：連線的對端；對端是受信任的代理時才採用它的 `X-Real-IP`；直連的人自己帶的 `X-Real-IP` 不算；IPv6 取 /64 | `TestWSGoesThroughSourceLimit`、`TestGuestLimitKeyedByRealIPOnlyFromTrustedProxy` |
| MS4 | 登入限流換成平台模組：同一個 /64 的不同 IPv6 位址共用一份額度，不同的 /64 各自一份；表最多 10,000 個來源；舊的權杖桶刪掉，不留兩份 | `TestGuestLimitIPv6Keyed64`；`git grep -n newLimiter games/memory-rush` 沒有結果 |
| MS5 | 同一來源超過上限的連線在升級之前就被拒（429），不進房；別的來源照常進 | `TestWSPerSourceRejectedBeforeUpgrade`；L3 `TestSourceLimitWithLiveConnections` |
| MS6 | 用真連線、在連線還活著時量（經受信任的代理帶 `X-Real-IP`）：同一來源兩條進房後第三條被拒，別的來源照常進房；同一區塊的未完成握手超過上限時，最舊的那條被直接關掉、之前收不到任何下行，也不是等到握手逾時；握手完成後不再算未完成握手；全部斷線之後計數全部歸零 | L3 `TestSourceLimitWithLiveConnections` |
| MS7 | 房間在驗完 `room_token`、房間與座位也對得上之後回報握手完成；回報失敗（這條在驗憑證的同時被擠掉，或完成握手的來源數已滿）就不進房、不頂掉同座位的舊連線 | L3 `TestSourceLimitWithLiveConnections`（拿掉回報時來源數是 0、未完成握手 3 條，測試會紅） |
| MS8 | 指標：來源數、區塊數、連線數、未完成握手數、拒絕次數（依原因）、擠掉次數（依範圍）、登入被擋的次數與限流表的來源數、表滿擠掉的次數都在管理埠的指標上；設定不合理時建立失敗 | `TestSourceLimits`、`TestSourceLimitsRejectBadConfig` |
| MS9 | 測試、壓測與演練調高上限：L3、L4、壓測與演練的用戶端都從同一個位址連，設定放寬到不會擋 | L3 全套綠；L4 全套綠；`scripts/loadtest.sh`、`tools/gameday/run.sh`、`web/playwright.config.ts` 的 diff |
| MS10 | 改壞就會紅：拿掉 `/v1/ws` 的掛載，單元與 L3 都會紅（不會卡住）；拿掉握手完成的回報，L3 會紅 | PR 證據欄的改壞實驗 |
| MS11 | 握手完成時才被拒（連上時來源數還沒滿、送 `Hello` 之前被別的來源占滿）：直接斷線、收不到 `Welcome`，算進 `mr_ws_close_total{code="1006"}` | L3 `TestEstablishRejectedIsCountedAsClose`（#209 審查建議；實作前紅在「沒有指標 mr_ws_close_total{code=1006}」） |
| MS12 | 前端碰到升級之前就被拒（429／503，瀏覽器只看到 error 與 1006、沒有 open）：照斷線的退避節奏重連（250、500、1000、2000 ms），沒連上不送任何訊息，同一局最多 5 次 | `connection.test.ts` 的「升級之前就被拒」（#209 審查建議；改成「沒連上過就立刻重連」時只有這條紅） |

部署前提：正式與預備環境的 `MR_TRUSTED_PROXIES` 一定要是 edge-caddy 的位址，否則全站訪客都算成同一個來源，同時只進得來 16 條連線。部署包的範本檢查 `deploy/bundle/lint.sh` 已經擋（驗收 E4）。
Helm 圖表（`deploy/helm`）預設不設 `MR_TRUSTED_PROXIES`、Service 只開 ClusterIP，經 port-forward 進來的連線都是同一個來源：在叢集上用多個 bot 演練時要另外調高 `MR_CONN_*` 與 `MR_GUEST_PER_MIN`（這個分支不改圖表）。
