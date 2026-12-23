# 百家樂規章

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊。每一條都要指向存在的測試或腳本（conformance 檢查）。
**目前狀態**：實作中，待補清單清空前只能以試營運上架（憲法第 14 條）；數學複核第七輪通過（[最新的紀錄](docs/math-review/2026-12-09-r7-main.md)），§7.3 的三區共變異數與合計的算法隨 #34 的審查確認（數學、程式各自重算相符）。還缺的項目逐項登記在 `scripts/conformance-pending.tsv`（[D-2026-12-09-H-001](../../docs/decisions/2026-12-09-H-001.md)）。玩家端的驗算：右上的「紀錄」與路單打開驗算面板，在瀏覽器重算 [game-rules §5.4](docs/spec/game-rules.md#54-玩家怎麼驗算一局) 的四項（[驗收 h-verify](../../docs/acceptance/h-verify.md)）。下表「測試」欄的 `待建` 是佔位記號（[D-2026-12-08-F0-01](../../docs/decisions/2026-12-08-F0-01.md)），括號裡寫還缺什麼；同一格已經有測試的部分寫測試名，還沒有的部分留這個記號，括號裡的名字不加反引號，免得被當成參照。conformance 會計數這些記號，待補清單要有本遊戲的 placeholder 一列，直到每一格都換成反引號寫的測試名、路徑或 make 目標；每一列各自寫，不用「同上」。換完之前本規章不算生效。

## 基本資料

- 類型：共用牌桌（事件驅動，多人同桌）
- 規格：[docs/spec/game-rules.md](docs/spec/game-rules.md)（規則、亂數、帳本、RTP）、[docs/spec/table.md](docs/spec/table.md)（狀態機、時鐘、重連）
- 企劃書：[docs/design-brief.md](docs/design-brief.md)　設計產物：`docs/design/`
- 使用的 platform 模組：`session`、`wsconn`、`web/net`、`fairness`、`ledger`、`runtime`、`web/ui-kit`、`opsmetrics`、`svclink`
- 裁決：[D-2026-12-08-H-001](../../docs/decisions/2026-12-08-H-001.md)（每局全新八副牌，逐局承諾與揭露）、[D-2026-12-08-G0-02](../../docs/decisions/2026-12-08-G0-02.md)（規格階段）
- 純積分，無儲值、無兌換。

