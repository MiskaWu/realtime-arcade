# 老虎機規章（games/slots）

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊，不能放寬。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）。
數值的唯一來源是規格與款式資料；本檔只摘要並指向章節，兩者不一致時以規格為準，並修正本檔。

**目前階段：開發中**（裁決 [D-2026-12-09-C-01](../../docs/decisions/2026-12-09-C-01.md)）。引擎與第一款資料已有程式；還沒做好的項目列在 `scripts/conformance-pending.tsv`，清單上還有老虎機就只能以試營運上架（憲法第 14 條）。§2 第一版不做的列見 [game-rules §2.4](docs/spec/game-rules.md#24-第一版的範圍)（[D-2026-12-09-C-03](../../docs/decisions/2026-12-09-C-03.md)）。

各表「測試或腳本」欄的反引號一律是參照，由 conformance 查存在。測試還不存在的格子寫佔位 `待建`（[D-2026-12-08-F0-01](../../docs/decisions/2026-12-08-F0-01.md)），後面用一般文字寫預定的測試名與要斷言什麼，不加反引號；「第 N 項」是[路線圖](docs/roadmap.md)的項次。

conformance 只看參照存不存在，看不出測試有沒有真的斷言那一條；這一點由審查看。

## 基本資料

- 類型：**請求回應**。每局一個下注請求、一個結果；沒有房間、沒有 tick、玩家之間沒有互動。
- 款式：第一款「霓虹果園」`neon-orchard`（暫名，見 [企劃書](docs/design-brief.md) §8）；第二款「霓虹礦坑」`neon-quarry`（純路數，暫名，見 [企劃書](docs/design-brief-neon-quarry.md) §7），只加了資料與 `ways` 機制；第三款「霓虹晶洞」`neon-geode`（路數加鎖定重轉，暫名，見 [企劃書](docs/design-brief-neon-geode.md) §7），目前只有規格（[docs/spec/titles/neon-geode.md](docs/spec/titles/neon-geode.md)、[engine §5.6、§11](docs/spec/engine.md)、[game-rules §9.2、§12.5](docs/spec/game-rules.md)），程式照 [驗收條件](../../docs/acceptance/s2-neon-geode.md) 分批交付，上正式站前要先過專利檢視（[D-2026-12-15-S2-01](../../docs/decisions/2026-12-15-S2-01.md) 決定 5）。第五款「霓虹蜂巢」`neon-hive`（路數加跨局收集條，暫名，見 [企劃書](docs/design-brief-neon-hive.md)）：規格在 [docs/spec/titles/neon-hive.md](docs/spec/titles/neon-hive.md)、[engine §5.8、§13](docs/spec/engine.md)、[game-rules §9.4、§12.7、§17](docs/spec/game-rules.md)，程式照 [驗收條件](../../docs/acceptance/c-neon-hive.md) 分批交付；只開預備環境，上正式站前要先過專利檢視（[D-2026-12-16-C-01](../../docs/decisions/2026-12-16-C-01.md) 決定 6）；營運統計的派彩與回本率見 [D-2026-12-16-C-02](../../docs/decisions/2026-12-16-C-02.md)。
- 規格：[docs/spec/game-rules.md](docs/spec/game-rules.md)（玩家規則、亂數、結算、斷線、前端）、[docs/spec/engine.md](docs/spec/engine.md)（資料格式、結構驗證、機制介面）、[docs/spec/titles/neon-orchard.md](docs/spec/titles/neon-orchard.md)（第一款數學）。
- 企劃書：[docs/design-brief.md](docs/design-brief.md)　路線圖：[docs/roadmap.md](docs/roadmap.md)　設計產物：[docs/design/](docs/design/)（主畫面三個方向的稿，等擁有者挑）
- 使用的 platform 模組（未就緒時用介面替身，PR 標記待遷移）：

| 模組 | 用途 |
|---|---|
| `platform/session` | 訪客登入與 token |
| `platform/sourcelimit` | 每來源上限：`/v1/ws` 的連線、訪客登入限流、演練登入的失敗次數（[game-rules §7、§16](docs/spec/game-rules.md)） |
| `platform/wsconn` | 伺服器連線：有界讀寫、限流、慢用戶端踢除 |
| `platform/web/net` | 用戶端連線：重連、連線狀態（正常、不穩、重連中、離線） |
| `platform/ledger` | 積分帳本與冪等結算；儲存用 MongoDB 轉接器 |
| `platform/fairness` | 計數器式 PRF、承諾與揭露 |
| `platform/web/ui-kit` | 設計符記、按鈕、聲明、連線面板、降級狀態 |
| `platform/opsmetrics` | 統計介面與用戶端回報 |
| `platform/runtime` | 觀測與優雅關機 |

## 憲法條文對應

第一欄只寫「第 N 條」：conformance 以這一欄比對第 1、2、3 條是否齊全。測試欄的每個反引號都是參照（見本檔開頭）。

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | 伺服器權威。用戶端訊息只有意圖（Hello、Spin、Ack、ActivateSeed、History），沒有任何可宣告結果的欄位；判獎、扣注、派彩只在伺服器的原子操作內（[game-rules §6、§11](docs/spec/game-rules.md)） | `TestMaliciousRequestsAreRejectedWithoutSideEffects`：TestMaliciousRequestsAreRejectedWithoutSideEffects（L3 惡意用戶端：偽造、重放、超限、格式錯的請求全數被拒，積分不變，其他玩家不受影響） |
| 第 2 條 | sim 是純函式。`games/slots/internal/sim` 與 `games/slots/internal/mech/...` 零 I/O、零時鐘、零 goroutine、零浮點、零全域可變狀態；`mech` 另允許 `math/big`（[engine §2](docs/spec/engine.md)） | `TestDeterminism`（同一組輸入算出同一個盤面與贏分；L1 以 -count=20 執行）、`scripts/check-sim-purity.sh`、`.golangci.yml`（sim-pure-slots） |
| 第 3 條 | 積分守恆、玩家餘額非負（莊家帳戶允許為負，出處是 [game-rules §6](docs/spec/game-rules.md) 莊家帳戶那一段的「PR #9 審查裁決」）、每局只結算一次（[game-rules §6](docs/spec/game-rules.md) 定理 1–3、§7）；每個版本的理論 RTP 等於宣告的精確分數（[neon-orchard §7、§8](docs/spec/titles/neon-orchard.md)）；CI 重新產生數學報告，與提交的不同就失敗 | `TestLedgerConservation`、`TestSettleOnceUnderDuplicateReorderAndRetry`、`TestRetriedSpinSettlesOnce`、`TestDeclaredRTPMatchesAnalytic`、`TestRTPExhaustive`、`TestRTPConvergence`：TestLedgerConservation（第 5 項，結算套件的性質測試，含玩家餘額非負）、TestSettleOnceUnderDuplicateReorderAndRetry（第 5 項，重複、亂序、並行送同一局號）、TestRetriedSpinSettlesOnce（第 6 項，L3 經真實連線重送）、TestDeclaredRTPMatchesAnalytic（第 2 項，載入時的 V12）、TestRTPExhaustive（第 3 項，全窮舉與解析式逐位相等）、TestRTPConvergence（第 3 項，蒙地卡羅）、games/slots/titles/neon-orchard/math-report.md（第 3、4 項，CI 重新產生後比對） |
| 第 4 條 | 協定只做向後相容變更。`slots.v1`（`proto/slots/v1/`）的語意照 [game-rules §11](docs/spec/game-rules.md)；`buf.yaml` 的模組是整個 `proto/`，建立後自動納入 `buf breaking` 與產生碼漂移檢查 | `make proto-check`：proto/slots/v1、make proto-check、make gen-check |
| 第 5 條 | 規格先於實作、數值只有一個來源。改行為先改規格與本規章；規則數值只在款式資料，載入時由機制算出的理論 RTP 必須與宣告值精確相等，否則拒絕啟動（[engine §4 的 V12、§8](docs/spec/engine.md)）。本遊戲沒有黃金重播，改由 [neon-orchard §11](docs/spec/titles/neon-orchard.md) 的測試向量與數學報告守住數值。動到 sim 要同時動到測試，由共用腳本檢查 | `TestDeclaredRTPMatchesAnalytic`、`TestNeonOrchardVectors`：TestDeclaredRTPMatchesAnalytic（第 2 項）、TestNeonOrchardVectors（第 2 項，§11 的三個承諾與八組測試向量）、games/slots/titles/neon-orchard/math-report.md（第 3 項） |
| 第 12 條 | 只有遊戲內積分。沒有儲值、購買、兌換、提領、轉讓；每個畫面有「純積分遊戲：無儲值、無兌換」聲明（[game-rules §12.3、§14](docs/spec/game-rules.md)）。GM 調整只在 GM 調整帳戶與一位玩家在一款的餘額之間，只經 GM 監聽（只收 GM 的服務憑證、正式環境不開、有單筆與每小時上限；[game-rules §6、§18](docs/spec/game-rules.md)） | `scripts/check-no-cashout.sh`；`games/slots/web/e2e/notice.spec.ts`（L4：主畫面、說明、紀錄與停止畫面都有聲明） |
| 第 13 條 | 遊戲之間互不依賴。只 import `platform/` 與自己的套件；`games/slots/internal` 靠 Go 的 internal 規則，協定產生碼 `gen/go/slots` 靠 depguard | `.golangci.yml`（games-isolation-slots） |
| 第 14 條 | 每款必備的門檻：本規章、[企劃書](docs/design-brief.md)、設計產物、第 1–3 條的測試、四種網路與斷線測試、UI 檢查、聲明、統計介面。還缺的項目登記在待補清單（裁決 D-2026-12-09-C-01），清單上還有老虎機就只能以試營運上架 | `scripts/check-game-conformance.sh`、`scripts/conformance-pending.tsv` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試或腳本 |
|---|---|---|---|
| 理論 RTP（neon-orchard） | `rtp96` = 24/25、`rtp94` = 47/50、`rtp92` = 23/25，精確分數 | [neon-orchard §7](docs/spec/titles/neon-orchard.md) | `TestDeclaredRTPMatchesAnalytic`、`TestRTPExhaustive`：games/slots/internal/engine：載入時解析式 RTP 與宣告值精確相等，否則拒絕載入（V12；第 2 項建、第 4 項接上資料）。games/slots/internal/mathreport：全窮舉 RTP 與解析式逐位相等（第 3 項） |
| 蒙地卡羅容許範圍 | `z = 5`；`(ΣX − n·RTP)² ≤ 25·n·Var`，命中頻率同法 | [neon-orchard §10](docs/spec/titles/neon-orchard.md) | `TestRTPConvergence`：games/slots/internal/mathreport：走真實開獎路徑（含拒絕取樣），固定種子清單加一個隨機種子，失敗時印出種子 |
| 低波動 | 變異數 ≤ 16 總押注²、命中頻率 ≥ 3/10、最大贏分 ≤ 500 總押注；三版都要成立 | [neon-orchard §9](docs/spec/titles/neon-orchard.md) | `TestNeonOrchardLowVolatility`：games/slots/internal/mathreport：三條門檻以精確分數比較 |
| 命中頻率、變異數、最大贏分、贏分分布 | neon-orchard §8 的精確值 | [neon-orchard §8](docs/spec/titles/neon-orchard.md) | `TestReportsUpToDate`：CI 重新產生 titles/neon-orchard/math-report.md 並 git diff --exit-code |
| 盤面與線 | 5 輪 × 3 列；10 條固定線 | [neon-orchard §1、§4](docs/spec/titles/neon-orchard.md) | `TestStructureRules`：games/slots/internal/engine：結構驗證 V2、V8 |
| 線注 | 1、2、5、10 積分；總押注 = 10 × 線注 | [neon-orchard §1](docs/spec/titles/neon-orchard.md)、[game-rules §3](docs/spec/game-rules.md) | `TestStructureRules`、`TestMaliciousRequestsAreRejectedWithoutSideEffects`：games/slots/internal/engine：V5（第 2 項）；伺服器拒絕不在選項內的線注（第 6 項） |
| 判獎 | `lines`，至少 3 連；Wild 連線與第一個非 Wild 的連線取大，同分記 Wild | [neon-orchard §5](docs/spec/titles/neon-orchard.md)、[engine §5.3](docs/spec/engine.md) | `TestLineEvaluation`、`TestCombosMatchBruteForce`：games/slots/internal/mech/lines：表格驅動，含 §5 的三個 Wild 開頭例子與同分例子 |
| 承諾、亂數與停點 | 承諾涵蓋 `server_seed` 與版本組合；`K`、PRF、`counter = nonce × 2^16 + draw`、拒絕取樣 | [game-rules §4](docs/spec/game-rules.md) | `TestNeonOrchardVectors`、`TestCommitCoversEveryInput`：games/slots/internal/sim：neon-orchard §11 的三個承諾與八組測試向量（三個版本、Wild 開頭、同分）；以可注入的亂數來源強制走到重抽與抽樣次數用完 |
| 版本雜湊 | neon-orchard §11.1 的三個值 | [engine §3.6](docs/spec/engine.md)、[neon-orchard §11.1](docs/spec/titles/neon-orchard.md) | `TestNeonOrchardVersionHash`：games/slots/internal/engine：標準文字與雜湊等於 §11.1（第 2 項）；資料檔算出的雜湊等於 §11.1（第 4 項） |
| 帳本不變量 | 玩家加各莊家帳戶的餘額加總 = 開戶發放的累計 + GM 調整的淨額；GM 調整帳戶 = −GM 調整的淨額；每局分錄加總為 0；玩家餘額恆 ≥ 0；莊家帳戶與 GM 調整帳戶允許為負 | [game-rules §6](docs/spec/game-rules.md) 定理 1、2 | `TestLedgerConservation`：結算套件 games/slots/internal/settle 的 L1 性質測試：記憶體儲存跑隨機操作序列（含 GM 調整的補發、扣回與重送），每一步斷言加總等於累計發放加 GM 淨額、每局分錄加總為 0、玩家餘額 ≥ 0；固定種子清單加隨機種子 |
| GM 調整 | 交易鍵 `gm/<key>` 只生效一次、重送回同一個結果，鍵整款遊戲一份、不分款式（同一個鍵送到另一款是衝突）；不認得的款式是內容不合規定、不留紀錄；判斷順序是沒有帳戶、超過 GM 上限、餘額不足、超過餘額上限，四種拒絕都是這個鍵的確定結果；扣回不得為負；調整後餘額上限 10^12（之後再怎麼贏，每一款都要十年以上才到得了前端的 2^53）；沒有帳戶不開戶；附註只有空白算沒寫；結果另外存、最多 10,000 個鍵，一小時內最多記 1,000 把新鍵（被拒的也算，到了不留紀錄、回不明），玩家被移出儲存再進來也不會重複生效；同時送很多筆、跨款式也不會突破上限；營運統計不計 | [game-rules §6](docs/spec/game-rules.md)「GM 調整」、§16 | `TestAdjustOrderAndFinality`、`TestAdjustUnknownTitle`、`TestAdjustInvalidLeavesNoRecord`、`TestAdjustSurvivesEviction`、`TestAdjustKeysBounded`、`TestAdjustKeyBudget`、`TestAdjustConcurrentAcrossTitles`（settle）；`TestAdjustCapLeavesRoomForWins`（app，讀已提交的數學報告）；`TestJournalSkipsAdjustments`（opsstats） |
| GM 監聽 | `platform/svclink` 的控制範圍：只收 `gm.<專案>.internal`，和統計監聽同一份憑據、各開一個監聽；有 `MR_GM_PORT`、而且 `MR_STAGE=next` 才開，`MR_STAGE=prod` 或沒設不開；款式在路徑裡（`/gm/v1/titles/{title}/adjust`、`/balance`），不認得的款式回 400 invalid；寫入的冪等鍵在標頭、本文只有 player、amount、note，和百家樂一字不差；上限單筆預設 100,000、每小時 1,000,000，天花板 1,000,000、10,000,000，超過不啟動；公開埠上 GM 的路徑（含 `/gm` 不帶斜線）是 404；回應只有代碼與數字；請求與回應和 GM 那一側讀同一份樣例；停機時最先關；調整後玩家重連與下一局看得到新餘額，其他款式不動 | [game-rules §18](docs/spec/game-rules.md) | `TestExamplesMatchHandler`、`TestAdjustResponses`、`TestMalformed`、`TestCapsWindow`、`TestCapsKeyWindow`、`TestCapsConfig`、`TestConcurrentCapThroughHandler`（gmapi）；`TestGMConfig`（config）；`TestRoutes`（api）；`TestServeOpensGMLink`、`TestGMLinkFailsFast`、`TestExpiredLinkOnlyExcusesExpiry`、`TestGMAdjustReachesPlay`、`TestNoGMLinkInProd`（app） |
| 每局只結算一次 | 同一（玩家、局號）最多一筆紀錄、一組分錄 | [game-rules §6](docs/spec/game-rules.md) 定理 3、§7 | `TestSettleOnceUnderDuplicateReorderAndRetry`、`TestTrimmedRoundIDsNeverSettleAgain`、`TestRetriedSpinSettlesOnce`：結算套件：重複、亂序、並行送同一局號，含紀錄已修剪的局（L1，第 5 項）；修剪掉的局號同參數、換線注重送都被拒（L1）；經真實連線重送（L3，第 6 項） |
| 限制值與時間 | [game-rules §16](docs/spec/game-rules.md) 整張表（同時連線、未確認的局、重算與重送次數、換種子速率、種子違規的冷卻、別處啟用的次數、確認版本更新的次數、送出過的局的筆數、版本切換頻率、筆數、轉動與確認中的時間） | [game-rules §16](docs/spec/game-rules.md) | `待建`（第 5、6、7 項）：伺服器端的邊界測試（第 5、6 項）；games/slots/web 以注入的時鐘驗證時間（第 7 項） |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 伺服器能影響結果的選擇（`server_seed` 與版本組合）在玩家選定該期 `client_seed` 之前固定，承諾涵蓋它們 | 定理 4 的前提 (a)；伺服器看了玩家種子之後換不了自己的種子或版本（[game-rules §4、§8](docs/spec/game-rules.md)） | `TestNeonOrchardVectors`、`TestCommitCoversEveryInput`：games/slots/internal/fair：承諾等於 neon-orchard §11 的三個值，涵蓋 server_seed、版本雜湊與 rules_version 的每一個位元。`TestActivateUsesTheCommittedSeedAndRevealsTheOld`、`TestActivateMismatch`、`TestRoundsCarryTheirEpoch`：結算套件：啟用的就是承諾的那一組，版本換了舊承諾被拒；種子期與每一局紀錄的版本組合等於待啟用種子建立時的。`games/slots/web/src/state/verify.test.ts`「同一期的局版本雜湊不同」：驗算第 1 步偵測被換掉的版本 |
| ActivateSeed 的期望承諾是目前的或保留中的待啟用種子時一定啟用，啟用出的種子期帶那個種子建立時的版本組合；兩者都不是才拒絕。拒絕時已啟用種子期、序號、待啟用承諾、版本計數都不變（同一個請求裡換掉過期待啟用種子的那一步除外），速率計數照 §8 第 1 步加一 | 公開過的承諾不作廢（定理 4 的不變量甲）；用戶端因此把 ActivateSeed 的不符一律當違規（[game-rules §8](docs/spec/game-rules.md) 第 4、5 步、§11.3） | `待建`（第 5 項）：結算套件的 L1 表格測試，三列：期望承諾是目前的待啟用種子、是保留中的（都啟用成功，種子期的版本組合是那個種子自己的，保留中的全部清掉；啟用的是保留中的時，目前的待啟用種子不變）、兩者都不是（回 SEED_COMMIT_MISMATCH，已啟用種子期、序號、待啟用承諾、版本計數與請求前相同，速率計數加一）。生效版本在同一個請求裡改變時，第三列另斷言待啟用種子換成生效版本的新種子、被換掉的列為保留中、版本計數加一，附帶的種子狀態已經是換過的。L1 性質測試：Hello、Spin、ActivateSeed、版本切換任意交錯之下，伺服器公開過、之後沒有啟用成功過的承諾，ActivateSeed 都成功 |
| 待啟用的種子只在生效中的版本組合改變時更換，換上的帶不同的版本組合，被換掉的保留到下一次啟用成功；伺服器看過的 `client_seed` 不配上另一個待啟用種子 | 堵住「看過玩家種子不滿意就換一個待啟用種子」（[game-rules §2.3](docs/spec/game-rules.md) 第 1 點、§8；定理 4 的不變量甲、乙） | 第一版（game-rules §2.4「§2.3 第 1 點的強制範圍」）：`games/slots/web/src/state/game.test.ts`「自訂玩家種子」：格式不對、這個瀏覽器送出過的、換種子紀錄、這一期與上一期的玩家種子（別處啟用的一期也算）都不送出、狀態不變，送出過的清單在送出的同一步寫入、只留最近 256 個；`games/slots/web/e2e/custom-seed.spec.ts`：重新整理後同一個自訂種子仍擋下。目標設計：`待建`（第 5、6、7 項）：結算套件：版本組合沒變時，Hello、Spin、ActivateSeed 任何路徑都不更換待啟用承諾；換上的待啟用種子版本組合與被換掉的不同，被換掉的列為保留中、下一次啟用成功時清掉；被拒的 ActivateSeed 計入每分鐘 5 次的上限；每則帶種子資料的回應（Welcome、SeedActivated、VersionChanged、SEED_COMMIT_MISMATCH 與 SEED_EXHAUSTED 的附帶資料）裡，待啟用種子與生效版本的版本組合相同（第 5 項）。games/slots/web 狀態層：ActivateSeed 收到 SEED_COMMIT_MISMATCH 就進入種子警示，不自動重試、冷卻中不顯示重試鈕，換種子紀錄記為已結束；伺服器之後換上新的待啟用種子，已經看過的 client_seed 不得配上它（第 7 項）。L3：假冒的伺服器對公開過的承諾回不符，用戶端停在種子警示、不送出任何 ActivateSeed（第 6 項） |
| 版本更新提示、種子資料一致、這個瀏覽器的種子期、冷卻中與確認的窗口中都由保存的值推出，不另外設定或清除；提示不擋旋轉 | 畫面與實際狀態不會脫鉤（[game-rules §2.1](docs/spec/game-rules.md)）；舊種子期照自己的版本續用（§10） | `待建`（第 7 項）：games/slots/web 狀態層：收到 Welcome、SeedActivated、VersionChanged 或附帶種子資料的拒絕之後，五個推出值恰好等於定義：這個瀏覽器的種子期 = 記憶體裡的已啟用種子期與核對過的種子期三項相同、而且核對過的種子期沒有標成違規結束（反例一列：記憶體裡的已啟用種子期等於標成違規結束的核對過的種子期，這個瀏覽器的種子期不存在、旋轉鍵停用、版本更新提示不成立；#56 第三輪審查必須修 5）；提示 = 這個瀏覽器的種子期存在、而且版本組合 ≠ 生效版本組合；種子資料一致 = 待啟用種子的版本組合 = 生效版本組合；冷卻中與確認的窗口中由注入的時鐘與 localStorage 裡的時間推出。提示成立時旋轉鍵可按，提示文字同時顯示兩個回報率 |
| 新的 ActivateSeed 只經一道關卡：冷卻中、種子資料不一致都不放行；版本更新提示成立時只有「確認版本更新」能送出，確認的窗口中（§16）連它也不放行；已送出請求的重送不經關卡 | 換到新版本（新的 RTP）之前，玩家一定先看到新的回報率；關卡放在唯一的出口，之後新增的入口也繞不過（GLI-19 v4.0 §6.6.2(c)(iii)；[game-rules §2.3](docs/spec/game-rules.md) 第 2 點、§12.1）。確認送出後到 SeedActivated 回來前提示仍成立，重送若也被擋，換種子永遠完成不了。確認的窗口限制伺服器反覆改變生效版本、引出玩家換種子的次數（定理 4 第四類） | `待建`（第 7 項）：games/slots/web 狀態層：提示成立時，除了「確認版本更新」以外的觸發都不送出 ActivateSeed（收到時不改狀態並計數），換種子的入口送出的是「確認版本更新」；提示不成立、要啟用的是新版本時（別處啟用之後換種子、種子警示的重試），換種子畫面與重試鈕顯示要啟用的那個版本的回報率；換種子紀錄是進行中時，確認中、重送與退避計時到的重送，以及 Welcome 第 1.2 步「還沒生效」的重送，在冷卻中、提示成立時都照樣送出同一個期望承諾與 client_seed。注入時鐘：確認版本更新放行後，一個窗口內確認鈕停用並顯示可以確認的時間，再按不送出、不進入種子警示、計數，提示照常顯示、旋轉照常可按；窗口過後確認鈕恢復；伺服器在窗口內反覆切換生效版本，每個窗口送出的確認不超過 1 個 |
| 換種子途中遇到版本切換，照送出的待啟用種子自己的版本啟用，啟用後提示成立 | [game-rules §8](docs/spec/game-rules.md) 第 5 步、§10 | `待建`（第 5、7 項）：結算套件：ActivateSeed 送出後切換版本，伺服器啟用期望承諾對應的保留中種子，種子期帶它的舊版本組合（第 5 項）。games/slots/web 狀態層：SeedActivated 帶回舊版本的種子期時，核對結果是啟用成功、提示出現、旋轉照常可按（第 7 項） |
| 種子資料不一致時不送出新的 ActivateSeed、不停在待機：送出前的關卡（第 1 項）與待機的不變式兩處接住 | 伺服器每則訊息之前先換掉過期的待啟用種子，不一致就代表伺服器違規（[game-rules §2.1](docs/spec/game-rules.md) 的不變式、§2.3 第 2 點、§8） | `待建`（第 7 項）：games/slots/web 狀態層，一張表格測試分兩部分。關卡：不經過待機的送出路徑，資料不一致時都進入種子警示、不送出，包括 Welcome 第 1.2 步的第一次進入、重試；提示成立時也一樣（這一項排在提示那一項之前）。不變式：轉移表每一列下一個狀態是待機的格子，加上在待機時收到 VersionChanged，注入不一致的資料，斷言進入種子警示、原因欄第一項是不一致。不打斷的對照列：在等待結果、呈現、換種子中時收到不一致的 VersionChanged，斷言狀態不變、這一局照常完成，回到待機那一刻才進入警示；Welcome 第 1.2 步「還沒生效」的重送照常送出。代價那一列：這個瀏覽器的種子期等於生效版本、Welcome 帶來不一致的資料，斷言直接進入警示、不能旋轉。之後收到的 VersionChanged 讓資料變一致、沒有提示、冷卻已過時，重試鈕出現 |
| 序號由用戶端自己數；數到 2^48 之後這一期不能再旋轉，要從換種子的入口換期 | 序號擋住旋轉，誠實的路徑不會收到序號用完的拒絕（[game-rules §2.1](docs/spec/game-rules.md) 的結算結果的核對、§12.1 條件 3；定理 4 的不變量丁） | `待建`（第 7 項）：games/slots/web 狀態層：n 等於 2^48 時，有版本更新提示，旋轉鍵旁顯示「這一期已經用完，請確認新的回報率」；沒有提示，顯示「這一期已經用完，請換種子」；兩列都斷言按旋轉不送出 Spin、換種子的入口可用 |
| 結算結果要通過核對：送出的局只認這一期、序號等於 n、線注等於送出時的結果，這一期上不認沒送出的局，放棄了的局不認任何結果；不通過就是違規，這一期不能再旋轉。序號只由用戶端自己數，伺服器的 `next_nonce` 只比對；它說用掉了序號 n，就要以同一局號重送拿回那一局。序號不連續與收到序號用完都是違規 | 序號照抄伺服器，伺服器謊報序號就能讓用戶端補抽；不比承諾，伺服器可以把局結算在自己挑的種子期上；不比局號，伺服器可以塞局消耗會中獎的序號；違規後還能旋轉，就可以每一局都做；不比線注，伺服器可以在會中獎的局改用小線注結算；接受只帶序號、不帶結果的「最後一局」，伺服器不結算也能說序號用掉了；刪掉被拒的局號，伺服器之後就能把它結算在自己挑的種子期上（#56 第一到三輪審查的反例；[game-rules §2.1](docs/spec/game-rules.md) 的結算結果的核對、§2.3 第 3 點；定理 4 的不變量乙、丁；D-2026-12-08-Z-05） | `待建`（第 6、7 項）：games/slots/web 狀態層表格測試：啟用成功時 next_nonce 不是 0，進入種子警示（序號不連續）、不寫核對過的種子期、換種子紀錄維持進行中；§2.1 結算結果的核對 5 列各一列（第 4 列分承諾不符、序號不符、線注不符、總押注不符與已放棄的局），斷言 n、送出過的局、呈現與否與原因；第 2 列先寫入 localStorage 再呈現；第 4、5 列之後這一期標成違規結束：重新整理後 Welcome 回報它仍進入種子警示、不送出 Spin，冷卻過後重試鈕出現，換成新的種子之後那一局照常補看；送出 Spin 之前（含重送）局號連同線注與期望承諾已在送出過的局裡，寫不進去就不送出；送出新的局號、清掉還沒有結果的待決的局時，那些局標成已放棄，之後收到它的結果判違規；Welcome 回報這一期時先核對 U 再比對 next_nonce：等於 n 照常，等於 n + 1 而且有待重送的局就以同一局號重送、只接受結果（收到不可重送的拒絕就違規），等於 n + 1 卻沒有待重送的局或其他值都違規；另一台裝置先補看並 Ack（Welcome 沒有 U、next_nonce = n + 1），重送拿回原結果、數進 n、不違規；假冒的伺服器回 n + 1 卻沒結算那一局，重送被結算在序號 n + 1 或被拒，都判違規（#56 第三輪審查必須修 1 的反例）；舊分頁帶著別的分頁已經數過的待決的局重新整理，不重送、不違規、清掉待決的局；同上但那一局已經被擠出送出過的局（別的分頁數過之後又玩了 64 局以上），也不重送、不違規（必須修 4 的反例）；補看結束、換種子成功之後要不要重送，都只照 game-rules §2.2 第 3 步；Spin 的 SEED_COMMIT_MISMATCH 附帶這一期而 next_nonce 不等於 n，違規、不重送；不是這個瀏覽器送出、也不在這一期上的局照常補看、n 不變；SEED_EXHAUSTED 不論附帶什麼，進入種子警示（伺服器回報序號用完）、不送出 ActivateSeed、待決的局清掉。§7 斷線表每一列各加「兩個分頁先後開啟」一列，斷言誠實的伺服器不被判違規（第 7 項）。L3：假冒的伺服器謊報 next_nonce、重放上一個序號的結果、把送出的局結算在自己挑的種子期上、在這一期塞進沒送出的局、用比送出的小的線注結算中獎的局、說序號用掉了卻拿不出那一局、結算已放棄的局、回假的序號用完，用戶端都進入種子警示、不送出 ActivateSeed（第 6 項） |
| 進入種子警示後，冷卻時間內（§16）這個瀏覽器不送出新的 `client_seed`；違規紀錄存在 localStorage，啟用成功不清除；違規時間只在沒有紀錄、或這筆紀錄之後關卡放行過時寫成現在 | 違規之後用戶端不自動、也不立刻替伺服器補抽（定理 4 的不變量丙；[game-rules §2.3](docs/spec/game-rules.md) 第 2、5 點） | `待建`（第 6、7 項）：games/slots/web 狀態層，注入時鐘：進入種子警示後、冷卻時間（§16）內，要求換種子、確認版本更新、Welcome 第 1.2 步的第一次進入，全部不送出 ActivateSeed，重新整理與重新連線前後都一樣，重試鈕不顯示、顯示冷卻結束的時間；冷卻中仍可在這個瀏覽器的種子期上旋轉（標成違規結束的除外）；冷卻結束後重試鈕出現（沒有提示、種子資料一致），按下只送出一個新的 client_seed，再違規就再等一個冷卻時間；同頁違規後重新整理，違規時間不變；這筆紀錄之後關卡沒有放行過時，再遇到同一個或另一個違規，違規時間都不變、只更新原因與證據，放行過之後的違規才把時間寫成現在（換種子紀錄的送出時間等於違規時間時當作放行過）；Welcome 說沒有已啟用種子期時，這個瀏覽器沒有任何紀錄才自動送出，有已結束的換種子紀錄就進入種子警示（第 7 項）。L3：假冒的伺服器五種劇本（反覆回假的序號用完、改寫玩家種子、對公開過的承諾回不符、說種子期不存在、反覆切斷連線），注入時鐘；假冒的伺服器在每次重試後重做同一個違規。兩者都從送出第一個 client_seed 的那一刻起算（含它）、不含終點：一個冷卻時間內送出的不同 client_seed 不超過 1 個，三個冷卻時間內不超過 3 個（第 6 項） |
| 種子警示的出路由冷卻、版本更新提示、種子資料一致三項推出，落在五格之一：冷卻中顯示冷卻結束的時間；冷卻已過時，提示不成立而且一致才有重試鈕，提示成立而且一致顯示「確認新回報率」，不一致顯示「稍後重新整理」 | 出路之外沒有別的按鈕，選錯句子會卡住玩家；不一致時叫玩家再確認新的回報率，確認一定會被關卡擋回同一個警示，那句出路是假的；重試鈕顯示要啟用的版本的回報率，玩家不會沒看到新的回報率就換到新版本（[game-rules §2.3](docs/spec/game-rules.md) 第 5 點、§10） | `待建`（第 7 項）：games/slots/web 狀態層：表格測試，五格各一列，斷言重試鈕與出路文字；重試鈕上的回報率是要啟用的待啟用種子的版本。玩家種子被改寫（已啟用承諾等於期望承諾或核對過的種子期、玩家種子不同）：換種子紀錄進行中（SeedActivated 帶來）、已結束（Welcome 帶來）與 Spin 的 SEED_COMMIT_MISMATCH 附帶的種子狀態三種入口各一列，斷言進入種子警示，顯示原因、承諾與兩邊的玩家種子，冷卻中沒有重試鈕、顯示冷卻結束時間；冷卻結束並重新整理後出現重試鈕，按下送出新的 client_seed。Welcome 第 1.2 步的核對結果是違規時，斷言待啟用種子與生效版本照 Welcome 更新、已啟用種子期不寫進記憶體，第 2 到 4 步不做（未確認的局不呈現、待決的局不重送） |
| 這個瀏覽器只在自己啟用並核對過的種子期上送出 Spin；同一條連線上出現不是自己啟用的種子期就是違規；別處啟用的種子期不能旋轉；判成別處啟用的當下清掉核對過的種子期與序號，伺服器之後再回報原本那一期也不能旋轉；別處啟用的次數有上限，兩個時機各記一筆 | 伺服器不得自行設定或修改玩家種子（GLI-19 v4.0 §5.5.3(b)(i)）；核對只看 localStorage 裡核對過的種子期，結果不因入口或有沒有重新整理而不同（[game-rules §2.3](docs/spec/game-rules.md) 第 3 點、§12.1 條件 3；定理 4 的不變量乙、丁） | 第一版（舊版核對，game-rules §2.4）：`games/slots/web/src/state/game.test.ts`：「SeedActivated 帶回的玩家種子／版本組合和送出的不同」「同一頁重連／重新整理，Welcome 帶回的種子期玩家種子／版本組合和送出的不同」「紀錄是已啟用時重新整理，同一期的玩家種子卻變了」都停在種子警示、不送出、不能轉；「第一次進場，同一頁重連／重新整理後帶回另一期」停在種子警示（種子期不一致），不當成別處啟用（[D-2026-12-09-C-05](../../docs/decisions/2026-12-09-C-05.md)）；「結果玩家種子不是這一期的」「結果序號跳號」停在種子警示、不確認。Spin 被拒附帶的種子狀態第一版不讀，一律停在種子警示（game-rules §2.4）。目標設計：`待建`（第 6、7 項）：games/slots/web 狀態層：§2.3 第 3 點核對表的 13 列各一列表格測試。誠實伺服器的重複回應不算違規：同一局的兩個重送交錯（第二個回覆晚到、附帶的種子期等於這一期、承諾等於已更新的期望承諾），以及換種子成功後馬上再換、前一個請求的重複 SeedActivated 在換種子中到達，斷言整則忽略、不進入種子警示、不停止計時、不更新記住的值。另有明確案例：Welcome 帶來的已啟用種子期對核對過的種子期，三項相同可以旋轉；承諾相同而玩家種子或版本組合不同，進入種子警示；承諾不同，回待機但不能旋轉，旋轉鍵旁顯示「這一期不是在這個瀏覽器啟用的」那一句、換種子入口可用；這個瀏覽器沒有核對過的種子期而伺服器有，結果和承諾不同的那一例相同。同一條連線上，Spin 的 SEED_COMMIT_MISMATCH 附帶承諾不同的已啟用種子期：進入種子警示，不更新期望承諾、不重送。送出新的 ActivateSeed 之後重新整理，Welcome 回報舊種子期同一個承諾、不同的玩家種子：進入種子警示。換種子紀錄的結束方式（啟用成功、別處啟用、ActivateSeed 被拒）不改變同一個伺服器回報的核對結果。判成別處啟用時，核對過的種子期與 n 清掉、原本那一期移到上一個核對過的種子期，之後 Welcome 再回報原本那一期，結果仍是別處啟用、不能旋轉。注入時鐘：別處啟用結束掉進行中的換種子紀錄記一筆，在別處啟用的狀態下送出 ActivateSeed 記一筆，沒有進行中的紀錄時再收到別處啟用不記；同一個窗口（§16）內已有上限筆數、而這個瀏覽器有核對過的種子期或進行中的換種子紀錄時，再遇到別處啟用，進入種子警示（別處啟用過於頻繁）、核對過的種子期不清；兩者都沒有時仍是別處啟用，反覆重新連線都不違規。兩台裝置搶同一個待啟用種子，輸的那台是違規：Welcome 回報期望的承諾而玩家種子不同（第 2 列），或 ActivateSeed 被拒（第 4 點）。PR #48 第五、六輪審查的反例各一列，斷言違規的那一期不會被旋轉。驗算面板：同一個種子期裡有兩局的 client_seed 不同，或和這個瀏覽器紀錄的玩家種子不同（換種子之後由上一個核對過的種子期提供），驗算顯示不符（第 7 項）。L3：假冒的伺服器切斷連線後回報一個自選玩家種子的種子期，用戶端不在那一期上送出任何 Spin（第 6 項） |
| 種子期內版本組合固定；版本切換之後，舊的種子期照自己的版本續用 | 不能逐局切換版本，也不能用切換截斷種子期（[game-rules §10](docs/spec/game-rules.md)；定理 4 的不變量甲） | `待建`（第 5 項）：現有的 TestVersionChangeNeedsANewEpoch 釘的是舊版的截斷（舊種子期收到 VERSION_CHANGED），照目標改伺服器時一起改（game-rules §2.4）。結算套件：切換版本後，舊種子期的 Spin 照舊版本結算、序號不斷；L1 性質測試：在任意時間點插入任意次版本切換，舊種子期的結果序列與沒有切換時逐局相同，序號 0…n−1 連續，全部通過驗算；同一個請求裡換掉的待啟用種子在拒絕後仍保留（§11.3 的唯一例外） |
| 同一種子期的序號從 0 起連續、不跳號（含並行衝突與換種子交錯） | 能跳號就能看了結果再決定用不用（GLI-19 v4.0 §5.5.3(c)） | `TestNoncesAreContiguousPerEpoch`：結算套件：Spin 與 Spin、Spin 與 ActivateSeed 反覆交錯後，每個種子期的序號仍是 0…n−1，所有局都通過驗算 |
| 每（玩家、款式）最多 1 局未確認 | [game-rules §6](docs/spec/game-rules.md) 不變量 5 | `TestAtMostOneUnackedRound`：結算套件：並行與重送下的性質測試 |
| 拒絕的檢查有固定順序；已結算的局號在任何狀況下重送都拿回原結果 | 用戶端要能依錯誤碼決定重送或放棄（[game-rules §6](docs/spec/game-rules.md)） | `TestRejectionOrder`、`TestRetriedSpinSettlesOnce`：結算套件：每種條件組合對應唯一錯誤碼的表格測試（第 5 項）；L3：已結算的局在每種拒絕條件下重送，都回原結果、餘額不變（第 6 項） |
| 局紀錄寫入後位元組不變；確認另記為 Ack 紀錄 | 只增不改；驗算要依紀錄的 `rules_version` 取規則（[game-rules §9](docs/spec/game-rules.md)） | `TestAtMostOneUnackedRound`：結算套件：確認前後同一局的紀錄完全相同，只多一筆已確認；重複確認忽略 |
| 用戶端局的狀態機：事件是封閉清單，每個（狀態、事件）都有唯一的下一個狀態，未列出的忽略並計數 | [game-rules §2](docs/spec/game-rules.md) | `待建`（第 7 項）：games/slots/web 狀態層：全部狀態 × 全部事件的表格測試，每格斷言唯一的下一個狀態，未列出的組合斷言為不改狀態且計數；另有明確案例：SEED_EXHAUSTED 一律進入種子警示、UNAVAILABLE 與 RATE_LIMITED 用完次數後要求重建連線、換種子中逾時與 UNAVAILABLE 都有出口、UNSEEN_RESULTS 帶回已呈現的局時只送 Ack、冷卻結束計時到不改狀態；VersionChanged 附帶的資料一致時版本更新提示出現、旋轉照常可按，不一致時照「種子資料不一致」那一列 |
| 同一玩家、同一款式同時只有一條連線 | 避免兩個分頁各自補看與換種子（[game-rules §7](docs/spec/game-rules.md)） | `TestSessionReplaced`：L3：第二條連線建立後，第一條以 SESSION_REPLACED 關閉。`TestReplacedWelcomeWaitsForStartedSpin`：L3：第一條已經開始結算的那一局做完，第二條的 Welcome 才讀狀態（帶回那一局與局後的餘額），排在後面、還沒開始處理的請求丟掉；`TestReplacedDropsLaterRequests`：L3：Welcome 之後第一條才送的 Spin 與 ActivateSeed 不生效；`TestHiveWelcomeAfterOldSpinSettles`：L3：有收集條的款式，Welcome 的收集條是那一局的局後（#284，[L-1605](../../docs/lessons/L-1605.md)） |
| 同一來源同時開太多連線，或一個區塊灌大量不送 Hello 的連線 | 每個來源的連線（16 條）、完成握手的來源數與還沒完成握手的連線都有上限，連線總數最多 1,024 + 128 × 16 = 3,072 條，超量在升級之前回 429／503，還沒完成握手的滿了擠掉最舊的；訪客登入與演練登入的失敗次數以同一種來源為鍵，IPv6 換位址繞不過（[game-rules §7、§16](docs/spec/game-rules.md)，`platform/sourcelimit`，#114 P-01） | `TestConnLimits`、`TestConnLimitsKeepMemoryBound`、`TestWSGoesThroughSourceLimit`、`TestWSPerSourceRejectedBeforeUpgrade`、`TestGuestLimitIPv6Keyed64`、`TestDrillFailsIPv6Keyed64`、`TestSourceLimitsRejectBadConfig`、`TestSourceLimitsReport`、`TestSourceLimitWithLiveConnections`：設定的表格測試；api 單元測試；L3 經受信任的代理、在連線還活著時量 |
| 局號以玩家為範圍 | 別人送出同一個局號只會開自己的新局，拿不到別人的結果 | `TestRoundIDIsScopedToPlayer`：結算套件：兩個玩家用同一個局號各得一筆紀錄 |
| 結果與網路無關 | 同一局號重送只會拿到同一個結果（GLI-19 v4.0 §6.7.2） | `TestRetriedSpinSettlesOnce`：L3：結算後斷線、重連、重送同一局號，結果與餘額不變 |
| 顯示的盤面就是停點算出的盤面 | 不得把輸的結果換成另一個輸的盤面（GLI-19 v4.0 §6.6.2(e)） | `TestWindowComesFromStops`：games/slots/internal/sim：盤面只由停點與輪帶算出（第 2 項）；L4 比對畫面盤面與伺服器紀錄（第 9 項） |
| 停輪節奏與結果無關 | 不製造「差一格」的演出（GLI-19 v4.0 §6.7.1(a)(iii)） | `games/slots/web/src/ui/reels.test.ts`：同一個開始時間與到達時間下，三種結果（沒中、大獎、前兩輪是 7 第三輪差一格）每一輪停下的時刻與全部停好的時刻完全相同；到達早於與晚於最短轉動時間、減少動態效果開與關各一列 |
| 贏分大於 0 但小於總押注時呈現為「回收」，不用中獎演出 | 不把淨輸呈現成贏 | `games/slots/web/src/ui/copy.test.ts`「結果呈現」：表格驅動，贏分 0、大於 0 小於總押注、等於總押注、大獎門檻各一列，補看的局另列；斷言贏分欄標籤、念出的那一句、演不演中獎與大獎；畫面層只照這個函式畫 |
| 引擎內沒有依款式名稱或 id 的分支 | 新款只加資料與機制 | `TestNoTitleSpecificCode`：腳本：在 games/slots/internal/ 的非測試檔搜尋各款式、版本與符號的 id（整個詞比對），出現即失敗；建立後接進 L0 |
| 每個上架版本的版本雜湊都有對應的數學複核紀錄 | 改了資料沒複核不能上線；複核沒通過只能以試營運上線（[D-2026-12-10-Z-02](../../docs/decisions/2026-12-10-Z-02.md)） | `待建`（第 3 項）：conformance：docs/math-review/ 裡找得到每個上架版本的雜湊（本遊戲在第 3 項提出，專案擁有者接進 conformance） |
| 已出現在局紀錄的版本資料不刪、不改 | 驗算要能取回當時的資料 | `TestVersionsArePinned`：引擎：資料檔裡每一款的每一個版本都登記在釘選表、雜湊相同，登記過的都還載入得到；新款或新版本沒登記、改了資料、刪了版本都失敗 |
| 第一款每輪相鄰兩格（含頭尾）符號不同；Wild 在每輪的位置讓同一輪的視窗裡最多一個 | 相鄰不同讓同一輪的視窗裡同一符號最多兩次；Wild 最多一個靠的是位置：第 1–4 輪各一個，第 5 輪兩個相距 14 格（[neon-orchard §6.2](docs/spec/titles/neon-orchard.md)） | `TestNeonOrchardReels`：第一款資料的測試：三個版本每一輪相鄰兩格（含頭尾）不同，每一輪任何連續 3 格（含頭尾）裡 W 最多一個 |
| 惡意與格式錯誤的請求全數被拒，積分不變，其他玩家不受影響 | 憲法第 1 條、驗收條件 B7 | `TestMaliciousRequestsAreRejectedWithoutSideEffects`：L3 惡意用戶端 |
| 款式只在資料檔 `stages` 列的部署環境開放：沒寫只開預備環境；伺服器沒拿到環境（`MR_STAGE`）當正式環境；大廳只放正式環境開放的款式 | 新款式先上預備站，上正式站要等擁有者（[D-2026-12-15-S2-01](../../docs/decisions/2026-12-15-S2-01.md) 決定 4；第三到五款 2026-12-16 上正式站，[D-2026-12-16-Z-01](../../docs/decisions/2026-12-16-Z-01.md)）；部署包漏給環境時寧可少開（[engine §3.2](docs/spec/engine.md)） | `TestStagesRule`、`TestCatalogOpenIn`、`TestShippedTitleStages`、`TestLobbyListsOnlyProdTitles`：引擎；`TestLoadStage`：設定；`TestTitlesOpenOnlyInTheirStages`：L3，正式環境送只開預備環境的款式 id（測試款式）被拒、不開結算；`TestShippedTitlesEnterInEveryStage`：L3，內建五款在三種環境都進得去 |

## 營運統計

介面以 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) 為準；老虎機的對應與待遷移項目在 [game-rules §17](docs/spec/game-rules.md)，限制值在 §16。

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 統計端點只在統計監聽，要營運金鑰（目前與上一把）；公開埠上 `/arcadeops` 底下一律 404 | SPEC §2；後台以外的人連端點在不在都看不出來 | `TestArcadeopsPathsAreNotOnThePublicPort`、`TestStatsEndpointsAreNotOnThePublicPort`、`TestStatsLink`：L3 經真的 svclink 監聽，金鑰缺少與錯誤都是 401、上一把也收；金鑰比對本身由 platform/opsmetrics 的外殼負責，在它自己的測試裡 |
| 統計監聽走 platform/svclink：雙向憑證只收同專案的營運後台、營運後台範圍；綁在自己在 edge 網段的位址；埠、edge 網段、專案、位子與營運金鑰缺一或寫錯就不啟動，憑據讀不到、不是本款的、找不到 edge 位址也不啟動 | ADR-0006：統計只給營運後台看，設錯時寧可不啟動，不帶著打不通或對外的統計跑 | `TestLoadStatsAndDrill`、`TestStatsLink`、`TestServeOpensStatsLink`、`TestStatsLinkFailsFast`：設定的表格測試；L3 經真的監聽：別的身分、別的專案、別把 CA 簽的憑證握手就失敗 |
| 上一列的例外只有一種：憑據其他都對、只是過期，照常收玩家，統計與 GM 監聽都不開，記一筆 Error；過期又有別處不對、還沒生效的照舊不啟動 | 憑據 90 天到期，過期只會在之後某次重啟才碰到，不該把玩家擋在外面；設錯的在部署當下就會發現（[game-rules §17](docs/spec/game-rules.md)） | `TestExpiredLinkStillServesPlayers`、`TestExpiredLinkOnlyExcusesExpiry`：L3，真的 listener，玩家登入並轉一局 |
| 營運後台只看得到演練 bot：不帶 `player_kind = BOT` 是 403；空演練編號（真人）的紀錄在累加與列數上限之前排除 | SPEC §2 營運後台範圍：真人的數字不給後台；排除放在上限之前，真人再多也不會讓 bot 的查詢超過列數 | `TestBackofficeExcludesEmptyDrill`、`TestBackofficeExclusionComesBeforeRowLimit`、`TestStatsLink` |
| 本文、並行、範圍與列數的上限照 SPEC §2、§3；範圍兩端限在 0 到 2^53 毫秒，先限住再相減 | 後台查詢不拖垮遊戲；不受信任的整數先運算再比較，溢位就繞過上限 | `TestQueryRejectsBadShapes`、`TestQueryRejectsTooManyRows`；本文與並行的上限由 platform/opsmetrics 的外殼負責，在它自己的測試裡 |
| bot 自己記的押注與派彩，等於依（bot、演練、族群）查到的統計，逐位相等 | 驗收 07 F2：統計要能和 bot 總帳逐筆對得上 | `TestBotTotalsMatchTheStats`：L3：多個演練、族群與真人同時玩，每種過濾都比對；帳本那一側也相等、沒有重複結算 |
| 統計紀錄不跟著儲存修剪舊局、移除玩家 | 記憶體儲存會修剪，統計不能因此少算 | `TestStatsSurviveTrimAndEviction`、`TestMemoryHandsEveryWriteToTheJournal`、`TestMemoryHandsNothingWhenTheWriteFails` |
| 重複結算與帳本對帳照 SPEC §6.2、§6.3 計算 | 後台靠這兩組數字發現重複派彩與漏寫分錄 | `TestDuplicateSettlements`、`TestLedgerReconciliation` |
| 回應不帶玩家編號、局號或任何可回推玩家的資料；統計紀錄只存玩家編號的雜湊 | SPEC §1：不洩漏玩家識別資訊 | `TestResponsesCarryNoPlayerOrRoundIDs` |
| 演練身分只由伺服器簽發：演練登入要演練憑證，失敗不分原因一律 404 並計入上限，到了上限也是 404；bot 只把演練憑證送到 https 或本機；訪客永遠是真人 | 真人不能把自己標成 bot 躲出統計；沒有憑證的人探不出端點 | `TestDrillLogin`、`TestDrillLoginLimitHoldsUnderConcurrency`（同時送來的錯憑證也不超過上限）、`TestPlayWithDrillLogin`、`TestGuestsAreHuman`、`TestRingAcceptsCurrentAndPrevious` |
| 演練與真人不同房：老虎機是單人，一局只有一位玩家，沒有房間、排隊與座位，「房」就是那位玩家自己的帳戶與局紀錄。演練 bot 與真人同時在同一款轉、用相同的局號，各自的局紀錄只有自己的局、分錄只動自己與莊家的帳戶、餘額只由自己的局決定 | 營運後台逐款開放的前提（platform/opsmetrics/SPEC.md §9、§11）：演練的列混進真人的局就不能公開；後台打開這款時讀這一行 | `TestDrillNeverMeetsHumans` |
| 演練的流量不動真人的帳戶與統計：儲存到上限時先移除演練 bot，演練 bot 的寫入不會把真人移出；一次部署的演練最多用掉統計紀錄上限的二十分之一。部署後每個演練 bot 把每一款各轉 20 局 | 被移出儲存的真人積分與紀錄歸零；統計紀錄滿了完整界線歸零，公開頁就沒有數字；少玩一款，營運後台就有一款是空的 | `TestDrillNeverEvictsHumans`、`TestDrillFitsItsBudgets`、`TestDrillPlaysEveryTitle`；L3 `TestDrillRunCoversEveryTitleAndLeavesHumansAlone`：照部署後腳本的參數跑一輪，真人同時在玩 |
| 理論 RTP 取款式資料，σ² 取已提交的數學報告，以版本雜湊對到版本 | 數值只有一個來源（憲法第 5 條） | `TestVariancesComeFromTheMathReport`、`TestDescribeMatchesTitleData` |
| 統計紀錄在上限內，到了整塊丟掉最舊的，並在來源說明寫明；一次寫入（一局與它的分錄）一定在同一塊 | 記憶體預算（容器 GOMEMLIMIT 96 MiB，紀錄占 13 MiB 以內）；丟塊拆開一局會讓對帳出現假差額 | `TestJournalFitsItsBudget`、`TestJournalDropsTheOldestChunk` |
| 完整界線：記憶體儲存，界線只對單一執行個體成立，重啟從零重算（SPEC §4 記憶體儲存的過渡規則）。結算一局前向統計紀錄取時刻並占住到寫完；界線停在最早還沒寫完的局之前、和資料同一個讀取點、同一次啟動不倒退，局的時刻不早於回報過的界線；丟過紀錄就回 0。待遷移：落庫之後跨重啟成立 | 後台把界線之前的桶當成不會再變的數字；記憶體儲存重啟就沒有資料，只能在一次啟動之內保證 | `TestCompleteUntil`、`TestCompleteUntilStopsAtTheEarliestHeldSpin`、`TestNoCompleteUntilAfterDrop`、`TestSpinStampsAndHoldsUntilWritten`：四條性質各附一個會被抓到的錯誤實作；L3 `TestBotTotalsMatchTheStats` 查得到非 0 的界線 |

