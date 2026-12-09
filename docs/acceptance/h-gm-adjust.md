# H 百家樂接上 GM 積分調整：驗收條件

來源：擁有者 12/09「先接一款」遊戲，讓 GM 後台的積分調整在畫面上看得到；GM 線挑了百家樂並寫了遊戲那一側的需求（協調線轉來）。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §6（GM 調整、守恆式）與 [protocol.md](../../games/baccarat/docs/spec/protocol.md) §8（GM 埠）。GM 埠與停機順序照部署線在本機 podman 實測後的更正（協調線 12/09 轉來）。

| # | 條件 | 檢查方式 |
|---|---|---|
| G1 | 帳本有 GM 調整交易（交易鍵 `gm/<key>`）：同一個鍵只生效一次，同內容重送回同一個結果（生效的回同一個調整後餘額），內容不同回交易鍵衝突、帳不變 | 契約測試「GM 調整：同一個鍵只生效一次」 |
| G2 | 扣回只扣玩家錢包、不得為負：扣完會小於 0 就整筆拒絕（餘額不足），這是這個鍵的確定結果，之後餘額夠了重送仍是拒絕 | 契約測試「GM 調整：餘額不足是確定結果」 |
| G3 | 補發後餘額超過上限回「超過上限」（確定結果），扣回不看上限；上限留足空間，之後再怎麼贏，餘額也到不了前端能精確表示的 2^53−1 | 契約測試「GM 調整：上限」；`TestAdjustCapLeavesRoomForWins` |
| G4 | 沒有帳戶的玩家回「沒有帳戶」（確定結果），GM 不替沒來過的玩家開戶 | 契約測試「GM 調整：沒有帳戶」 |
| G5 | 金額 0、絕對值超過 2^53−1、附註空白或超過 500 位元組或不是 UTF-8、鍵或玩家不合 GM 的編號格式：回「內容不合規定」、不留紀錄，同一個鍵之後送合法內容會生效 | 契約測試「GM 調整：不合規定的內容不留紀錄」 |
| G6 | 玩家被調整後被移出帳本、再進來拿到新的發放：同一個 GM 鍵重送回原結果，餘額不再變；GM 鍵另外存、有上界，滿了回「帳本已滿」不留紀錄 | `TestAdjustSurvivesEviction`、`TestAdjustKeysBounded` |
| G7 | 守恆式改成 Σ W + Σ E + H + 移出帳本 = 發出的積分 + GM 調整的淨額，任何 W[p] 不為負；隨機穿插下注、結算、作廢、移除玩家與 GM 調整（含重送與衝突）時每一步都成立，失敗時印種子 | 契約測試「任意順序、重複、亂序、重送」（含 GM 調整）；`TestConservationWithEvictionAndAdjust` |
| G8 | GM 埠的兩個端點 `POST /internal/gm/v1/adjust`、`GET /internal/gm/v1/balance`：`MR_GM_ADDR`、`MR_GM_TOKEN`、`MR_GM_PEER_NET` 缺一個就沒有 GM 埠、也不報錯；GM 埠上打 `/metrics`、`/debug/pprof/` 是 404；權杖缺或錯回 401（兩種回應相同）、固定時間比較；本文超過 4 KiB 回 413；欄位名大小寫不同或重複回 400、不交給帳本；回應只有代碼與數字，不帶玩家識別碼或內部字串；`MR_GM_TOKEN` 少於 32 位元組、`MR_GM_ADDR` 綁全部介面或公網位址時啟動失敗，主機名稱照收 | `TestGMRoutesOnlyWithToken`、`TestAuth`、`TestTooLarge`、`TestAdjustResponses`、`TestMalformed`（gmapi）；`TestGMPortRoutes`（app）；`TestGMPort`（config） |
| G9 | 對外的公開埠與管理埠打這兩個路徑回 404（公開埠的 `/internal/` 不落到前端） | `TestStatic`、`TestGMPortRoutes`、`TestGMPortClosesBeforeDrain`（L3，經真的監聽） |
| G13 | 收到停機訊號，GM 埠先關（新連線連不上），牌局照常排空：那局打完、玩家收到自己的結果，之後程序才結束 | `TestGMPortClosesBeforeDrain`（L3） |
| G14 | GM 埠只綁 `MR_GM_ADDR` 解析結果裡落在 `MR_GM_PEER_NET`、又是本機網卡的那一個位址：解析出兩個位址、只有一個在網段內且是本機時綁那一個；都不在網段內、在網段內卻不是本機、符合的超過一個、解析失敗、綁不上、網段格式不對或不是整段私有，都不開 GM 埠、寫警告、不讓程式結束；只給一部分變數寫警告，都沒給不寫（部署線資安審查，12/10） | `TestGMBindsOnlyLocalPeerAddr`、`TestSystemGMNet`（app，後者走真的解析與監聽：`localhost` 解析出兩個位址，只綁網段內的 127.0.0.1）；`TestGMPort`（config） |
| G10 | 端點的請求與回應和 GM 那一側讀同一份 JSON 樣例 | `TestExamplesMatchHandler` 讀 `platform/gm/testdata/baccarat_adjust_examples.json`（平台那側，憲法第 13 條） |
| G11 | 畫面看得到：調整之後玩家重連，快照的餘額是新的；下一局有押注時，結果帶的餘額也是調整後的 | `TestAdjustShowsOnReconnect`（L3） |
| G12 | 規格與規章同步：game-rules §6 的分錄表、定理 A、B、守恆式；protocol.md 的 GM 埠一節與換版的已知限制；table.md §10 的停機順序；RULES.md 的對應列 | 審查者比對 |
