# P 每來源上限模組（platform/sourcelimit）：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 上正式前資安必修的 P-01（高：一個來源就能坐滿百家樂整桌；未完成握手的連線沒有上限）、P-02（中：IPv6 的登入限流以單一位址為鍵）、P-03（中：以來源為鍵的表沒有上界）。
出處是 #77、#79、#80、#81 的已知限制。本模組只提供機制；三款遊戲各自接上（數值寫進各自的規格）是各遊戲線的 PR，照 [README「怎麼接」](../../platform/sourcelimit/README.md#怎麼接)做。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 取鍵：IPv4 用單一位址；IPv6 用 /64 前綴；IPv4 映射的 IPv6 位址當成 IPv4；區域（`%eth0`）不影響結果；不合法的位址全部歸成同一個來源。含邊界（/64 的第一個與最後一個位址、相鄰的 /64、全零、全一、IPv4 相容與 NAT64 這兩種不算 IPv4） | `TestKey`、`TestKeySameAndDifferent` |
| S2 | 每來源同時連線上限：同一來源開到上限加一，多出的那條回 `ErrPerSource`（`errors.Is`），別的來源照常；同一個 /64 的不同位址、IPv4 與它映射的 IPv6 算同一個來源；釋放後名額回來；釋放可以重複呼叫、只算一次 | `TestPerSourceLimit`、`TestSameSourceSharesLimit`、`TestReleaseIsIdempotent`、`TestConnsModel` |
| S3 | 未完成握手的連線總數上限（全部來源合計）：滿了回 `ErrPending`；握手完成或連線結束時歸還，各只算一次；連線結束前沒呼叫握手完成也會歸還 | `TestPendingLimit`、`TestEstablishedAfterReleaseIsNoop`、`TestConnsModel` |
| S4 | 表有上界：有連線的來源數到上限時拒絕新來源（`ErrSources`）並計數，已在表裡的來源照常；連線全部釋放的來源從表中移除。灌 10 萬個不同來源，堆積增量不超過預算 | `TestSourcesLimit`、`TestReleasedSourceIsRemoved`、`TestConnsTableStaysBounded` |
| S5 | 登入限流以同一個鍵計（解 P-02）；限流表有筆數上限（解 P-03 的另一半）：滿了先擠掉已經補滿的來源（等於沒有紀錄，不改變任何結果），抽樣裡都沒有補滿的才擠掉最久沒動的一筆並計數；灌 10 萬個不同來源，筆數不超過上限、堆積增量不超過預算；表夠大時和沒有上界的參考實作逐次結果相同；時鐘倒退不會多給或少給 | `TestRateBurstThenRefill`、`TestRateKeysBySource`、`TestRateClockBackwards`、`TestRateEvictsIdleFirst`、`TestRateMatchesReference`、`TestRateTableStaysBounded` |
| S6 | 並行安全：多個 goroutine 同時取得、握手完成、釋放（含同一張票同時握手完成與釋放、重複釋放），任何時刻都不超過三個上限，結束後全部歸零；`go test -race` 通過 | `TestConnsConcurrent`、`TestTicketRace`、`TestRateConcurrent` |
| S7 | 性質測試用固定種子清單加一個隨機種子，失敗時印出種子 | `TestConnsModel`、`TestRateMatchesReference`、`TestConnsConcurrent` |
| S8 | 數值不寫死在模組裡：全部由使用者傳入，不合理的值（零、負數）回 `ErrConfig`；README 寫建議值與理由 | `TestNewConnsRejectsBadConfig`、`TestNewRateRejectsBadConfig`；README「建議值」 |
| S9 | 接在 HTTP 掛載處：升級之前就擋（每來源超量回 429、未完成握手或來源數滿回 503，不呼叫後面的處理者）；放行時票放在請求的 context，處理者結束（含 panic）一定釋放 | `TestMiddleware`、`TestMiddlewareRejects`、`TestMiddlewareReleasesOnPanic` |
| S10 | README 有「怎麼接」：三款各在哪個檔、哪一步呼叫，讀程式找到的具體位置；百家樂「同一來源在同一桌最多幾個座位」註明由百家樂線做，票帶著來源給它用 | 審查；`TestTicketSource` |
| S11 | 改壞就會紅：拿掉每來源上限、拿掉未完成握手上限、拿掉來源數上限、釋放不刪空的來源、重複釋放算兩次、限流表不設上限，各有測試會紅 | 逐一改壞重跑，結果寫在 PR 的證據欄 |
