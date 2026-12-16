# C 老虎機：換連線時舊連線手上那一局的先後（#284）：驗收條件

來源：issue #284；[RULES.md](../../games/slots/RULES.md)「同一玩家、同一款式同時只有一條連線」那一格的後半（`待建`）；
[game-rules §7](../../games/slots/docs/spec/game-rules.md)「換連線的順序」。[c-slots-rules-fill.md](c-slots-rules-fill.md) 把這一格另排到這裡。
寫於 2026-12-16 17:23（台北），L3 重現之後、改連線處理的同時；條件照 issue 開工前寫的三步（先重現、再決定改不改、沒重現就只補測試）。

規格要的順序：新的 Hello 通過驗證後，伺服器先丟掉舊連線還沒開始處理的請求，等已經開始的原子操作做完，新連線的 Welcome 才讀狀態；
所以 Welcome 之後，舊連線的請求不會再結算任何一局、也不會再換種子。

| # | 條件 | 檢查方式 |
|---|---|---|
| R1 | 舊連線那一局已經進了結算（測試替身停住它）時，同一位玩家開新連線：新連線在那一局結算途中不讀狀態；Welcome 帶回那一局（未確認）與局後的餘額。改之前會紅 | L3 `TestReplacedWelcomeWaitsForStartedSpin`（`games/slots/internal/app/replace_integration_test.go`） |
| R2 | 排在進行中那一局後面、還沒開始處理的請求（同一局的確認）丟掉：關機等每條連線的處理都結束之後，帳戶狀態（餘額、未確認的局、已啟用的承諾）和新連線的 Welcome 相同 | 同上，最後一段 |
| R3 | 新連線的 Welcome 送出之後，舊連線才送來的下注與換種子都不生效：之後帳戶狀態和 Welcome 相同 | L3 `TestReplacedDropsLaterRequests`（下注、換種子各一個子測試） |
| R4 | 有收集條的款式（第五款）：同 R1，Welcome 的收集條是那一局的局後、那一局的局前等於舊連線 Welcome 的收集條；重複到那一局有花蜜為止 | L3 `TestHiveWelcomeAfterOldSpinSettles`（改寫原本把「Welcome 先送、那一局後寫」當成預期的那支，L-1605） |
| R5 | 原本的行為不變：舊連線以 `SESSION_REPLACED` 關閉、新分頁看得到舊分頁已結算的局；確認等伺服器處理完才回來的測試輔助照舊成立 | L3 `TestSessionReplaced`、`TestAckWaitsForServer` 照常通過 |
| R6 | 規章那一格的後半指到 R1–R4 的測試，不再是 `待建` | `games/slots/RULES.md` |