## 弱網路門檻

四種網路條件照驗收條件：基準；輕度（80 ms、0.5% 掉包）；中等（150 ms、抖動 30 ms、2%）；惡劣（300 ms、抖動 80 ms、3%）。用 `tools/netsim` 的共用套件。
名詞：**去同步**是畫面上的餘額或盤面與伺服器紀錄不同；**輸入遺失**是按下旋轉後，既沒有對應的結算、也沒有看到拒絕原因。
「按下到停輪」的門檻是暫定值【推論：最短轉動 1.0 秒加上各條件的來回延遲與重傳】，第 9 項實測後改成實測依據並在 PR 說明。

| 網路條件 | 指標 | 門檻 | 測試 |
|---|---|---|---|
| 四種 | 去同步 | 0 | `待建`（第 9 項）：L4 弱網路套件 |
| 四種 | 輸入遺失；重複結算 | 0；0 | `待建`（第 9 項）：L4 弱網路套件，對照伺服器局紀錄 |
| 基準、輕度 | 按下到第 1 輪停下，p95 | ≤ 1.3 秒（暫定） | `待建`（第 9 項）：L4 弱網路套件 |
| 中等 | 誤判重連 | 0 | `待建`（第 9 項）：L4 弱網路套件 |
| 中等 | 按下到第 1 輪停下，p95 | ≤ 1.5 秒（暫定） | `待建`（第 9 項）：L4 弱網路套件 |
| 惡劣 | 出現「連線失敗」 | 0 | `待建`（第 9 項）：L4 弱網路套件 |
| 惡劣 | 降級提示 | 連線不穩時顯示提示並停用旋轉鍵；進行中的那一局照常完成 | `待建`（第 9 項）：L4 弱網路套件 |
| 惡劣 | 按下到第 1 輪停下，p95 | ≤ 2.5 秒（暫定） | `待建`（第 9 項）：L4 弱網路套件 |
| 斷線 5 秒後恢復 | 網路恢復到畫面繼續，p95 | ≤ 2 秒 | `待建`（第 9 項）：L4 弱網路套件 |

