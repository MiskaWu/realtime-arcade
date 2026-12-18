# M 搶記憶體 L3 慢用戶端測試不看排程：驗收條件

來源：協調線分派（2026-12-18）。百家樂線在主線 f47a3cd 上量到 `TestSlowConsumerIsKickedWithoutHurtingOthers` 偶發紅（16 份同時各跑 40 次，紅 5 次），都紅在「慢用戶端應被踢，並計入…」。要求先讀程式判斷是測試的時間假設太緊，還是踢人的計數真的有漏，寫出能穩定重現的條件、先紅後綠，不用重試或拉長等待蓋過去。教訓 [L-915](../lessons/L-915.md)。規格是 [netcode.md](../../games/memory-rush/docs/spec/netcode.md) §9（寫佇列 64 則、寫入期限 2 秒）與 [game-rules.md](../../games/memory-rush/docs/spec/game-rules.md) §2（COUNTDOWN 60 tick）。

| # | 條件 | 檢查方式 |
|---|---|---|
| SC1 | 判斷寫明：踢人的兩條路（寫入逾時、佇列滿）各自都有計數，偶發紅的原因寫成能穩定重現的條件 | 教訓 L-915；PR 寫重現條件與次數 |
| SC2 | 慢用戶端在開局之後才停止接收；檢查時刻由規格的常數算（寫入期限加兩個 tick），和最晚的踢人時刻不在同一刻；不加重試、不拉長等待 | `TestSlowConsumerIsKickedWithoutHurtingOthers`（審查看程式） |
| SC3 | 先紅：同樣的檢查，停止接收的時機放回倒數開始，每次都紅 | 本機探測（`-race`），次數寫在 PR |
| SC4 | 後綠：本機 `-race`、16 份同時跑，改前重現失敗；改後連跑 1600 次不紅 | 本機壓測，次數寫在 PR |
| SC5 | 其他斷言不變：被踢的連線不以 1000 結束，重連後以快照追上並打完，其他三位的 Frame 間隔恆為 50 ms | 同一個測試 |
