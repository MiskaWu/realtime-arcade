# H 百家樂記憶體帳本的上界：驗收條件

來源：#77 的資安審查（已知限制第一項：記憶體帳本不清舊交易，有人刻意灌時約 15～35 分鐘能撐爆 128 MB 的容器）；老虎機同一類問題被列為必須修，百家樂照同樣標準處理。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §6「記憶體替身只留最近的帳」與 [table.md](../../games/baccarat/docs/spec/table.md) §5。

| # | 條件 | 檢查方式 |
|---|---|---|
| L1 | 刻意灌（每局換 100 位新玩家坐滿、連打 250 局；最後 20 局每局三波、每波 100 位新玩家輪流進出，每人用滿 64 個注單編號，每則注塞到接近連線的讀取上限）之後，牌桌加帳本留下的堆積增量不超過 64 MiB（部署的容器 128 MB、`GOMEMLIMIT` 96 MiB） | `TestFloodStaysBounded` |
| L2 | 灌量期間每局第一波每位玩家的第一注都生效：上界不靠擋掉正常的注達成 | `TestFloodStaysBounded` |
| L3 | 帳本保留的局數、注的紀錄數、玩家數、記得的已忘局號都有上界；填到每一個上界時帳本的堆積增量不超過 40 MiB | `TestFullLedgerHeap`、`TestBetCap`、`TestEvictsLeastRecentlyActivePlayer`、`TestForgottenRoundIDsWrapAround` |
| L4 | 只忘掉託管已關閉、每一注都已了結的局；只移除沒有託管中注的玩家 | `TestKeepsRoundsUntilSettledAndClosed`、`TestNeverEvictsPlayerWithOpenBets` |
| L5 | 忘局與移除玩家之後積分仍守恆：玩家＋託管＋莊家＋移出帳本＝發出的積分；莊家損益照依種類的合計（含忘掉的局）重算對得上 | 契約測試的不變量（`TestLedgerContract`）、`TestForgetsSettledOldRounds`、`TestEvictsLeastRecentlyActivePlayer`、`TestFloodStaysBounded`、`TestLedgerInvariants` |
| L6 | 用正式上界的記憶體帳本跑完整套契約測試 | `TestLedgerContract` |
| L7 | 忘掉的局不能再扣款（託管已關閉）；帳本滿了拒絕新的扣款、沒有效果，牌桌回 `BUSY` 且不記入去重紀錄，騰出空間後下一局照常 | `TestForgetsSettledOldRounds`、`TestBetCap`、`TestFullLedgerRepliesBusy` |
| L8 | 只看不押、一直在座的玩家，帳本到了玩家數上界時也不會被移除，積分照樣在、押得了注 | `TestSeatedWatcherKeepsAccount` |
| L9 | 灌量測試在改之前會紅；每一處修正拿掉時都有測試會紅 | 改動前的程式（f4fc661）跑同一份 `flood_test.go`；逐一把修正改回去重跑；結果寫在 PR 的證據欄 |
| L10 | 牌桌的去重紀錄每局最多 `TABLE_SEATS` × `BET_IDS_PER_ROUND` 筆，不受同一局換人進出影響；到了就回 `BUSY`、不扣款、不記入，下一局照常 | `TestTableWideBetIDCap`、`TestFloodStaysBounded` |
| L11 | 去重紀錄每筆只記局號、`bet_id`、區、積分與結果，不留整則訊息：塞滿未知欄位的注不會讓紀錄變大 | `TestFloodStaysBounded`（每則注塞 900 位元組的未知欄位） |
