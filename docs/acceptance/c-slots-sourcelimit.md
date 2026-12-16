# C 老虎機接上每來源上限（platform/sourcelimit）：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（高：WebSocket 沒有每來源的連線上限；未完成握手的連線沒有上限）、P-02（中：IPv6 的登入限流以單一位址為鍵，換位址就繞過）、P-03 的限流表那一半（表沒有筆數上限）。
老虎機的演練登入失敗次數也是同一個權杖桶，一起換掉。做法照 [platform/sourcelimit README「怎麼接」](../../platform/sourcelimit/README.md#怎麼接)；數值用 README 建議值「百家樂、老虎機」那一欄。
前提：#199（老虎機演練登入先扣再比對，[c-slots-drill-limit](c-slots-drill-limit.md)、L-504）與 `platform/sourcelimit` 的 `Rate.Refund`（[p-sourcelimit](p-sourcelimit.md) S14、L-104）先合併。

| # | 條件 | 檢查方式 |
|---|---|---|
| CS1 | 數值寫進規格：game-rules §16 寫五列連線上限與訪客登入一列（設定名稱、來源與區塊的定義、滿了怎麼處理），演練登入失敗那一列改成以來源為鍵並寫表的上限；§7 寫明超量在升級之前回 429／503、未完成握手被擠掉時直接斷線、Hello 驗過憑證與款式才算完成握手，用戶端照連不上退避重連；規章 RULES.md 有一列指向測試、平台模組表有一列 | `scripts/check-doc-tests.sh`；人工看 diff |
| CS2 | 設定：五個上限讀 `MR_CONN_*` 環境變數，預設是規格的正式值（16、1,024、128、128、16；2026-12-15 每來源由 4 調成 16，來源數同步降到 1/4）；零、負數、非數字、區塊的大於全站的都讓啟動失敗；生效的值印在啟動日誌的設定裡；預設的最壞連線總數 `Pending + MaxSources × PerSource` 不超過 3,072，區塊的兩個值是全站的 1/8 | `TestConnLimits`、`TestConnLimitsKeepMemoryBound` |
| CS3 | 取來源照驗收 E4：連線的對端；對端是受信任的代理時才採用它的 `X-Real-IP`；直連的人自己帶的 `X-Real-IP` 不算；IPv6 取 /64 | `TestWSGoesThroughSourceLimit`、`TestGuestLimitKeyedByRealIPOnlyFromTrustedProxy` |
| CS4 | 訪客登入與演練登入的失敗次數換成平台模組：同一個 /64 的不同 IPv6 位址共用一份額度，不同的 /64 各自一份；演練登入失敗到上限之後，同一個 /64 換位址帶正確的憑證也是 404；演練登入照 #199 每個請求先 `Allow` 扣、憑證對了才 `Refund`，同時送來的錯憑證拿去比對的次數也不超過上限；兩張表各最多 10,000 個來源；舊的權杖桶刪掉，不留兩份 | `TestGuestLimitIPv6Keyed64`、`TestDrillFailsIPv6Keyed64`、`TestDrillLogin`、`TestDrillLoginLimitHoldsUnderConcurrency`；`git grep -n newLimiter games/slots` 沒有結果 |
| CS5 | 同一來源超過上限的連線在升級之前就被拒（429），處理者不會被呼叫；別的來源照常進 | `TestWSPerSourceRejectedBeforeUpgrade`；L3 `TestSourceLimitWithLiveConnections` |
| CS6 | 用真連線、在連線還活著時量（經受信任的代理帶 `X-Real-IP`）：同一來源兩條進場後第三條在升級之前被拒，別的來源照常進場；同一區塊的未完成握手超過上限時，最舊的那條被直接關掉，不是等到握手逾時；進場後不再算未完成握手；全部斷線之後計數全部歸零 | L3 `TestSourceLimitWithLiveConnections` |
| CS7 | 連線在驗完 Hello 的憑證與款式之後回報握手完成；回報失敗（這條在驗憑證的同時被擠掉，或完成握手的來源數已滿）就不進場、不頂掉同（玩家、款式）的舊連線 | L3 `TestSourceLimitWithLiveConnections`（拿掉回報時來源數是 0、未完成握手 3 條，測試會紅） |
| CS8 | 老虎機沒有指標端點：拒絕、擠掉、登入被擋（含演練登入到了上限被擋的請求）與表滿擠掉的累計次數變多時，每分鐘至多印一行警告、帶上全部計數，沒變就不印；設定不合理時伺服器不啟動 | `TestSourceLimitsReport`、`TestSourceLimitsRejectBadConfig` |
| CS9 | 測試與演練調高上限：L3 與演練的用戶端都從同一個位址連，設定放寬到不會擋 | L3 全套綠（`internal/app`、`internal/botclient`、`internal/gameday` 的設定） |
| CS10 | 改壞就會紅：拿掉 `/v1/ws` 的掛載，單元與 L3 都會紅（不會卡住）；拿掉握手完成的回報，L3 會紅；拿掉演練登入的「到了上限就擋」，單元會紅；拿掉演練登入的 `Refund`、或改回先看後扣，`TestDrillLoginLimitHoldsUnderConcurrency` 會紅 | PR 證據欄的改壞實驗 |

部署前提：正式與預備環境的 `MR_TRUSTED_PROXIES` 一定要是 edge-caddy 的位址，否則全站訪客都算成同一個來源，同時只進得來 16 條連線。部署包的範本檢查 `deploy/bundle/lint.sh` 已經擋（驗收 E4）；沒設時伺服器啟動也會印警告。
Helm 圖表（`deploy/helm`）預設不設 `MR_TRUSTED_PROXIES`、Service 只開 ClusterIP，經 port-forward 進來的連線都是同一個來源：在叢集上用多個 bot 演練時要另外調高 `MR_CONN_*` 與 `MR_GUEST_PER_MIN`（這個分支不改圖表）。
