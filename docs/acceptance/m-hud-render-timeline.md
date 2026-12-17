# M 搶記憶體 HUD 數字跟著畫面時間：驗收條件

來源：issue #32（擊殺時 HUD 的籌碼先跳、特效後演）。協調線 2026-12-11 排給 M 線（第六項，有時間才做）。
規則寫在 [netcode §5](../../games/memory-rush/docs/spec/netcode.md)「`renderTick` 越過事件 tick 時才觸發特效與數字跳動」；這份只補數字那一半。規則數值、`internal/sim`、`internal/room`、proto、黃金重播都不變。

| # | 條件 | 檢查方式 |
|---|---|---|
| T1 | 擊殺派彩與入庫在畫面演到時才算進 HUD 與名牌的數字，和特效同一條時間線（2026-12-17 起派彩改成金幣飛到名牌時一枚一份，見 [m-fx-memory-rush](m-fx-memory-rush.md) F4） | Vitest（`games/memory-rush/web/src/state/mirror.test.ts`「畫面時刻的籌碼與庫存」） |
| T2 | 到期退還在子彈消失的時刻才加回；別人的開火扣款在他的子彈出現時才扣 | Vitest（同上） |
| T3 | 自己的開火按下當下就扣（預測，netcode §6），伺服器確認後不先加回再扣 | Vitest（同上）；L4（`fire-predict.spec.ts`：按下前後能花的籌碼少 5） |
| T4 | 畫面追上最後一個 tick 時，數字等於權威值；快照取代後從快照的值開始，不補演 | Vitest（同上，含任意事件序列的性質測試） |
| T5 | 本地預檢與押注鈕能不能按，看「能花的籌碼」（權威 − 未確認押注），不看延後的顯示值；L4 的鉤子改名 `spendableChips` 後全過、去同步 0 | `make verify-l4` |
| T6 | 場景層不得直接讀座位的 `chips`、`inventory`、`paidOut`、`wagered` | ESLint（`games/memory-rush/web/eslint.config.js`；把名牌改回讀 `seat.chips` 會被擋） |
