# C 老虎機的 GM 監聽：走 svclink、照共用樣例、有上限：驗收條件

來源：協調線轉來的工作「讓老虎機接上 GM 監聽」（2026-12-15；擁有者要的「後台先做成真的」）；照百家樂的做法（[h-gm-gamelink](h-gm-gamelink.md)，#250）；[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 2、5、6、7、8；GM 那一側的條件在 [g-gm-gamelink.md](g-gm-gamelink.md)。
規格是 [game-rules.md](../../games/slots/docs/spec/game-rules.md) §6「GM 調整」與 §18「GM 監聽」；[RULES.md](../../games/slots/RULES.md) 第 12 條與「GM 調整」「GM 監聽」兩列。

老虎機和百家樂不同的地方：餘額是每（玩家、款式）一份，所以款式放在路徑裡（`/gm/v1/titles/{title}/adjust`、`/balance`；GM 線的約定，見共用筆記「給老虎機線：GM 監聽」：每一款在 GM 是一個遊戲項目），本文和百家樂一字不差，玩家欄就是玩家編號。不認得的款式回 400 `invalid`（不是 404）。GM 鍵是整款遊戲一份，不分款式：同一個鍵送到另一款是衝突。
共用的處理（上限、本文解碼）照抄百家樂的 gmapi，不 import 百家樂（憲法第 13 條）；搬進 `platform/` 是另一條線的事（L-905）。

| # | 條件 | 檢查方式 |
|---|---|---|
| G1 | 共用樣例 `platform/gm/testdata/gamelink_examples.json` 照順序送進真的處理程式，每一筆的狀態碼與本文都和樣例相同；樣例的八種結果都有；樣例多了這邊不認得的欄位就紅。樣例的路徑送出前換成第一款的路徑，本文逐字照送；另加不認得的款式（調整與查餘額）回 400 `invalid` | `TestExamplesMatchHandler`（gmapi） |
| G2 | 上限：單筆的絕對值、過去一小時生效的絕對值合計；剛好等於上限放行、過了一小時的不再算。判斷順序是沒有帳戶、超過上限、餘額不足、超過餘額上限；超過上限是這個鍵的確定結果（上限放寬重送也不生效、換內容是衝突），被拒的與重送的不算進合計；同時送很多筆也不會突破：同時 50 筆單筆上限的調整，生效的合計剛好是每小時上限；分在兩款也一樣（上限每個行程一份，不分款式） | `TestCapsWindow`、`TestConcurrentCapThroughHandler`（gmapi）；`TestAdjustOrderAndFinality`、`TestAdjustConcurrentAcrossTitles`（settle） |
| G3 | 上限的設定：預設單筆 100,000、每小時 1,000,000；天花板單筆 1,000,000、每小時 10,000,000；超過天花板、不是正整數、單筆大於每小時，伺服器不啟動 | `TestCapsConfig`（gmapi）；`TestGMConfig`（config） |
| G4 | 監聽走 svclink 的控制範圍：綁在 edge 網段裡自己的位址；GM 的服務憑證查得到餘額、先問位子再帶冪等鍵寫入；沒帶預期位子的寫入在處理程式之前回 428；營運後台的憑證連不上；公開埠打 GM 路徑是 404；關機之後連不上；憑據讀不到、不是本款的、找不到 edge 位址、上限不合規定時啟動失敗（同統計監聽）。公開埠上 `/gm`、`/gm/`、`/gm/v1/titles/<款式>/adjust` 不論有沒有結尾斜線都是 404、不退回首頁，`/gmail` 照樣是前端路由 | `TestServeOpensGMLink`、`TestGMLinkFailsFast`（app，真的監聽與測試 CA）；`TestRoutes`（api） |
| G5 | 有 `MR_GM_PORT`、而且 `MR_STAGE=next` 才開；`MR_STAGE=prod` 或沒設，給了也不開（其他 GM 與連線設定缺或錯都照常啟動），啟動時記警告寫明原因；`MR_STAGE` 不認得的值不啟動；要配 edge 網段、專案、位子；埠不和公開埠、統計埠相同（比埠號） | `TestGMConfig`（config）；`TestNoGMLinkInProd`（app） |
| G6 | GM 監聽和轉輪用同一本帳：玩家進了某一款之後 GM 補發，回應是補完的餘額，玩家重連的 Welcome 也是，下一局的結算前餘額也是；另一款的餘額不動；上限照設定 | `TestGMAdjustReachesPlay`（L3） |
| G7 | 格式：冪等鍵在標頭、要合 GM 的編號格式；本文只有 player、amount、note，多帶 `key`、少欄位、大小寫不同、重複、多餘資料、非整數、過大都是 400 且不交給帳本；路徑裡的款式與玩家欄不合 GM 的編號格式是 400；款式不存在是 400 `invalid`（不留紀錄、不拿新鍵的名額，同一個鍵之後送到存在的款式照常生效）；每種帳本結果對一個狀態碼與代碼，回應不帶玩家、附註或錯誤字串 | `TestMalformed`、`TestAdjustResponses`（gmapi）；`TestAdjustUnknownTitle`（settle） |
| G8 | 帳本的 GM 調整保證：同鍵只生效一次、重送回同一個結果（含調整後的餘額）；同一個鍵換一款或換內容是衝突；沒有帳戶不開戶；餘額不足、餘額上限、沒有帳戶、超過上限都是確定結果；不合規定（含只有空白的附註）不留紀錄；玩家被移出儲存再進來不會重複生效；鍵有上界（10,000），滿了回不明、不留紀錄；一小時內記下的新鍵最多 1,000 把（生效的與被拒的都算、重送不算），到了回不明、不留紀錄，同一個鍵稍後再送照常判斷；定理 1 的加總含 GM 調整；GM 調整不進營運統計 | `TestAdjustOrderAndFinality`、`TestAdjustInvalidLeavesNoRecord`、`TestAdjustSurvivesEviction`、`TestAdjustKeysBounded`、`TestAdjustKeyBudget`、`TestLedgerConservation`（隨機序列加入 GM 調整）（settle）；`TestCapsKeyWindow`（gmapi）；`TestJournalSkipsAdjustments`（opsstats） |
| G9 | 餘額上限 10^12 和前端能精確表示的 2^53−1 之間留得夠：每一款以已提交數學報告的最大贏分、最大線注、每條連線每秒 10 則訊息算，從上限贏到 2^53−1 至少要十年；新款的最大贏分大到不夠時這條紅 | `TestAdjustCapLeavesRoomForWins`（app） |
| G10 | 規格與規章同步：game-rules §6 的帳戶、分錄、GM 調整、定理 1、2；§16 的限制值；§18 GM 監聽（含停機順序）；RULES.md 第 12 條與 GM 兩列 | 審查者比對；`make check-doc-tests`（規章指到的測試名稱都存在） |
| G11 | GM 那一側真的轉接器（`platform/gm/gamelink`，路徑根 `/gm/v1/titles/<款式>`）經真的 svclink 打真的老虎機 GM 監聽：一筆正常調整生效、GM 查得到補完的餘額、另一款不動；同一個鍵送到另一款是交易鍵衝突、帳不變；這個行程沒載入的款式，調整與查餘額都是內容不合規定（確定的拒絕，不是結果不明），被拒的鍵之後送到載入的款式照常生效。測試要在兩條約定任一條被改壞時紅（未載入的款式改回沒有帳戶、鍵改成分款式，各試過一次） | `TestGamelinkReachesSlots`（gmapi） |
