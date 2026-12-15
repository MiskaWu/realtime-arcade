# C 老虎機演練登入的失敗上限在同時送來的請求下也成立：驗收條件

來源：搶記憶體演練登入的資安快審（L-908）轉來同一個縫：老虎機的演練登入先看額度、錯了才扣，同一個來源同時送 50 個錯的演練憑證，50 個都拿去比對（上限每分鐘 10 次）。修法照搶記憶體：先扣一次再比對，憑證對了才退回。

規格：[game-rules §17](../../games/slots/docs/spec/game-rules.md)「演練登入」、§16 的限制值；[RULES.md](../../games/slots/RULES.md)「營運統計」的演練身分列。

| # | 條件 | 檢查方式 |
|---|---|---|
| L1 | 同一個來源同時送 50 個錯的演練憑證，真正拿去比對的不超過每分鐘 10 次（改之前是 50 次）；同一個來源連續 20 次正確的演練登入都成功（對了退回，不扣次） | `TestDrillLoginLimitHoldsUnderConcurrency`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| L2 | 一個接一個送的行為不變：10 次失敗後連正確的憑證也 404、回應和不存在的路徑相同、別的來源不受影響、成功不計入失敗 | `TestDrillLogin` |
| L3 | 「只看不扣」的函式刪掉，限流器只剩一次取鎖完成的檢查加扣次與退回（老虎機接上每來源上限之後用 `platform/sourcelimit` 的 `Rate`：只有 `Allow`、`Refund`、`Stats`） | `TestRateOffersNoPeek`（`platform/sourcelimit`） |
| L4 | 規格與規章寫明先扣再比對 | game-rules §17；RULES.md 演練身分列指向 L1 的測試 |
