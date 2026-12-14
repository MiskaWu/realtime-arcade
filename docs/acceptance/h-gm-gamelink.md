# H 百家樂的 GM 監聽：走 svclink、照共用樣例、有上限：驗收條件

來源：GM 線給百家樂線的需求（2026-12-11，協調線轉來）；[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 2、5、6、7、8；GM 那一側的條件在 [g-gm-gamelink.md](g-gm-gamelink.md)。
規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §6「GM 調整」與 [protocol.md](../../games/baccarat/docs/spec/protocol.md) §8「GM 監聽」。
帳本那半（GM 調整交易、淨額、契約測試、記滿回不明）沿用舊分支 `h/baccarat-gm-adjust`；GM 埠與權杖那半換成 svclink 的 GM 監聽。

| # | 條件 | 檢查方式 |
|---|---|---|
| G1 | 共用樣例 `platform/gm/testdata/gamelink_examples.json` 照順序送進真的處理程式，每一筆的狀態碼與本文都和樣例相同；樣例的八種結果都有；樣例多了這邊不認得的欄位就紅 | `TestExamplesMatchHandler`（gmapi） |
| G2 | 上限：單筆的絕對值、過去一小時生效的絕對值合計；剛好等於上限放行、過了一小時的不再算。帳本的判斷順序是沒有帳戶、超過上限、餘額不足、超過餘額上限；超過上限是這個鍵的確定結果（上限放寬重送也不生效、換內容是衝突），被拒的與重送的不算進合計 | `TestCapsWindow`（gmapi）；契約測試「GM 調整：上限是確定結果，判斷在沒有帳戶之後、餘額不足之前」 |
| G3 | 上限的設定：預設單筆 100,000、每小時 1,000,000；天花板單筆 1,000,000、每小時 10,000,000；超過天花板、不是正整數、單筆大於每小時，伺服器不啟動 | `TestCapsConfig`（gmapi）；`TestGMConfig`（config） |
| G4 | 監聽走 svclink 的控制範圍：綁在 edge 網段裡自己的位址；GM 的服務憑證查得到餘額、先問位子再帶冪等鍵寫入；沒帶預期位子的寫入在處理程式之前回 428；營運後台的憑證連不上；公開埠與管理埠打 GM 路徑是 404；關機之後連不上 | `TestServeOpensGMLink`（app，真的監聽與測試 CA） |
| G5 | 有 `MR_GM_PORT` 才開；`MR_STAGE=prod` 給了也不開（其他 GM 與連線設定缺或錯都照常啟動），啟動時記警告；`MR_STAGE` 不認得的值不啟動；要配 edge 網段、專案、位子；埠不和公開埠、管理埠、統計埠相同（比埠號） | `TestGMConfig`（config）；`TestNoGMLinkInProd`（app） |
| G6 | GM 監聽和牌桌用同一本帳：玩家入座後 GM 補發，回應是補完的餘額，玩家重連的快照也是；上限照設定 | `TestGMAdjustReachesTable`（L3） |
| G7 | 格式：冪等鍵在標頭、要合 GM 的編號格式；本文只有 player、amount、note，多帶 `key`、少欄位、大小寫不同、重複、多餘資料、非整數、過大都是 400 且不交給帳本；每種帳本結果對一個狀態碼與代碼，回應不帶玩家、附註或錯誤字串 | `TestMalformed`、`TestAdjustResponses`（gmapi） |
| G8 | 帳本的 GM 調整保證（沿用）：同鍵只生效一次、餘額不足、餘額上限、沒有帳戶都是確定結果；不合規定（含只有空白的附註）不留紀錄；被移出帳本再進來不會重複生效；鍵有上界、滿了回不明；守恆式含 GM 調整的淨額 | 契約測試的 GM 調整各項與任意順序；`TestAdjustSurvivesEviction`、`TestAdjustKeysBounded`、`TestConservationWithEvictionAndAdjust`、`TestAdjustCapLeavesRoomForWins` |
| G9 | 規格與規章同步：game-rules §6 的帳戶、分錄、GM 調整、定理 A、B 與守恆式；protocol §8；table §10 的停機順序；RULES.md 第 12 條與 GM 兩列 | 審查者比對 |