## 斷線時的行為

完整規則在 [game-rules §7](docs/spec/game-rules.md)。伺服器端的局是原子的，「中斷的局」只有「已結算、結果還沒讓玩家看到」一種。

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| 按下旋轉、請求還沒送出或還沒到伺服器 | 沒有這一局 | 用同一局號重送，照常結算並呈現 | `待建`（第 9 項）：L4 |
| 已結算、結果還沒送達 | 有這一局，未確認 | 重連後直接呈現這一局，標示「斷線期間完成的局」；餘額已含這一局 | `TestRetriedSpinSettlesOnce`：L3（第 6 項）、L4（第 9 項） |
| 結果已送達、停輪或演出中 | 有這一局，未確認 | 演出照常完成；重連後補送確認 | `待建`（第 9 項）：L4 |
| 重新整理或關分頁再開 | 同上兩列之一 | 以「上一局結果」呈現未確認的局；已呈現過的不重播 | `待建`（第 9 項）：L4 |
| 伺服器重啟或換版排空 | 要嘛已結算、要嘛沒有 | 同上；排空期間的新請求收到「維護中」，積分不變 | `TestShutdown`：L3 |
| 網路不穩或重連中 | 不受影響 | 旋轉鍵停用並寫出原因；恢復後才能開新局 | `待建`（第 9 項）：L4 |
| 換種子的請求送出後 | 換種子是冪等的：要嘛已生效、要嘛沒有 | 重連後依 Welcome 判斷是否已生效（game-rules §2.2 第 1.2 步）：已生效就核對玩家種子，揭露的舊伺服器種子到紀錄頁看；沒生效就重送同一個請求，期間待啟用種子被換掉也照樣啟用（被換掉的保留到下一次啟用成功，game-rules §8） | `待建`（第 6 項）：L3 |
| 在別的分頁或裝置開啟同一款 | 舊連線以 `SESSION_REPLACED` 關閉 | 舊分頁顯示「已在其他地方開啟」；新分頁看得到舊分頁已結算的局 | `TestSessionReplaced`：L3（第 6 項）、L4（第 9 項） |