## 憲法條文對應

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | 用戶端只送意圖：加入牌桌（Hello）、下注（PlaceBet：局號、`bet_id`、區、積分）、時鐘樣本（Ping）。牌、結果、派彩與是否晚到只由伺服器的牌桌與帳本判定；協定裡沒有可由用戶端宣告結果或送出時間的欄位（[table §5](docs/spec/table.md#5-下注指令的處理)、[§6](docs/spec/table.md#6-伺服器時鐘倒數與介面截止)、[§11](docs/spec/table.md#11-線上訊息抽象名稱)） | L3 惡意用戶端經過真的連線：偽造與過期的局號、截止後下注、非押注單位的倍數、一筆或累計超過每區上限、超過注單編號上限、同一個注單編號改內容重送，逐筆被拒、原因與注單編號照回，積分只照收下的注變動，同桌另一位玩家的結算不受影響 `TestMaliciousClientOverWire`；L1 逐種原因、積分不變 `TestBetChecks`；演練裡惡意 bot 的輸入沒被收下、所有 bot 的積分對得上 `TestGamedayReconcilesAgainstServer` |
| 第 2 條 | 發牌 `deal(seed)` 與結算函式是純函式，放在本遊戲的 `internal/sim`；種子由牌桌以 `crypto/rand` 產生，sim 不產生種子、不碰時鐘（[game-rules §5.2](docs/spec/game-rules.md#52-發牌函式)、[§5.3](docs/spec/game-rules.md#53-種子承諾與揭露的時點)，裁決 H-001 第 2 點） | depguard 的 sim 純度規則（不得 import crypto/rand、time 等）`make lint-go`；sim 純度腳本（走訪 games/*）`make lint-sim`；同種子同輸入同結果，發牌、補牌與三區結算，`make verify-l1` 以 -count=20 -race 執行 `TestDeterminism`；前後端共用的發牌與結算測試向量 `TestDealVectors`、`games/baccarat/web/src/state/verify.test.ts` |
| 第 3 條 | 結算點上帳本守恆、玩家餘額非負、每注只結算一次、局結束後託管為 0（[game-rules §6](docs/spec/game-rules.md#6-帳本與結算) 定理 A–D）；閒、莊、和三區的理論 RTP 等於下方「數值」表宣告的精確分數（[game-rules §7](docs/spec/game-rules.md#7-理論-rtp窮舉方法與結果)） | 全部在 `make verify-l1`（本遊戲的 L1 明寫在 `games/baccarat/game.mk`，除了 sim 也跑帳本與牌桌兩個套件）：帳本不變量的性質測試 `TestLedgerInvariants`（sim 的分錄層與牌桌層各一支：亂下注、重送、作廢、進出下守恆、餘額不為負、局結束託管為 0、每注恰好了結一次）；帳本的契約 `TestLedgerContract`（重複、亂序、重送、併發下每注只結算一次）；牌桌的重送 `TestResendSettlesOnce` 與兩個分頁、斷線重連 `TestSettleOnceAcrossTabsAndReconnects`；整數窮舉 `TestRTPExhaustive`（三區逐位等於宣告值）；蒙地卡羅 `TestRTPConvergence`。CI 的數學報告還沒有，登記在待補清單的 math-report |
| 第 4 條 | 相容：協定套件 `baccarat.v1`（`proto/baccarat/v1/`，第一個帶協定的 PR 建立），語意照 [table §11](docs/spec/table.md#11-線上訊息抽象名稱)，同一主版本內只做向後相容的變更。buf 的輸入是整個 `proto/`，所以協定建立後，`buf lint`、`buf format` 與以 `origin/main` 為基準的 `buf breaking` 就涵蓋本遊戲 | `make proto-check` |
| 第 4 條 | 產生碼漂移：根目錄的產生設定以整個 `proto/` 為輸入產生 Go；TS 逐款產生，只涵蓋在 `game.mk` 宣告了 `buf` 能力、並有自己 `buf.gen.yaml` 的遊戲（#23）。本遊戲已宣告，`buf.gen.yaml` 把 `proto/baccarat` 產到 `web/src/gen`；宣告與檔案不一致時 make 在解析時就失敗 | 重產全部產生碼並比對提交的內容 `make gen-check` |
| 第 5 條 | 改行為先改規格：規則數值只定義在 [game-rules](docs/spec/game-rules.md) 與 [table §3](docs/spec/table.md#3-時間與容量參數)；本規章只摘要並指向章節，兩者不一致時以規格為準，並修正本規章 | 動到 sim 非測試檔要同時動到測試（走訪 games/*）`make check-sim-tests`；規則數值與規格一致：table §3 逐列讀規格比對程式常數 `TestParamsMatchTableSpec`，game-rules 的數值照抄成期望值 `TestSettleTable`、`TestCardMapping`、`TestDrawRules`、`TestRTPExhaustive`，前端常數等於 Go 原始碼 `games/baccarat/web/src/shared/rules.test.ts` |
| 第 12 條 | 只有遊戲內積分：沒有儲值、購買、兌換、提領，積分不能在玩家之間轉移；下注只經帳本扣本人的積分；GM 調整只在 GM 帳戶與一位玩家之間，只經 GM 監聽（只收 GM 的服務憑證、正式環境不開、有單筆與每小時上限）（[game-rules §6](docs/spec/game-rules.md#6-帳本與結算)、[protocol §8](docs/spec/protocol.md#8-gm-監聽)）。素材不出現真實品牌、商標或真人 | `scripts/check-no-cashout.sh`（掃各遊戲的程式與協定，本遊戲的程式出現後自動涵蓋）、`scripts/check-no-payment.sh`（Go 依賴在共用的 go.mod；前端的 package.json 要在前端第一個 PR 加進它的預設清單）。畫面上的「純積分」聲明見下方 UI 門檻的「聲明」列 |
| 第 13 條 | 只 import `platform/` 與自己的套件；`platform/` 與其他遊戲不 import 本遊戲 | depguard 的遊戲隔離（其他遊戲不得 import 本遊戲與它的協定產生碼）與 platform 不 import 本遊戲的協定 `make lint-go`；逐款規則依 games/* 產生且保持同步 `make lint-games`；前端不得引用套件以外的檔 `games/baccarat/web/.dependency-cruiser.cjs`，由 `make lint-web` 執行 |
| 第 14 條 | 本規章與[企劃書](docs/design-brief.md)已有；還缺的門檻逐項登記在待補清單（[D-2026-12-09-H-001](../../docs/decisions/2026-12-09-H-001.md)），登記期間只能試營運、不得上架 | `scripts/check-game-conformance.sh`、`scripts/conformance-pending.tsv` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| 牌 | 每局全新八副牌，416 張 | game-rules §2 | L1 牌面對映逐張與各點數張數 `TestCardMapping` |
| 補牌規則 | 標準 punto banco | game-rules §3 | L1 補牌表逐格（六個位置的點數全部 10^6 種組合，對照手抄的 §3 表）`TestDrawRules`；窮舉的用掉 4、5、6 張組合數逐位等於 §7.3 `TestRTPExhaustive` |
| 押注單位 | `UNIT` 的正整數倍 | game-rules §4 | L1 零與非 20 的倍數被拒 `TestBetChecks`；結算函式拒絕非倍數 `TestSettleRejects`；L3 惡意輸入 `TestMaliciousClientOverWire` |
| 每局每區累計上限 | 閒 10,000、莊 10,000、和 2,000 | game-rules §4 | 上限的值 `TestSettleTable`；L1 三區一筆超過、和與莊累計超過，上限先於餘額檢查 `TestBetChecks`；L3 閒與莊一筆超過、和累計超過 `TestMaliciousClientOverWire` |
| 每位玩家每局的注單編號 | 最多 64 個（`BET_IDS_PER_ROUND`），超過回 `TOO_MANY_BETS` | table §3、§5 | 64 等於 table §3 `TestParamsMatchTableSpec`；L1 超過回 TOO_MANY_BETS、積分不變 `TestBetChecks`；L3 一直押到被拒，被拒的一定是這個原因、收下的不超過 64 `TestMaliciousClientOverWire` |
| 派彩（含本金） | 閒 2 倍；莊 1.95 倍；和 9 倍；和局退回閒、莊的注 | game-rules §4 | L1 結算函式逐格（三種結果 × 三區，含和局退回與交易種類）`TestSettleTable`；不合法的押注、區、結果被拒 `TestSettleRejects` |
| 理論 RTP：閒 | 19283843717413 / 19524993263685（約 98.764918671%） | game-rules §7.3 | L1 整數窮舉，經 sim 的補牌與結算函式，閒的既約分數逐位相等 `TestRTPExhaustive` |
| 理論 RTP：莊 | 10732465128097 / 10847218479825（約 98.942094216%） | game-rules §7.3 | L1 同一個整數窮舉，莊的既約分數逐位相等 `TestRTPExhaustive` |
| 理論 RTP：和 | 619306544887 / 723147898655（約 85.640371221%） | game-rules §7.3 | L1 同一個整數窮舉，和的既約分數逐位相等 `TestRTPExhaustive` |
| 交叉檢查：一副、六副牌 | 組合數逐位等於規格的表 | game-rules §7.4 | L1 同一個整數窮舉以副數為參數，六副與一副的組合數逐位相等、三區莊家優勢取 6 位小數等於文獻 `TestRTPExhaustiveOtherDecks` |
| 蒙地卡羅收斂 | 每區落在 4 個標準誤內（固定種子清單，10^7 局） | game-rules §7.3 | L1 經發牌函式的蒙地卡羅，固定種子清單 10^7 局、4 個標準誤 `TestRTPConvergence`；每次換種子、7 個標準誤 `TestRTPRandomSeed` |
| `deal` 的輸出 | 每局 6 個位置的牌編號在 `[0, 416)` 且互不相同；每個位置的牌編號（416 格）與點數頻率各自通過卡方適合度檢定（每個位置的顯著水準 10^-6） | game-rules §7.3 | L1 固定種子清單 10^6 局：範圍、不重複、每個位置的牌編號與點數各自卡方檢定 `TestDealOutputChiSquare`；臨界值以不完全 gamma 函數回算核對 `TestChiSquareCritical` |
| 帳本不變量 | 守恆、玩家餘額非負、每注只結算一次、結束後託管為 0、派彩正確 | game-rules §6 定理 A–D | L1 性質測試 `TestLedgerInvariants`（sim 的分錄層：玩家淨變化等於回報減押注；牌桌層：守恆、不為負、託管歸零、每注恰好了結一次）、`TestLedgerContract`；派彩逐格 `TestSettleTable`；牌桌的重送與多分頁 `TestResendSettlesOnce`、`TestSettleOnceAcrossTabsAndReconnects` |
| 帳本保證 | 交易原子、交易鍵只生效一次、餘額不足整筆拒絕、關閉託管後拒絕扣款並能依局列出託管中的注、`bet/…` 附上不可改的區，且能依局列出全部已生效的 `bet/…`（含已退款與已結算的，不含被拒的交易鍵）；每筆交易記不可改的種類（押注、輸、和局退注、派彩、純退款），依種類分得出和局退注與作廢的純退款 | game-rules §6 | 帳本契約 `TestLedgerContract`（保證 1–6 各一項，含依種類分得出；契約在 `games/baccarat/internal/ledger/ledgertest/ledgertest.go`，目前只有記憶體版，之後換別的帳本跑同一套）；結算與退款交易的種類照結果或作廢 `TestSettleTable` |
| 時間參數 | 下注 12 秒、截止後扣款等待 2 秒、發牌 3.3–5.3 秒、結果 4 秒 | table §3 | 下注、發牌、結果的時間逐列等於 table §3，發牌 3.3／4.3／5.3 秒 `TestParamsMatchTableSpec`；截止時刻與發牌結束時刻照常數算 `TestRoundPlaysThrough`；`待建`（截止後扣款等待 2 秒：第一版的記憶體帳本同步扣款，截止時沒有處理中的扣款，換成落庫的帳本時補 L1 與 L3） |
| 記憶體帳本的上界（第一版的替身） | 保留 12 局、注的紀錄 100,000 筆、玩家 20,000 位；在座的玩家與餘額比初始積分多的玩家不移除（被移出帳本的玩家回來不會比走時少）；刻意灌之後牌桌加帳本的堆積增量不超過 40 MiB，忘局與移除玩家後積分照樣守恆 | game-rules §6「記憶體替身只留最近的帳」 | `TestFloodStaysBounded`、`TestFullLedgerHeap`、`TestForgetsSettledOldRounds`、`TestEvictionOrder`、`TestNeverEvictsPlayerAheadOfGrant`、`TestWinnerKeepsAccountAfterLeaving`、`TestSeatedPlayerKeepsAccountMidRound`、`TestLedgerCatchesReuseBeyondTableDedupe`、`TestLedgerOnlySeesOpenRound`、`TestLedgerMetrics` |
| GM 調整 | 交易鍵 `gm/<key>` 只生效一次、重送回同一個結果；判斷順序是沒有帳戶、超過 GM 上限、餘額不足、超過餘額上限，四種拒絕都是這個鍵的確定結果；扣回不得為負；調整後餘額上限 10^12（之後再怎麼贏也到不了前端的 2^53）；沒有帳戶不開戶；附註只有空白算沒寫；結果另外存、最多 10,000 個鍵，一小時內最多記 1,000 把新鍵（被拒的也算，到了不留紀錄、回不明），玩家被移出帳本再進來也不會重複生效；守恆式 Σ W + Σ E + H + 移出帳本 = 發出的積分 + GM 調整的淨額 | game-rules §6「GM 調整」 | `TestLedgerContract`、`TestAdjustSurvivesEviction`、`TestAdjustKeysBounded`、`TestConservationWithEvictionAndAdjust`、`TestAdjustCapLeavesRoomForWins` |
| GM 監聽 | `platform/svclink` 的控制範圍：只收 `gm.<專案>.internal`，和統計監聽同一份憑據、各開一個監聽；有 `MR_GM_PORT`、而且 `MR_STAGE=next` 才開，`MR_STAGE=prod` 或沒設不開；寫入的冪等鍵在標頭、本文只有 player、amount、note；上限單筆預設 100,000、每小時 1,000,000，天花板 1,000,000、10,000,000，超過不啟動；同時送很多筆也不會突破上限；公開埠上 GM 的路徑（含 `/gm` 不帶斜線）是 404；回應只有代碼與數字；請求與回應和 GM 那一側讀同一份樣例；停機時最先關；憑據過期時不開、遊戲照常收玩家；調整後玩家重連看得到新餘額 | protocol §8 | `TestExamplesMatchHandler`、`TestAdjustResponses`、`TestMalformed`、`TestCapsWindow`、`TestCapsKeyWindow`、`TestCapsConfig`、`TestConcurrentCapThroughHandler`（gmapi）；`TestGMConfig`（config）；`TestStatic`（api）；`TestServeOpensGMLink`、`TestGMAdjustReachesTable`、`TestNoGMLinkInProd`、`TestExpiredBundleStillServesPlayers`、`TestOnlyExpiryIsTolerated`（app） |
| 牌桌去重紀錄的上界 | 每局最多 `TABLE_SEATS` × `BET_IDS_PER_ROUND` = 6,400 筆（同一局換人進出也一樣）；開局在座的玩家各保留 64 筆，之後才入座的人用完共用額度回 `BUSY`；每筆不留整則訊息 | table §5 檢查 3「全桌額度」、§8 | `TestRotationCannotStarveSeatedPlayers`、`TestFloodStaysBounded` |
| 上行訊息速率 | 每位玩家每秒補 10 則、最多存 20 則，重連不重新給滿；超過以 4006 關線 | table §8 | `TestReconnectKeepsRateLimit`、`TestRateBookPerPlayerAndBounded` |
| 每來源上限 | 每個來源（IPv4 單一位址、IPv6 一個 /64）同時 16 條連線（座位另由下一列的同一區塊座位上限管）；有完成握手的連線的來源全站 128、同一區塊（IPv4 /24、IPv6 /48）16；未完成握手全站 1,024、同一區塊 128，滿了擠最舊的；連線總數最多 1,024 + 128 × 16 = 3,072 條；超量在升級之前回 429、503；訪客登入每來源每分鐘 10 次、表最多 10,000 個來源 | protocol §3、§5.3 | `TestSourceLimitWithLiveConnections`、`TestWSPerSourceRejectedBeforeUpgrade`、`TestWSGoesThroughSourceLimit`、`TestGuestLimit`、`TestConnLimits`、`TestConnLimitsKeepMemoryBound`、`TestSourceLimitMetrics` |
| 同一區塊的座位上限 | 同一區塊（IPv4 /24、IPv6 /48，和每來源上限同一套區塊，位址照驗收 E4 取）在同一張真人桌最多 16 位（`SEATS_PER_BLOCK`），坐滿一桌要 7 個區塊；以玩家計：同一位玩家換連線不算多一位；超過的在入座與帳本之前以 4005 關線；演練桌不限；啟動設定 `MR_SEATS_PER_BLOCK` 只給本機演練調高（1 到 `TABLE_SEATS`） | table §1、§3；protocol §3、§5.3 | `TestSeatsPerBlockWithLiveConnections`、`TestSeatsPerBlock`、`TestSeatsPerBlockCountsPlayers`、`TestSeatsPerBlockKeys`、`TestSeatsPerBlockZeroMeansNoCap`、`TestBlockMatchesSourceLimit`、`TestSeatsPerBlockUpTo`、`TestParamsMatchTableSpec`（驗收 [h-seat-cap](../../docs/acceptance/h-seat-cap.md)） |
| 關線碼與用戶端的動作 | 每個關線原因對一個關線碼；握手逾時 4002（保留憑證重連），憑證驗不過才是 4001（換新訪客）；伺服器的關線表與用戶端的動作表都和規格逐列一致 | protocol §3、§6.2 | `TestCloseTableMatchesProtocolDoc`、`TestHelloTimeoutKeepsIdentity`；前端 `games/baccarat/web/src/net/session.test.ts`「關線碼的動作和 protocol.md §6.2 一致」 |
| 協定文件涵蓋 proto | `proto/baccarat/v1` 的每個訊息與錯誤碼都寫在協定文件裡 | protocol §5、§6.1 | `TestProtocolDocCoversProto` |
| 防灌上限與規格一致 | 協定文件上限表的每一列（訊息大小、握手、上行速率、送出佇列、寫出期限、閒置、座位、`bet_id`、連線數、訪客登入）的數字等於程式的常數與正式環境的設定預設；關線碼表寫的秒數也是同一組常數 | protocol §5.3、§6.2 | `TestLimitsMatchProtocolDoc`、`TestSourceLimitsMatchProtocolDoc` |
| 允許來源清單 | 沒設定只允許同源；清單裡有會放行任何網站的樣式（`*` 這類）或寫錯的樣式時伺服器不啟動；啟動日誌寫出清單 | protocol §3 第 2 步 | `TestAllowedOrigins` |
| 離線時結算的那局 | 回來的第一份快照一定附上，不論牌桌在開局、發牌、結果展示或停桌；附過一次就不再附 | table §9、protocol §5.2 | `TestMissedResultInEveryPhase`、`TestResultWhileOffline` |
| 排空關機送完才結束 | 關機返回時，每條連線已送完最後一局的結果並以 1001 關線 | table §10、protocol §3 | `TestShutdownReturnsAfterConnectionsFlushed`、`TestShutdownCloseSendsQueuedFirst` |
| 前端的規則數值 | 押注單位、各區上限、派彩表、牌面換算、協定版本、下注時間、路單長度逐項等於 Go 的 `rules.go` 與 `table/core.go`；押注區的賠率文字由派彩表算出 | game-rules §2、§4，table §3、§9，protocol §2 | 前端 `games/baccarat/web/src/shared/rules.test.ts`「前端規則常數 = Go 原始碼」「賠率文字由派彩表算出」 |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 沒有送出本局承諾的局不收注 | 承諾必須早於押注，否則揭露沒有意義 | 開局訊息帶 32 位元組的承諾、早於第一注 `TestRoundPlaysThrough`；演練對帳時結算的局沒收過承諾就判不符 `TestGamedayReconcilesAgainstServer`；`待建`（L3 逐筆：接受的那一刻這局的承諾已送出，作廢的局也查） |
| 發牌之後不作廢；作廢的局也公開種子 | 照規格實作時作廢不依據結果；不照規格的作廢可由公開的種子事後稽核，不能逐局排除（game-rules §5.5） | 停桌作廢的局公開承諾過的種子 `TestDrain`；`待建`（L1：已 sealed 的局收到內部錯誤或扣款逾時的計時，都不作廢；L3：作廢事件帶種子；L1：作廢局的假想玩家淨贏由本遊戲在牌桌 actor 以外的元件算（百家樂建，table §8），等於逐局重算的合計，被拒的扣款不計；L3：程序意外結束後才作廢的局也算得出來） |
| 是否作廢與本局的牌無關：作廢的判斷不讀種子或發牌結果，進入發牌之前不算牌；RTP 只計已結算的注 | game-rules §7.1 定理的前提 4；作廢退回不算回報 | `待建`（L1：同一串事件配上不同的種子，進入發牌之前的轉移與作廢決定都相同，含 T-ADV 被拒進作廢；L1：以替身計數，進入發牌之前發牌函式被呼叫 0 次，作廢的局牌桌全程 0 次；L1：依固定種子清單插入前提 4 的各類作廢，沒作廢的局逐局不變） |
| 轉移表是完整的：每個狀態 × 事件的組合都指向明列的一列，不改狀態的組合也是明列的忽略 | 沒有列出的組合不會被默默吞掉；開新局失敗等情況都有去處 | `待建`（L1：table §4.3 的 84 格窮舉，含各列條件成立與不成立） |
| 每一個被記錄的 `bet_id` 恰得一個確定結果：接受或拒絕（附原因）；沒有被處理的訊息明說沒有處理 | 輸入不遺失，也沒有「不知道有沒有押到」 | 被拒附原因與注單編號 `TestBetChecks`；重送拿到同一個結果 `TestResendSettlesOnce`；帳本滿了回 BUSY、不記入（明說沒有處理）`TestFullLedgerRepliesBusy`；L3 每一筆都等到同一個注單編號的接受或拒絕 `TestMaliciousClientOverWire`；`待建`（L4：瀏覽器裡送出的注都看得到確定結果） |
| 晚到與被拒的注沒有任何帳本效果 | 退回就是沒扣過 | L1 每一種拒絕積分不變 `TestBetChecks`；截止邊界 `TestLateBoundary`；只有開放中的局會碰帳本 `TestLedgerOnlySeesOpenRound`；L3 截止後下注被拒，結算只有截止前那一注 `TestMaliciousClientOverWire` |
| 同一個 `(玩家, bet_id)` 最多扣款一次，重送拿到第一次的結果；去重先於局號與狀態檢查；內容不同則拒絕 | 冪等下注 | L1 去重先於局號與狀態：發牌中、結果中、下一局重送都回已接受，不重複扣 `TestResendSettlesOnce`、`TestSettleOnceAcrossTabsAndReconnects`；內容不同回 BET_ID_CONFLICT `TestBetChecks`；L3 已接受的注截止後重送回「已接受」、不再扣，改內容重送被拒 `TestMaliciousClientOverWire`；`待建`（L3：扣款處理中重送，截止前後各一次，回「處理中」，最後恰好一個結果、一筆扣款；第一版的記憶體帳本同步扣款，沒有處理中） |
| 每局的牌只由種子決定，`deal` 是純函式；sim 不產生種子 | 可驗算、可重播（憲法第 2 條） | 前後端共用的測試向量 `TestDealVectors`、`games/baccarat/web/src/state/verify.test.ts`；同種子同結果 `TestDeterminism`；sim 純度 `make lint-sim`、`make lint-go` |
| 結算只依本局的牌與該注 | RTP 與他人押注無關 | 結算函式只吃區、押注額與勝方，逐格 `TestSettleTable`；L3 同桌兩人各自只照自己的注結算 `TestMaliciousClientOverWire` |
| 程序意外結束後，發牌前的局全數退款並公開種子，發牌後的局依紀錄結算；局紀錄的階段只能前進，同一局不會一邊作廢、一邊結算；收尾之後這局的扣款不再生效 | 積分不卡在託管；寫入結果不明、扣款晚到時也只有一種結局 | `待建`（L3：每個狀態意外結束後重啟；局紀錄寫入結果不明；在途的扣款晚於收尾才到帳本） |
| 路單只含已發牌的局，最近 60 局；不提供依路單的下注建議 | 路單沒有預測力 | 發牌中不洩漏勝方、開牌後才進路單 `games/baccarat/web/src/state/game.test.ts`；路單長度等於 Go 的 60 `games/baccarat/web/src/shared/rules.test.ts`；`待建`（L1：超過 60 局丟最舊、作廢的局不進路單的測試；畫面沒有依路單的下注建議） |
| bot 只看公開資訊（與玩家相同的訊息） | 公平 | `待建`（依賴規則） |

## 營運統計（arcadeops v1，[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §9 第 5 項）

| 項目 | 本遊戲的做法 | 測試 |
|---|---|---|
| 局與結算事件 | 一局是一張桌的一手；結算事件也是這一手，時刻是發完牌、進結算的那一刻（`deal_until`），同一手的每一注、它的派彩與帳本分錄都歸這個時刻，局數也算在這裡。作廢的局與沒人押的局不算局數 | `TestRounds`、`TestTableWritesStats` |
| 用戶端鍵與結算鍵 | 用戶端鍵是 `bet_id`；結算鍵是（玩家, `bet_id`），帳本的交易鍵 `bet/<p>/<bet_id>` 與 `close/<p>/<bet_id>` 由它組成 | `TestDuplicates` |
| 下注種類與 RTP 版本 | `player`、`banker`、`tie`；RTP 版本 `baccarat-r<rules_version>`（[game-rules §10](docs/spec/game-rules.md#10-版本)）。理論 R 與 σ² 取 game-rules §7.3；同一手同一區的注先加總再平方（`SETTLEMENT_SCOPE_SHARED_ROUND`） | `TestDescribe`、`TestEventWagerSquares` |
| 帳本對帳的兩個來源 | 結算紀錄由牌桌在一手全部了結後寫（每一注的區、本金、拿回的積分、種類；作廢局只寫局號與作廢時刻，不存注）；帳本分錄由記憶體帳本在每筆交易生效的同一個操作內寫（押注、輸、和局退注、派彩、純退款分開記）。作廢局的押注與退款照 SPEC §6.3「作廢局不存注的遊戲」：帳本依局列出的押注分錄，所以 `refund_total` 標 `SOURCE_KIND_LEDGER_QUERY`。已扣款、還沒結算的注（牌桌另記一筆收下）不進任何一側。新玩家的起始積分是調整，不進任何帳本值 | `TestLedgerReconciliation`、`TestLedgerJournal`、`TestAmounts` |
| 完整界線 | 記憶體儲存，界線只對單一執行個體成立，重啟從零重算（SPEC §4 記憶體儲存的過渡規則）。在統計紀錄的鎖裡取快照與當下時刻，界線取「當下往前對齊到分鐘」與「最早一注還沒了結（押注分錄已記，遊戲那一側的結算或作廢、帳本那一側的結果或退款還缺）的最早紀錄時刻」較早的，資料與界線出自同一份快照；再和這次開機回報過的最大值取較大的，最大值在取快照之前讀。統計紀錄丟過最舊的紀錄之後，這次開機一律回 0。§9 黑箱測試照單一執行個體跑，五個錯誤做法各讓它要抓的性質紅。待遷移：換成落庫的帳本與局紀錄後改對落庫資料查，照 SPEC §4 原本的規則 | `TestBoundaryProperties`、`TestBoundaryCatchesWrongRules`、`TestBoundaryWaitsForRefund`、`TestBoundaryWaitsForSettledRecord`、`TestBoundaryAfterDrop`、`TestAmounts` |
| 上界 | 統計紀錄整塊配置、整塊丟最舊的，上限 12 MiB；丟過時 `Describe` 的來源說明寫明 | `TestJournalBounded` |
| 玩家維度 | 演練身分只由伺服器簽發（SPEC §3）：`POST /v1/auth/drill` 要演練憑證（`MR_DRILL_KEY`，輪替時另給 `MR_DRILL_KEY_PREVIOUS`，每把至少 32 位元組，比對方式與營運金鑰相同；沒給就沒有演練登入）。憑證缺少、錯誤或沒開，回應都和不存在的路徑一樣（404），並計入每個來源每分鐘 10 次的失敗上限，到了上限連正確的憑證也是 404；成功不計，同時送來的錯憑證也不超過上限（先扣再比對、對了才退回，L-809；用 `platform/sourcelimit` 的 `Rate`，表最多 1 萬個來源）；演練憑證和營運金鑰、登入密鑰相同就不啟動。演練編號與族群編在簽發的玩家編號裡（`bot.<演練>.<族群>.<UUID>`），統計從玩家編號讀；訪客的玩家編號是 UUID，永遠是真人。bot 用 `--drill-id`、`--cohort` 登入，演練憑證只從環境變數讀、只送到 https 或本機、不跟轉址 | `TestDrillLogin`、`TestNewDrillFails`、`TestDrillLoginUsesConfiguredFails`、`TestDrillLoginLimitHoldsUnderConcurrency`、`TestDrillConfig`、`TestNewPlayerRoundTrips`、`TestGuestsAreHuman`、`TestPlayersFromID`、`TestDrillLoginRequest`、`TestDrillKeyOnlyOverHTTPSOrLoopback`、`TestDrillLoginNoRedirect`、`TestDrillFlags`、`TestDrillBotsSplitInStats`、`TestAmounts` |
| 演練與真人不同房 | SPEC §9、§11：有演練憑證時開兩張桌，真人桌（`GET /v1/ws`）只收訪客、演練桌（`GET /v1/ws/drill`，演練登入回應的 `ws_url`）只收演練 bot；牌桌在 `Hello` 驗完憑證之後照玩家編號判斷收不收，憑證拿到另一張桌以 4001 關線、不入座。兩張桌共用帳本與統計紀錄，局號帶桌號（`t1-…`、`d1-…`）；座位各算各的，演練 bot 不占真人桌的座位，真人桌只差一個座位時真人照樣坐得下。兩條路徑共用每來源的連線上限。沒給演練憑證就只有真人桌，`/v1/ws/drill` 和演練登入都是 404 | `TestDrillNeverMeetsHumans`、`TestNoDrillTableWithoutKeys`、`TestDrillWSRoute`、`TestDrillLogin` |
| 存取 | 統計端點只在統計監聽：`platform/svclink` 的雙向憑證監聽（有 `MR_STATS_PORT` 才開，綁在 edge 網段裡自己的位址、只收那個網段的來源；ADR-0006），只收 `backoffice.<專案>.internal`、backoffice 範圍。路由、營運金鑰（目前與上一把）、範圍檢查與同時查詢的名額交給 `platform/opsmetrics` 外殼；營運後台範圍排除演練編號為空的紀錄，放在累加與列數上限之前。設定不齊、憑據讀不到或不是本款、找不到 edge 位址就不開始服務；只有憑據過期例外：照常收玩家，統計與 GM 的監聽都不開，記一筆 Error（protocol §8「憑據過期」）。公開埠、管理埠沒有這兩個路徑；管理埠的主機只收本機或私有網段的 IP 字面值或 localhost，開始服務前再驗實際綁到的位址（lessons L-805）；查詢範圍兩端限在 0 到 2^53 毫秒（lessons L-806） | `TestStatsConfig`、`TestBindAddressGuards`、`TestServeChecksBoundAddrs`、`TestStatsLink`、`TestServeOpensStatsLink`、`TestStatsLinkFailsFast`、`TestExpiredBundleStillServesPlayers`、`TestOnlyExpiryIsTolerated`、`TestStatsListenerIsOptional`、`TestBackofficeExcludesEmptyDrill`、`TestQueryShape` |
| 部署版本 | 統計的 `build_version` 維度、`Describe.build_version` 與 `Welcome.server_build` 共用 `MR_BUILD_VERSION`（映像標籤）；格式 `[A-Za-z0-9._-]{1,64}`，不合就整個服務不啟動（不只統計監聽，部署說明「一款起不來」）；沒給時用 git 版本，沒有就是 `dev`。對得回 commit：映像標籤是 `sha-` 加 commit 前 7 碼（正式另有 `vX.Y.Z`），倉庫設定不可覆寫、推之前核對 revision（`deploy/ci/push-image.sh`）。百家樂不寫重播檔，伺服器版本只出現在進桌快照與統計 | `TestBuildVersion`、`TestServeOpensStatsLink` |
| 沒提供的欄位 | 工作階段、在線取樣、排程延遲、下注確認延遲、用戶端回報：`SOURCE_KIND_NOT_PROVIDED`，每一列都不帶 | `TestDescribe`、`TestNotProvidedFieldsAreAbsent` |
| 封閉環境對帳 | 只有 bot 的牌桌，bot 端記下的押注與派彩等於統計端點不分組的值，帳本那一側也相等、重複 0 | `TestStatsMatchBots` |

## 弱網路門檻

| 網路條件 | 指標 | 門檻 | 測試 |
|---|---|---|---|
| 輕度（80 ms、0.5%） | 同中等 | 同中等 | 和中等同一組斷言（含晚到比例），四種條件各一位玩家同桌三局 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 中等（150 ms、抖動 30 ms、2%） | 誤判重連 | 0 | 連線只開一次、連上後沒有重連或遮罩的畫面 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 中等 | 去同步：每局結束時畫面上的注、結果、餘額與伺服器不同 | 0 | 每局結果階段結束前，畫面的積分、結果那句、三區的籤和伺服器那一端記下的結果一致 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 中等 | 送出後沒有得到明確結果的注 | 0 | 伺服器收到的每一注都有收下或拒收，結果階段前畫面上沒有「送出中」 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 中等 | 在介面截止前確認、卻被判晚到的注 | 不超過 1%【推論，起始值】 | 每位每局三注（截止前不到 1 秒有一注）加一次截止前 70 ms 的嘗試；樣本小，只能確認沒有晚到 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 中等 | 仍可下注（連線維持在「穩定」） | 是 | 沒有任何畫面顯示網路不穩；截止前不到 1 秒的注都被收下（最後一注照頁面的介面截止按確認；介面依規格提早停用的情況另有一條） `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 惡劣（300 ms、抖動 80 ms、3%） | 出現「連線失敗」 | 0 次；以降級提示取代 | 連線只開一次、沒有重連或遮罩的畫面；網路不穩的提示允許 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 惡劣 | 去同步 | 0 | 同中等 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 惡劣 | 送出後沒有得到明確結果的注 | 0 | 同中等 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |
| 斷線 5 秒後恢復 | 網路恢復到畫面繼續的時間 p95 | 不超過 2 秒 | 中等條件下每局斷網兩次（跨截止、跨下一局開局），量到畫面的階段追上伺服器；期間不重連 `games/baccarat/web/e2e/weak-network.spec.ts`，由 `make verify-l4` 執行 |

## 斷線時的行為

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| 下注中，按確認之前 | 無事 | 未確認的籌碼已收回 | 提示籌碼已收回、沒有送出，重連後可以再押 `games/baccarat/web/e2e/disconnect.spec.ts`，由 `make verify-l4` 執行 |
| 下注中，送出後、收到回覆前 | 截止前收到就照常處理 | 快照有這注就顯示狀態；沒有就是「未送達，未扣積分」；不自動補送 | 兩種都做：伺服器一送出收下就切斷（重連後顯示已收下），斷網中確認再切斷（提示沒有送到、沒有扣積分，積分不變）；伺服器收到的注沒有重複 `games/baccarat/web/e2e/disconnect.spec.ts`，由 `make verify-l4` 執行 |
| 已截止、發牌中 | 本局照常進行 | 已翻開的牌，其餘依原時刻翻 | 第一張翻開後切斷，翻開的牌不早於伺服器的翻牌時刻，接回來之後符合翻牌時刻（誤差 300 ms） `games/baccarat/web/e2e/disconnect.spec.ts`，由 `make verify-l4` 執行 |
| 結算中、結果展示中 | 照常結算入帳 | 結果、回報與新餘額 | 結果展示中切斷，回來的結果那句、三區的籤與積分和伺服器一致 `games/baccarat/web/e2e/disconnect.spec.ts`，由 `make verify-l4` 執行 |
| 錯過一局以上 | 每局照常結算 | 最近一局有自己注的結果 | 押注後斷網，錯過那局的結算與下一整局，回來時「上一局…」的提示與積分和快照一致 `games/baccarat/web/e2e/disconnect.spec.ts`，由 `make verify-l4` 執行 |

## UI 門檻

| 項目 | 門檻 | 測試 |
|---|---|---|
| 視窗尺寸 | 手機橫向 844×390、915×412；平板；桌機 1280×720、1920×1080 | `待建`（tools/uicheck） |
| 觸控目標 | 不小於 44×44 | `待建`（tools/uicheck） |
| 文字 | 手機尺寸下數字與主要文字不小於 12 CSS 像素 | `待建`（tools/uicheck） |
| 對比 | 一般文字 4.5:1，大字與圖形 3:1 | `待建`（tools/uicheck） |
| 狀態稿齊全 | 企劃書 §5 的每一個狀態 | `待建`（conformance） |
| 聲明 | 每個畫面有「純積分，無儲值、無兌換」 | U1 五種視窗尺寸 × 企劃書 §5 的狀態（含遮罩、提示條、離開確認、驗算面板），聲明看得見、沒被蓋住、字級不小於 12px `games/baccarat/web/e2e/notice.spec.ts`，由 `make verify-l4` 執行 |
| 首次載入 JS（gzip） | 暫定 240,000 位元組【沿用搶記憶體，前端第一個 PR 實測後收緊】 | `待建`（建置檢查） |

## 數學複核紀錄

- 由獨立的數學複核處理，範圍是 [game-rules §11](docs/spec/game-rules.md#11-送複核的主張) 的十一項主張；結論檔存 `docs/math-review/`。第六輪起一輪存一份複核原文，最新的一份就是目前的結論：檔名 `<YYYY-MM-DD>-….md`，同一天多輪加 `-r<輪次>`；結論標題放第一行（通過時是「## 數學複核結論：通過」），後面不再有二級標題，出處寫在檔尾。
- 第一輪（FQ-001，追蹤單 #28，2026-12-08）：不通過。數字全部重算相符，必須修的一項是 §7.1 定理沒把作廢算進去；已修正。
- 第二輪（PR #31 的審查，2026-12-08）：程式與數學不通過，必須修兩項：§5.1 的回報上界算錯、§7.1 缺「承諾不洩漏種子」的前提；已修正。
- 第三輪（PR #31 的複審，2026-12-08）：數學通過，程式判已解決；PR #31 合併。後續建議（帳本列出全部 `bet/…`、假想淨贏移到牌桌 actor 以外、§7.3 補三區共變異數等）由 PR #34 收進規格。
- 第四輪（PR #34 的審查，2026-12-08）：程式、架構、數學三份都通過，必須修 0；新增的共變異數經數學、程式各自重算相符。建議由追蹤單 #35 收進：假想淨贏改由本遊戲在牌桌 actor 以外的元件算（不放營運後台，憲法第 13 條）、補輸入契約與計算時機、§7.3 補一般押注額的標準誤。
- 第五輪（PR #38 的審查，2026-12-08）：資安通過；程式、架構、數學不通過，必須修兩項都在第四輪新增的 §7.3 文字：標準誤的樣本單位是局不是注；多局合計的理由由「給定押注額時各局獨立」改成鞅差互不相關（代入實際押注額是近似）。已修正，規則數值不變。
- 第六輪（PR #38 的差異複審，2026-12-08）：數學通過，必須修 0；PR #38 合併。兩條措辭建議（低估成 `1/√k` 只在等額時成立、近似常態要局數夠多）收進規格。第六輪的複核原文照錄在 [docs/math-review/2026-12-08-r6-pr38.md](docs/math-review/2026-12-08-r6-pr38.md)；六輪的意見與逐項處理都在 [docs/math-review/2026-12-08-FQ-001.md](docs/math-review/2026-12-08-FQ-001.md)。
- 第七輪（協調線補派的差異複核，2026-12-09）：對象 main `895f628`，對照第六輪的 `a1b82da`，補 #46（帳本分錄的種類、§7.3 兩處措辭）沒有派的數學複核。數學通過，必須修 0；建議 4（帳本裡只能靠種類分開）與建議 5（各處補登第六、七輪）收進規格，建議 1～3 與兩個疑問列進追蹤單 #64。原文照錄在 [docs/math-review/2026-12-09-r7-main.md](docs/math-review/2026-12-09-r7-main.md)，各項的處理在 FQ-001 的「第七輪」一節。
