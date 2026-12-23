# H 百家樂資安清單收尾：驗收條件

來源：資安清單 #114 還沒做的百家樂項目（擁有者 2026-12-24 決定收尾）。P-11 的條件併在 [h-ledger-cap](h-ledger-cap.md)（同一個帳本上界），這裡列另外兩項。P-12（全桌額度灌滿那一局的「忙碌」）等擁有者決定要不要豁免，不在這一份。規格是 [protocol.md](../../games/baccarat/docs/spec/protocol.md) §3 第 2 步、§5.3、§6.2 與 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §6。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | P-11：餘額比初始積分多的玩家不會被移出帳本，被移出的玩家回來不會比走時少（[h-ledger-cap](h-ledger-cap.md) L19） | `TestNeverEvictsPlayerAheadOfGrant`、`TestWinnerKeepsAccountAfterLeaving`（改之前都紅） |
| S2 | P-05：協定文件上限表的每一列都有對照：數字等於程式的常數或正式環境的設定預設，規格與程式改了任何一邊測試都會紅；規格新增一列而沒有對照也會紅；關線碼表寫的秒數和常數一致 | `TestLimitsMatchProtocolDoc`、`TestSourceLimitsMatchProtocolDoc`；突變：改常數（閒置 16 秒、訊息 2,048 位元組、訪客表 9,000、每來源 17 條）與改規格（寫出 3 秒、佇列 65 則、每桌 6,300 個）各紅一次 |
| S3 | P-05：上限表的座位與每桌注單編號寫出 `TABLE_SEATS`、`BET_IDS_PER_ROUND`，不只寫數字 | 協定文件 §5.3 |
| S4 | P-08：允許來源清單（`MR_ALLOWED_ORIGINS`）有會放行任何網站的樣式（`*`、`*.*`、`*:*`、`?*`、`*://*`、`https://*`）或寫錯的樣式時伺服器不啟動；正常的網域、萬用子網域、帶埠號、帶協定的照收 | `TestAllowedOrigins`；實際啟動：設成 `*` 時結束碼 1 |
| S5 | P-08：啟動日誌的設定摘要寫出允許來源清單，沒設定時寫「只允許同源」 | `TestAllowedOrigins`；實際啟動的日誌 |
