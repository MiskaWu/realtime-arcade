# H 百家樂的連線與協定：驗收條件

來源：#79「上線後應盡快修」的「連線與協定」三項（握手逾時用了憑證無效的關線碼、離線那局的結果在下一局結果展示時重連會消失、協定規格沒交），以及 #81 資安複審記下的「排空關機時程序可能在各連線送完前就結束」。規格是 [protocol.md](../../games/baccarat/docs/spec/protocol.md)（本次新增）與 [table.md](../../games/baccarat/docs/spec/table.md) §9、§10。

| # | 條件 | 檢查方式 |
|---|---|---|
| C1 | 連上之後 3 秒內沒送出 Hello：伺服器以 4002（握手逾時）關線，不是 4001；用戶端收到 4002 保留憑證、照退避重連，重連後是同一位玩家、同一份積分 | `TestHelloTimeoutKeepsIdentity`（L3）、`TestCloseTableMatchesProtocolDoc`、session 測試「4002（握手逾時）：保留憑證照退避重連，仍是同一位玩家」 |
| C2 | 關線的每一種原因在伺服器是一張表（原因 → 送出的錯誤碼、關線碼、要不要先送完佇列），呼叫端只說原因；用戶端收到關線碼後的動作也是一張表。兩張表都和 protocol.md 的關線碼表逐列一致，表外的關線碼在用戶端一律照退避重連、保留憑證 | `TestCloseTableMatchesProtocolDoc`、session 測試「關線碼的動作和 protocol.md §6.2 一致」 |
| C3 | 玩家在某一局有注、離線時那局結算，下一局的結果展示中才重連：快照的上一局結果是他那一局的結果，不是空的；之後的快照不再重複附上。開局、停桌時重連也一樣。在同一局的結果展示中就回來時，附的本局結果就是那一局，之後（下一局起）的快照也不再附 | `TestMissedResultInEveryPhase`（同一局結果展示中，以及下一局收注中、發牌中、結果展示中、停桌中，共五種）、`TestResultWhileOffline` |
| C4 | `protocol.md` 交出：傳輸、版本規則、連線生命週期、HTTPS API、訊息一覽與上限、錯誤碼與關線碼（每一個都寫出什麼時候出現、用戶端怎麼做）；proto 檔裡每一則訊息、每一個錯誤碼都在 protocol.md 出現 | `TestProtocolDocCoversProto` |
| C5 | 排空關機：`Shutdown` 返回時（`Serve` 在它之後才返回、程序才結束），每一條連線都已送完已排入的訊息並關線（或總期限到了）；用戶端在那一刻已經收到最後一局的結果與 1001 關線 | `TestShutdownReturnsAfterConnectionsFlushed`（L3） |
| C6 | 修 bug 的三項都處理了 lessons，測試在修正前紅過（commit 訊息附紅的輸出） | `docs/lessons/L-802.md`～`L-804.md`；commit 訊息 |
