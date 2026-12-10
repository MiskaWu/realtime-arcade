# H 百家樂每注只結算一次：驗收條件

來源：[憲法](../../CONSTITUTION.md)第 3 條（「重複、亂序、重送下的單次結算測試」在 L1）、[game-rules §6](../../games/baccarat/docs/spec/game-rules.md#6-帳本與結算) 定理 A–D、[裁決 H-001](../decisions/2026-12-09-H-001.md) 登記的待補項 `baccarat settle-once`。改之前這些測試在帳本與牌桌兩個套件裡，`make verify-l1` 只跑 `internal/sim`，第 3 條要求的測試不在 L1。

| # | 條件 | 檢查方式 |
|---|---|---|
| O1 | 同一位玩家開兩個分頁、斷線重連、在下注中、發牌中、結果展示中與下一局重送同一則注：每一次都回「已接受（重送）」、積分不動；這局帳本上恰好兩筆押注、兩筆了結、沒有退款，託管歸零；個人結果只送一次，裡面兩注各一筆、照下注順序 | `TestSettleOnceAcrossTabsAndReconnects`。把牌桌的去重關掉，這條在第一則重送就紅（實測） |
| O2 | 帳本本身在重複、亂序、重送、併發下每注只結算一次（保證 1–6 與定理 A–C） | `TestLedgerContract` |
| O3 | 牌桌在亂下注、重送、進出下守恆、餘額不為負，每局結束託管為 0、每注恰好了結一次 | `games/baccarat/internal/table` 的 `TestLedgerInvariants` |
| O4 | `make verify-l1` 跑得到上面三支：本遊戲的 L1 明寫在 `games/baccarat/game.mk`，除了 sim 也跑 `internal/ledger` 與 `internal/table`（-race，合計約 10 秒） | `make -n l1-sim-baccarat` 列出三條指令；`make verify-l1 GAME=baccarat` |
| O5 | 規章第 3 條、「帳本不變量」「帳本保證」三列的測試欄指向真的測試；待補清單刪掉 `baccarat settle-once`，conformance 照樣通過 | `bash scripts/check-game-conformance.sh` |

CI 的數學報告（第 3 條的另一半）不在這次範圍，仍登記在待補清單的 `baccarat math-report`。