## UI 門檻

編號對應 UI 驗收條件 U1–U16（驗收條件併入 `docs/acceptance/` 後以那裡為準）。

| 項目 | 門檻 | 測試 |
|---|---|---|
| U1 視窗尺寸 | 手機橫向 844×390、915×412；平板 1024×768；桌機 1280×720、1920×1080；截圖比對容許差異 1% | `待建`（第 7、9 項）：Playwright 截圖基準 |
| U2 重疊 | 帶測試標記的互動元件兩兩不重疊、不被遮住、不超出畫面 | `待建`（第 9 項）：Playwright 外框交集檢查 |
| U3 觸控目標 | 旋轉、線注、說明、紀錄等按鈕不小於 44×44 | `待建`（第 9 項）：Playwright 量測 |
| U4 字級 | 手機尺寸下數字與主要文字不小於 12 CSS 像素；畫布內文字依縮放換算 | `待建`（第 9 項）：腳本 |
| U5 對比 | 一般文字 ≥ 4.5:1；大字與圖形 ≥ 3:1 | `待建`（第 9 項）：axe；畫布內文字以符記計算 |
| U6 鍵盤 | 空白鍵或 Enter 可旋轉；焦點順序：線注、旋轉、說明、紀錄；焦點可見、不困住 | `待建`（第 9 項）：Playwright 鍵盤走訪加 axe |
| U7 減少動態 | 不播放轉動模糊，改為「轉動中」指示，結果以淡入呈現（時間見 game-rules §16） | `待建`（第 9 項）：Playwright 模擬該設定並截圖 |
| U8 狀態 | [企劃書 §6](docs/design-brief.md) 表中每個畫面的每個狀態都有設計稿與截圖基準；主畫面的狀態由 [game-rules §2.1、§12.1](docs/spec/game-rules.md) 導出 | `待建`（第 9 項）：每個狀態一張截圖基準；conformance 檢查清單齊全 |
| U9 符記 | 不寫死色碼與尺寸 | `待建`（第 7 項）：lint 或腳本 |
| U10 共用元件 | 連線面板、聲明、按鈕用 `platform/web/ui-kit`，不另做 | `待建`（第 7 項）：共用元件只有一份截圖基準 |
| U11 首次載入 | 首次載入 JS gzip 合計 ≤ 240,000 B；首屏圖集與字型 ≤ 300 KB gzip（兩者都是暫定值，沿用搶記憶體的預算與量法） | `待建`（第 7 項）：建置檢查，比照 scripts/check-bundle-size.mjs；L6 |
| U12 影格時間 | 轉輪動畫期間 p95 ≤ 20 ms（Chromium、1280×720、CPU 降速 4 倍；暫定，第 7 項實測後改） | `待建`（第 9 項）：Playwright 加效能追蹤 |
| U13 素材 | 尺寸、透明背景、風格一致、可辨識、無品牌 | `待建`（第 7 項，素材進來時）：asset-reviewer 清單 |
| U14 弱網路 | 四種網路條件下畫面可操作，降級狀態正確出現；換種子遇到 `RATE_LIMITED` 時等待後重送同一個請求，不卡住 | `待建`（第 9 項）：L4 弱網路套件 |
| U15 聲明 | 每個畫面都有「純積分遊戲：無儲值、無兌換」 | `待建`（第 9 項）：L4 |
| U16 與設計稿一致 | 實作截圖對照 Design 產物，差異都有理由 | `待建`（第 7 項）：design-reviewer 對照設計稿 |

