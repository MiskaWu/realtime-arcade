# H 百家樂前端的規則數值對照：驗收條件

來源：#79「規則數值在前端另有一份、沒有對照測試（違反單一來源）」。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §2、§4，[table.md](../../games/baccarat/docs/spec/table.md) §3、§9，[protocol.md](../../games/baccarat/docs/spec/protocol.md) §2；Go 端的程式版是 `games/baccarat/internal/sim/rules/rules.go` 與 `games/baccarat/internal/table/core.go`。做法照搶記憶體的前例：前端留一份常數，測試讀 Go 原始碼逐項比對。

| # | 條件 | 檢查方式 |
|---|---|---|
| R1 | 前端的押注單位、各區上限、派彩表（三區 × 三種結果）、牌面換算（每副張數、每花色張數、有點數的最大牌面、點數取模）逐項等於 `rules.go` | `games/baccarat/web/src/shared/rules.test.ts`「前端規則常數 = Go 原始碼」 |
| R2 | 前端的協定版本、下注秒數、路單長度等於 `table/core.go` 的 `ProtocolVersion`、`BetWindow`、`historyLen` | 同上 |
| R3 | 任一邊改了數值、或 Go 原始碼的寫法變到讀不出來，測試都會失敗，不會默默通過 | 同上；改壞實驗（前端與 Go 各改一個值、Go 改名）記在 commit 訊息 |
| R4 | 押注區上的賠率文字由派彩表算出，不再手寫；籌碼面額都是押注單位的正整數倍、不超過最小的區上限；快截止提示比下注時間短 | 同檔「賠率文字由派彩表算出」「畫面數值和規則相容」 |
