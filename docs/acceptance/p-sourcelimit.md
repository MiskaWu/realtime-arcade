# P 每來源上限模組（platform/sourcelimit）：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 上正式前資安必修的 P-01（高：一個來源就能坐滿百家樂整桌；未完成握手的連線沒有上限）、P-02（中：IPv6 的登入限流以單一位址為鍵）、P-03（中：以來源為鍵的表沒有上界）。
出處是 #77、#79、#80、#81 的已知限制。本模組只提供機制；三款遊戲各自接上（數值寫進各自的規格）是各遊戲線的 PR，照 [README「怎麼接」](../../platform/sourcelimit/README.md#怎麼接)做。
S12、S13 是 #127 資安快審兩輪加的：全站共用的上限不能讓一個人換著自己整段的 IPv6 位址占滿，也不能用沒驗過 token 的連線占滿（[L-102](../lessons/L-102.md)）。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 取鍵：IPv4 用單一位址；IPv6 用 /64 前綴；IPv4 映射的 IPv6 位址與 NAT64 公定前綴（`64:ff9b::/96`）裡的位址當成裡面的 IPv4；區域（`%eth0`）不影響結果；不合法的位址全部歸成同一個來源。含邊界（/64 的第一個與最後一個位址、相鄰的 /64、全零、全一、IPv4 相容、NAT64 公定前綴外差一個位元、NAT64 自訂前綴這三種不算 IPv4） | `TestKey`、`TestKeySameAndDifferent` |
| S2 | 每來源同時連線上限：同一來源開到上限加一，多出的那條回 `ErrPerSource`（`errors.Is`），別的來源照常；同一個 /64 的不同位址、IPv4 與它映射的 IPv6 算同一個來源；釋放後名額回來；釋放可以重複呼叫、只算一次 | `TestPerSourceLimit`、`TestSameSourceSharesLimit`、`TestReleaseIsIdempotent`、`TestConnsModel` |
| S3 | 未完成握手的連線上限（全站合計）：滿了不拒絕新的，擠掉未完成握手最多的區塊裡最舊的那條（一樣多時擠最舊的）；被擠掉的 `Established` 回 `ErrEvicted`，釋放之前仍占著來源的名額；握手完成或連線結束時歸還，各只算一次；連線結束前沒呼叫握手完成也會歸還 | `TestPendingEvictsOldest`、`TestGlobalEvictsFromBiggestBlock`、`TestEvictedStillCountsUntilRelease`、`TestEstablishedAfterReleaseIsNoop`、`TestConnsModel` |
| S4 | 表有上界：完成握手的來源數到上限時拒絕新來源（`ErrSources`）並計數，已在表裡的來源照常；連線總數到 `Pending + MaxSources × PerSource` 時拒絕新連線（`ErrConns`）；連線全部釋放的來源從表中移除，區塊裡沒有連線時區塊也移除。灌 10 萬個不同來源（各在不同的區塊、都不送 Hello、被擠掉的不釋放），表停在連線總數的上界、堆積增量不超過預算 | `TestSourcesLimit`、`TestConnsCapWhenEvictedNotReleased`、`TestReleasedSourceIsRemoved`、`TestConnsTableStaysBounded` |
| S5 | 登入限流以同一個鍵計（解 P-02）；限流表有筆數上限（解 P-03 的另一半）：滿了先擠掉已經補滿的來源（等於沒有紀錄，不改變任何結果），抽樣裡都沒有補滿的才擠掉最久沒動的一筆並計數；灌 10 萬個不同來源，筆數不超過上限、堆積增量不超過預算；表夠大、時鐘不倒退時和沒有上界的參考實作逐次結果相同；時鐘倒退不會多給或少給 | `TestRateBurstThenRefill`、`TestRateKeysBySource`、`TestRateClockBackwards`、`TestRateEvictsIdleFirst`、`TestRateMatchesReference`、`TestRateTableStaysBounded` |
| S6 | 並行安全：多個 goroutine 同時取得、握手完成、釋放、互相擠掉（含同一張票同時握手完成與釋放、重複釋放），任何時刻都不超過上限，結束後全部歸零；`go test -race` 通過 | `TestConnsConcurrent`、`TestTicketRace`、`TestRateConcurrent` |
| S7 | 性質測試用固定種子清單加一個隨機種子，失敗時印出種子 | `TestConnsModel`、`TestRateMatchesReference`、`TestConnsConcurrent` |
| S8 | 數值不寫死在模組裡：全部由使用者傳入，不合理的值（零、負數、區塊的上限大於全站的）回 `ErrConfig`；README 寫建議值與理由 | `TestNewConnsRejectsBadConfig`、`TestNewRateRejectsBadConfig`；README「建議值」 |
| S9 | 接在 HTTP 掛載處：升級之前就擋（每來源或同一區塊超量回 429、全站的來源數或連線總數滿了回 503，不呼叫後面的處理者）；放行時票放在請求的 context，處理者結束（含 panic）一定釋放；被擠掉、或握手完成時來源數已滿被拒時，關掉 WebSocket 函式庫接管走的連線（處理者沒看回傳值也一樣），還沒接管的話之後接管失敗；用三款同一個 WebSocket 函式庫走真的連線驗證 | `TestMiddleware`、`TestMiddlewareRejects`、`TestMiddlewareReleasesOnPanic`、`TestMiddlewareClosesEvicted`、`TestMiddlewareClosesRejected`、`TestMiddlewareEvictedBeforeHijack`、`TestMiddlewareWebSocket` |
| S10 | README 有「怎麼接」：三款各在哪個檔、哪一步呼叫，讀程式找到的具體位置；百家樂「同一來源在同一桌最多幾個座位」註明由百家樂線做，票帶著來源給它用 | 審查；`TestTicketSource` |
| S11 | 改壞就會紅：拿掉任何一個上限、擠最新的而不是最舊的、全站滿了擠全站最舊的而不是最多的區塊、未完成握手滿了照舊拒絕、未完成握手算進來源數、握手完成時不檢查來源數或被拒時不關線、被擠掉之後還能完成握手或不算來源名額、中介層不關被擠掉的連線、釋放不刪空的來源或區塊、重複釋放算兩次、區塊用錯前綴長度、NAT64 不拆、限流表不設上限，各有測試會紅 | 逐一改壞重跑，結果寫在 PR 的證據欄 |
| S12 | 區塊分額：區塊（IPv4 /24、IPv6 /48）裡完成握手的來源數到上限時拒絕這個區塊的新來源（`ErrBlockSources`），區塊裡已有的來源與別的區塊照常；區塊的未完成握手滿了只擠這個區塊最舊的那條；一次最多擠一條。用 README 的建議值：一個 /48 開滿不送 Hello 的連線、或每個 /64 各掛一條完成握手的連線之後，別的區塊與 IPv4 的人仍然連得上、握手不會被擠掉；占滿全站的來源數要 `MaxSources / BlockSources` 個區塊 | `TestBlockSourcesLimit`、`TestBlockPendingEvictsWithinBlock`、`TestBlockThenGlobalEviction`、`TestErrorPrecedence`、`TestOneBlockCannotLockOutOthers` |
| S13 | 來源數只算完成握手的連線：還沒完成握手的連線不占區塊與全站的來源數，握手完成時才算，那時已滿就拒絕那一條（`Established` 回 `ErrBlockSources`／`ErrSources`）並關線，已完成握手的不受影響；已滿時 `Acquire` 先拒絕。用 README 兩組建議值照審查的灌法（很多 /48、每個 /64 一條不送 Hello 的連線，不需要 token）：IPv4 與別的 /48 仍然拿得到名額並完成握手，正在握手的那條不會被擠掉 | `TestSourcesCheckedAtEstablish`、`TestBlockSourcesLimit`、`TestOneBlockCannotLockOutOthers`、`TestMiddlewareClosesRejected`、`TestConnsModel` |
| S14 | 只計失敗的用法用「先扣、成功才退」：`Refund` 退回剛扣的一個，先照時間補再加一、不超過 `Burst`，沒有紀錄的來源不建紀錄、不改計數，同一個 /64 共用；先 `Allow` 再比對、成功才 `Refund` 時，同時送來 50 個會失敗的請求只有 `Burst` 個走到比對，成功的連續多少次都放行；`Rate` 只有 `Allow`、`Refund`、`Stats`，不提供只看不扣的查詢（L-104）。退回不設上限、對沒有紀錄的來源建紀錄、加回只看不扣的方法，各自會讓測試紅 | `TestRateRefund`、`TestRateConsumeFirstHoldsUnderConcurrency`、`TestRateOffersNoPeek`、`TestRateMatchesReference` |