## 數學複核紀錄

- 狀態：**待複核**。第一款的賠付表、輪帶、RTP 與測試向量已重算相符（[docs/fable-queue.md](../../docs/fable-queue.md) 的 FQ-002）；種子期的兩項必須修還沒解（issue #29）。
- 複核通過前只能以試營運上架（裁決 [D-2026-12-09-C-01](../../docs/decisions/2026-12-09-C-01.md)；2026-12-10 擁有者決定放寬為試營運，[D-2026-12-10-Z-02](../../docs/decisions/2026-12-10-Z-02.md)），頁面與文件也不得寫「伺服器不能挑選結果」或「已通過數學複核」。
- 對象：[neon-orchard.md](docs/spec/titles/neon-orchard.md) 全文，加上 [game-rules §2.3、§4、§6（含定理 4 的殘留通道）、§8、§16 的版本切換頻率](docs/spec/game-rules.md) 與 [engine §5.3、§7](docs/spec/engine.md)；版本雜湊見 neon-orchard §11.1。
- 複核者：`math-reviewer`（模型與等級見 [docs/ai-workflow.md](../../docs/ai-workflow.md)），由專案擁有者安排。結論檔：`docs/math-review/<YYYY-MM-DD>-neon-orchard-r<輪次>.md`（conformance 取檔名排序最後的一份），記下被複核的三個版本雜湊。
- 第三款 `neon-geode`：**通過**（2026-12-15，[docs/math-review/neon-geode-2026-12-15.md](docs/math-review/neon-geode-2026-12-15.md)，必須修 0 項）。對象是 [neon-geode.md](docs/spec/titles/neon-geode.md) 全文，加上 [engine §5.6、§11](docs/spec/engine.md) 與 [game-rules §9.2](docs/spec/game-rules.md)；版本雜湊見 neon-geode §10.1。上正式站之前還要律師看專利（裁決 D-2026-12-15-S2-01 決定 5），在那之前只上預備站。
- 第五款 `neon-hive`：規格的數學複核**通過**（2026-12-16，規格 PR 的審查留言，必須修 0 項；四條建議併進引擎那張）。資料檔、數學報告與測試向量不另做從嚴重算：以規格那張（#292）的複核與數學報告那張（#294）的實跑為據，款式資料那張（#296）核對資料一致（驗收 H9，裁決 [D-2026-12-16-C-03](../../docs/decisions/2026-12-16-C-03.md)）；三次核對整理成紀錄 [docs/math-review/neon-hive-2026-12-16.md](docs/math-review/neon-hive-2026-12-16.md)，記下版本雜湊（neon-hive §10.2）。上正式站之前還要律師看專利（裁決 D-2026-12-16-C-01 決定 6），在那之前只上預備站。
