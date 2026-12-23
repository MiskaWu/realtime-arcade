# H 百家樂記憶體帳本的上界：驗收條件

來源：#77 的資安審查（已知限制第一項：記憶體帳本不清舊交易，有人刻意灌時約 15～35 分鐘能撐爆 128 MB 的容器）；老虎機同一類問題被列為必須修，百家樂照同樣標準處理。#81 的資安審查又要求：上界不能被拿來擋正常玩家（全桌額度被灌滿、在座玩家在局中被移出帳本、重連就重新給滿送出額度）。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §6「記憶體替身只留最近的帳」與 [table.md](../../games/baccarat/docs/spec/table.md) §5、§8。

| # | 條件 | 檢查方式 |
|---|---|---|
| L1 | 刻意灌（每局換 100 位新玩家坐滿、連打 250 局；最後 20 局每局三波、每波 100 位新玩家輪流進出，每人用滿 64 個注單編號，每則注塞到接近連線的讀取上限）之後，牌桌加帳本留下的堆積增量不超過 40 MiB（部署的容器 128 MB、`GOMEMLIMIT` 96 MiB） | `TestFloodStaysBounded` |
| L2 | 上界不靠擋掉正常的注達成：灌量期間只押一注的局，每位玩家都押得進去；從頭坐到尾、每局等別人灌完才押的玩家，每局都押得進去 | `TestFloodStaysBounded` |
| L3 | 帳本保留的局數、注的紀錄數、玩家數、記得的已忘局號都有上界；填到每一個上界時帳本的堆積增量不超過 40 MiB；注的紀錄上限裝得下保留範圍內每局都被灌滿 | `TestFullLedgerHeap`、`TestBetCap`、`TestEvictionOrder`、`TestForgottenRoundIDsWrapAround`、`TestLedgerBetCapCoversRetention` |
| L4 | 只忘掉託管已關閉、每一注都已了結的局；只移除不在座、沒有託管中注的玩家 | `TestKeepsRoundsUntilSettledAndClosed`、`TestNeverEvictsPlayerWithOpenBets`、`TestNeverEvictsSeatedPlayer` |
| L5 | 忘局與移除玩家之後積分仍守恆：玩家＋託管＋莊家＋移出帳本＝發出的積分；莊家損益照依種類的合計（含忘掉的局）重算對得上 | 契約測試的不變量（`TestLedgerContract`）、`TestForgetsSettledOldRounds`、`TestEvictionOrder`、`TestFloodStaysBounded`、`TestLedgerInvariants` |
| L6 | 用正式上界的記憶體帳本跑完整套契約測試（含入座、離座） | `TestLedgerContract` |
| L7 | 忘掉的局不能再扣款（託管已關閉）；帳本滿了拒絕新的扣款、沒有效果，牌桌回 `BUSY` 且不記入去重紀錄、不寫錯誤日誌，騰出空間後下一局照常 | `TestForgetsSettledOldRounds`、`TestBetCap`、`TestFullLedgerRepliesBusy` |
| L8 | 在座的玩家不會被移出帳本，包括只看不押的、以及同一局內有大量新身分進出時：積分照樣在、沒有被重新發一次、押得了注 | `TestSeatedWatcherKeepsAccount`、`TestSeatedPlayerKeepsAccountMidRound`、`TestNeverEvictsSeatedPlayer` |
| L9 | 灌量測試在改之前會紅；每一處修正拿掉時都有測試會紅 | 改動前的程式（f4fc661）跑同一份 `flood_test.go`；逐一把修正改回去重跑；結果寫在 PR 的證據欄 |
| L10 | 牌桌的去重紀錄每局最多 `TABLE_SEATS` × `BET_IDS_PER_ROUND` 筆，不受同一局換人進出影響；開局就在座的玩家不會被全桌額度擋下，擋下的只有之後才入座的人（回 `BUSY`、不扣款、不記入），他下一局照常；開局在座的玩家離開時只留用掉的筆數，同一局再回來就算之後才入座的人 | `TestRotationCannotStarveSeatedPlayers`、`TestLeavingKeepsOnlyUsedIDs`、`TestFloodStaysBounded` |
| L11 | 去重紀錄每筆只記局號、`bet_id`、區、積分與結果，不留整則訊息：塞滿未知欄位的注不會讓紀錄變大 | `TestFloodStaysBounded`（每則注塞 900 位元組的未知欄位） |
| L12 | 送出額度以玩家計、放在牌桌層：送太快被關線後馬上重連，額度不會重新給滿；額度表的大小有上界 | `TestReconnectKeepsRateLimit`、`TestRateBookPerPlayerAndBounded` |
| L13 | 帳本要移除玩家時，先挑餘額仍是初始積分的（回來再發一份，沒有損失），沒有才挑餘額比初始少的（回來拿到的比走時多）；同一類裡挑最久沒動的 | `TestEvictionOrder` |
| L14 | 入座與離座和帳本同步：每一種離開牌桌的路（斷線或關閉、送出佇列滿被踢）都會讓帳本知道他離座，之後他可以被移除；被同一位玩家的新連線取代不算離座 | `TestSlowConsumerLeavesTable`、`TestFloodStaysBounded`（兩萬九千位玩家進出，帳本上限兩萬位） |
| L15 | 帳本保留的局數比牌桌的去重範圍長：牌桌忘了之後，同一個注單編號帶目前局號重用，隔 11、12 局仍回 `BET_ID_CONFLICT`、不扣款 | `TestLedgerCatchesReuseBeyondTableDedupe`（帳本只留 11 局或 5 局時會紅） |
| L16 | 帳本收到的扣款都屬於正在收注的那一局：帶舊局號重送、新編號帶舊局號、截止之後才送的注都到不了帳本 | `TestLedgerOnlySeesOpenRound`（包一層帳本，逐筆檢查局號） |
| L17 | 移除玩家、提早忘局、因為滿了而拒絕扣款或新帳戶的次數有指標 | `TestLedgerMetrics`、`TestEvictionOrder`、`TestNeverEvictsSeatedPlayer`、`TestBetCap`、`TestForgetsSettledOldRounds` |
| L18 | 排空關機時，連線先依序送完已排入的訊息（最後一局的結果）才以 1001 關線；其他原因的關線照舊丟掉。CI 的 L3 不再因此不穩（lessons L-801） | `TestShutdownCloseSendsQueuedFirst`（連做 20 次）、`TestShutdownFinishesTheRound`（修好後連跑 40 次全過） |
| L19 | 餘額比初始積分多的玩家（贏來的或 GM 補發的）不會被移出帳本：贏過、離開了牌桌的玩家，在帳本玩家數頂在上界、一直有新玩家押注進出時，回來時餘額照樣在、沒有重新發一份；只剩這種玩家時新玩家拿不到帳戶、沒有任何效果。兩條測試在改之前都會紅（#114 的 P-11） | `TestNeverEvictsPlayerAheadOfGrant`、`TestWinnerKeepsAccountAfterLeaving`、`TestAdjustSurvivesEviction` |
