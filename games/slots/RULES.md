# 老虎機規章（games/slots）

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊，不能放寬。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）；規格階段的例外見下方。
數值的唯一來源是規格與款式資料；本檔只摘要並指向章節，兩者不一致時以規格為準，並修正本檔。

**目前階段：規格階段**（裁決 [D-2026-12-08-G0-02](../../docs/decisions/2026-12-08-G0-02.md)）。`games/slots/` 底下只有本檔與 `docs/`，也還沒有 `proto/slots/`；待補清單 `scripts/conformance-pending.tsv` 登記了老虎機的 `spec-stage` 列。這段期間 conformance 只檢查本檔存在，老虎機不得上架。

各表「測試或腳本」欄標「待建（第 N 項）」的格子，測試還不存在：反引號裡是預定的測試名、路徑或 `make` 目標，後面寫要斷言什麼；N 是[路線圖](docs/roadmap.md)的項次。

**離開規格階段時**（第一個帶程式碼的 PR，預計是路線圖第 2 項），conformance 改照完整規則：

- 每張有「測試」或「腳本」欄的表，每一列都要用反引號指向存在的 Go 測試名、repo 內的路徑或 `make` 目標；「同上」「見下方」不算。
- 測試欄裡的反引號一律被當成參照檢查。其他各表測試欄裡的錯誤碼、欄位名與代理名稱（共 14 列）要拿掉反引號。
- 那個 PR 要刪掉 `spec-stage` 列；當時還沒建好的項目逐項列進待補清單，附自己的裁決。
- conformance 只看參照存不存在，看不出共用的檢查有沒有涵蓋老虎機。depguard 的 `sim-pure` 與 `games-isolation`、`scripts/check-sim-purity.sh`、`scripts/check-sim-tests.sh`、`scripts/check-no-payment.sh` 的預設清單目前都寫死只涵蓋 memory-rush；TypeScript 與 Python 的產生碼也只對 `game.mk` 宣告了 `buf` 能力、而且有自己 `buf.gen.yaml` 的遊戲產生。凡依賴上列寫死範圍的檢查，都另外指向老虎機自己的測試；指不到的（第 13 條）見那一列。

## 基本資料

- 類型：**請求回應**。每局一個下注請求、一個結果；沒有房間、沒有 tick、玩家之間沒有互動。
- 款式：第一款「霓虹果園」`neon-orchard`（暫名，見 [企劃書](docs/design-brief.md) §8）；第二款之後加入，只加資料與機制。
- 規格：[docs/spec/game-rules.md](docs/spec/game-rules.md)（玩家規則、亂數、結算、斷線、前端）、[docs/spec/engine.md](docs/spec/engine.md)（資料格式、結構驗證、機制介面）、[docs/spec/titles/neon-orchard.md](docs/spec/titles/neon-orchard.md)（第一款數學）。
- 企劃書：[docs/design-brief.md](docs/design-brief.md)　路線圖：[docs/roadmap.md](docs/roadmap.md)　設計產物：`docs/design/`（介面設計產出後建立）
- 使用的 platform 模組（未就緒時用介面替身，PR 標記待遷移）：

| 模組 | 用途 |
|---|---|
| `platform/session` | 訪客登入與 token |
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
| 第 1 條 | 伺服器權威。用戶端訊息只有意圖（Hello、Spin、Ack、ActivateSeed、History），沒有任何可宣告結果的欄位；判獎、扣注、派彩只在伺服器的原子操作內（[game-rules §6、§11](docs/spec/game-rules.md)） | 待建（第 6 項）：`TestMaliciousRequestsAreRejectedWithoutSideEffects`（L3 惡意用戶端：偽造、重放、超限、格式錯的請求全數被拒，積分不變，其他玩家不受影響） |
| 第 2 條 | sim 是純函式。`games/slots/internal/sim` 與 `games/slots/internal/mech/...` 零 I/O、零時鐘、零 goroutine、零浮點、零全域可變狀態；`mech` 另允許 `math/big`（[engine §2](docs/spec/engine.md)）。共用的 depguard `sim-pure` 與 `scripts/check-sim-purity.sh` 目前只涵蓋 memory-rush，延伸到這兩處是第 2 項的前提（專案擁有者） | 待建（第 2 項）：`TestSpinDeterminism`（同一組金鑰、序號與參數，經 sim 與機制算出同一個盤面與贏分；以 -count=20 -race 執行） |
| 第 3 條 | 積分守恆、玩家餘額非負（莊家帳戶允許為負，出處是 [game-rules §6](docs/spec/game-rules.md) 莊家帳戶那一段的「PR #9 審查裁決」）、每局只結算一次（[game-rules §6](docs/spec/game-rules.md) 定理 1–3、§7）；每個版本的理論 RTP 等於宣告的精確分數（[neon-orchard §7、§8](docs/spec/titles/neon-orchard.md)）；CI 重新產生數學報告，與提交的不同就失敗 | 待建（第 2–6 項）：`TestLedgerConservation`（第 5 項，結算套件的性質測試，含玩家餘額非負）、`TestSettleOnceUnderDuplicateReorderAndRetry`（第 5 項，重複、亂序、並行送同一局號）、`TestRetriedSpinSettlesOnce`（第 6 項，L3 經真實連線重送）、`TestDeclaredRTPMatchesAnalytic`（第 2 項，載入時的 V12）、`TestRTPExhaustive`（第 3 項，全窮舉與解析式逐位相等）、`TestRTPConvergence`（第 3 項，蒙地卡羅）、`games/slots/titles/neon-orchard/math-report.md`（第 3、4 項，CI 重新產生後比對） |
| 第 4 條 | 協定只做向後相容變更。`slots.v1`（`proto/slots/v1/`）的語意照 [game-rules §11](docs/spec/game-rules.md)。`buf.yaml` 的模組是整個 `proto/`，建立後自動納入 `buf lint` 與 `buf breaking`；根目錄的 `buf.gen.yaml` 對全部協定產生 Go，所以 Go 產生碼也自動納入漂移檢查。TypeScript 與 Python 是逐款產生：要在第 6 項新增 `games/slots/buf.gen.yaml`（照抄根目錄那份的 managed 區塊），並在 `games/slots/game.mk` 宣告 `buf` 能力，`make proto` 才會產生、`make gen-check`（`make proto`、`make sqlc` 之後跑 `scripts/check-gen-clean.sh`）才比對得到 | 待建（第 6 項）：`proto/slots/v1`、`games/slots/buf.gen.yaml`、`make proto-check`、`make gen-check` |
| 第 5 條 | 規格先於實作、數值只有一個來源。改行為先改規格與本規章；規則數值只在款式資料，載入時由機制算出的理論 RTP 必須與宣告值精確相等，否則拒絕啟動（[engine §4 的 V12、§8](docs/spec/engine.md)）。本遊戲沒有黃金重播，改由 [neon-orchard §11](docs/spec/titles/neon-orchard.md) 的測試向量與數學報告守住數值。「動到 sim 要同時動到測試」的 `scripts/check-sim-tests.sh` 目前只涵蓋 memory-rush，延伸到老虎機是第 2 項的前提 | 待建（第 2、3 項）：`TestDeclaredRTPMatchesAnalytic`（第 2 項）、`TestNeonOrchardVectors`（第 2 項，§11 的三個承諾與八組測試向量）、`games/slots/titles/neon-orchard/math-report.md`（第 3 項） |
| 第 12 條 | 只有遊戲內積分。沒有儲值、購買、兌換、提領、轉讓；每個畫面有「純積分遊戲：無儲值、無兌換」聲明（[game-rules §12.3、§14](docs/spec/game-rules.md)）。`scripts/check-no-payment.sh` 的預設清單目前寫死 memory-rush，`games/slots/web` 的 package.json 要在第 7 項加進去 | `scripts/check-no-cashout.sh`（已有，涵蓋每款遊戲的程式）；待建（第 9 項）：`games/slots/web/e2e/notice.spec.ts`（L4：每個畫面都有聲明） |
| 第 13 條 | 遊戲之間互不依賴。只 import `platform/` 與自己的套件；`games/slots/internal` 靠 Go 的 internal 規則。depguard `games-isolation` 目前只有 memory-rush 一條，`internal/` 擋不到的協定產生碼 `gen/go/slots` 要補一條，這是第 2 項的前提（專案擁有者）。這一列只能指向共用設定檔：conformance 看得到檔案存在，看不出它涵蓋老虎機，補上之前由審查把關 | 待建（第 2 項的前提）：`.golangci.yml`（games-isolation 加上老虎機） |
| 第 14 條 | 每款必備的門檻：本規章、[企劃書](docs/design-brief.md)、設計產物、第 1–3 條的測試、四種網路與斷線測試、UI 檢查、聲明、統計介面。規格階段由待補清單的 `spec-stage` 列登記（裁決 D-2026-12-08-G0-02），離開時照本檔開頭的說明處理 | `scripts/check-game-conformance.sh`、`scripts/conformance-pending.tsv` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試或腳本 |
|---|---|---|---|
| 理論 RTP（neon-orchard） | `rtp96` = 24/25、`rtp94` = 47/50、`rtp92` = 23/25，精確分數 | [neon-orchard §7](docs/spec/titles/neon-orchard.md) | 待建（第 2、3、4 項）：`games/slots/internal/engine`：載入時解析式 RTP 與宣告值精確相等，否則拒絕載入（V12；第 2 項建、第 4 項接上資料）。`games/slots/internal/mathreport`：全窮舉 RTP 與解析式逐位相等（第 3 項） |
| 蒙地卡羅容許範圍 | `z = 5`；`(ΣX − n·RTP)² ≤ 25·n·Var`，命中頻率同法 | [neon-orchard §10](docs/spec/titles/neon-orchard.md) | 待建（第 3 項）：`games/slots/internal/mathreport`：走真實開獎路徑（含拒絕取樣），固定種子清單加一個隨機種子，失敗時印出種子 |
| 低波動 | 變異數 ≤ 16 總押注²、命中頻率 ≥ 3/10、最大贏分 ≤ 500 總押注；三版都要成立 | [neon-orchard §9](docs/spec/titles/neon-orchard.md) | 待建（第 3 項）：`games/slots/internal/mathreport`：三條門檻以精確分數比較 |
| 命中頻率、變異數、最大贏分、贏分分布 | neon-orchard §8 的精確值 | [neon-orchard §8](docs/spec/titles/neon-orchard.md) | 待建（第 3 項）：CI 重新產生 `games/slots/titles/neon-orchard/math-report.md`，以 git diff --exit-code 比對 |
| 盤面與線 | 5 輪 × 3 列；10 條固定線 | [neon-orchard §1、§4](docs/spec/titles/neon-orchard.md) | 待建（第 2 項）：`games/slots/internal/engine`：結構驗證 V2、V8 |
| 線注 | 1、2、5、10 積分；總押注 = 10 × 線注 | [neon-orchard §1](docs/spec/titles/neon-orchard.md)、[game-rules §3](docs/spec/game-rules.md) | 待建（第 2、6 項）：`games/slots/internal/engine`：V5（第 2 項）；伺服器拒絕不在選項內的線注（第 6 項） |
| 判獎 | `lines`，至少 3 連；Wild 連線與第一個非 Wild 的連線取大，同分記 Wild | [neon-orchard §5](docs/spec/titles/neon-orchard.md)、[engine §5.3](docs/spec/engine.md) | 待建（第 2 項）：`games/slots/internal/mech/lines`：表格驅動，含 §5 的三個 Wild 開頭例子與同分例子 |
| 承諾、亂數與停點 | 承諾涵蓋 `server_seed` 與版本組合；`K`、PRF、`counter = nonce × 2^16 + draw`、拒絕取樣 | [game-rules §4](docs/spec/game-rules.md) | 待建（第 2 項）：`games/slots/internal/sim`：neon-orchard §11 的三個承諾與八組測試向量（三個版本、Wild 開頭、同分）；以可注入的亂數來源強制走到重抽與抽樣次數用完 |
| 版本雜湊 | neon-orchard §11.1 的三個值 | [engine §3.6](docs/spec/engine.md)、[neon-orchard §11.1](docs/spec/titles/neon-orchard.md) | 待建（第 2、4 項）：`games/slots/internal/engine`：標準文字與雜湊等於 §11.1（第 2 項）；資料檔算出的雜湊等於 §11.1（第 4 項） |
| 帳本不變量 | 所有帳戶（玩家加各莊家帳戶）的餘額加總 = 平台發出的總積分；每局分錄加總為 0；玩家餘額恆 ≥ 0；莊家帳戶允許為負 | [game-rules §6](docs/spec/game-rules.md) 定理 1、2 | 待建（第 5 項）：結算套件 `games/slots/internal/settle` 的 L1 性質測試：記憶體內帳本替身跑隨機操作序列，每一步斷言加總等於累計發放、每局分錄加總為 0、玩家餘額 ≥ 0；固定種子清單加隨機種子 |
| 每局只結算一次 | 同一（玩家、局號）最多一筆紀錄、一組分錄 | [game-rules §6](docs/spec/game-rules.md) 定理 3、§7 | 待建（第 5、6 項）：結算套件：重複、亂序、並行送同一局號（L1，第 5 項）；經真實連線重送（L3，第 6 項） |
| 限制值與時間 | [game-rules §16](docs/spec/game-rules.md) 整張表（同時連線、未確認的局、重算與重送次數、換種子速率、種子違規的冷卻、別處啟用後換種子的次數、版本切換頻率、筆數、轉動與確認中的時間） | [game-rules §16](docs/spec/game-rules.md) | 待建（第 5、6、7 項）：伺服器端的邊界測試（第 5、6 項）；`games/slots/web` 以注入的時鐘驗證時間（第 7 項） |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 伺服器能影響結果的選擇（`server_seed` 與版本組合）在玩家選定該期 `client_seed` 之前固定，承諾涵蓋它們 | 定理 4 的前提 (a)；伺服器看了玩家種子之後換不了自己的種子或版本（[game-rules §4、§8](docs/spec/game-rules.md)） | 待建（第 2、5 項）：`games/slots/internal/sim`：承諾等於 neon-orchard §11 的三個值（第 2 項）。結算套件：啟用後種子期與每一局紀錄的版本組合，等於待啟用種子建立時的版本組合；驗算第 1 步能偵測被換掉的版本（第 5 項） |
| ActivateSeed 的期望承諾是目前的或保留中的待啟用種子時一定啟用，啟用出的種子期帶那個種子建立時的版本組合；兩者都不是才拒絕。拒絕時已啟用種子期、序號、待啟用承諾、版本計數都不變（同一個請求裡換掉過期待啟用種子的那一步除外），速率計數照 §8 第 1 步加一 | 公開過的承諾不作廢（定理 4 的不變量甲）；用戶端因此把 ActivateSeed 的不符一律當違規（[game-rules §8](docs/spec/game-rules.md) 第 4、5 步、§11.3） | 待建（第 5 項）：結算套件的 L1 表格測試，三列：期望承諾是目前的待啟用種子、是保留中的（都啟用成功，種子期的版本組合是那個種子自己的，保留中的全部清掉；啟用的是保留中的時，目前的待啟用種子不變）、兩者都不是（回 `SEED_COMMIT_MISMATCH`，已啟用種子期、序號、待啟用承諾、版本計數與請求前相同，速率計數加一）。生效版本在同一個請求裡改變時，第三列另斷言待啟用種子換成生效版本的新種子、被換掉的列為保留中、版本計數加一，附帶的種子狀態已經是換過的。L1 性質測試：Hello、Spin、ActivateSeed、版本切換任意交錯之下，伺服器公開過、之後沒有啟用成功過的承諾，ActivateSeed 都成功 |
| 待啟用的種子只在生效中的版本組合改變時更換，換上的帶不同的版本組合，被換掉的保留到下一次啟用成功；伺服器看過的 `client_seed` 不配上另一個待啟用種子 | 堵住「看過玩家種子不滿意就換一個待啟用種子」（[game-rules §2.3](docs/spec/game-rules.md) 第 1 點、§8；定理 4 的不變量甲、乙） | 待建（第 5、6、7 項）：結算套件：版本組合沒變時，Hello、Spin、ActivateSeed 任何路徑都不更換待啟用承諾；換上的待啟用種子版本組合與被換掉的不同，被換掉的列為保留中、下一次啟用成功時清掉；被拒的 ActivateSeed 計入每分鐘 5 次的上限；每則帶種子資料的回應（Welcome、SeedActivated、VersionChanged、`SEED_COMMIT_MISMATCH` 與 `SEED_EXHAUSTED` 的附帶資料）裡，待啟用種子與生效版本的版本組合相同（第 5 項）。`games/slots/web` 狀態層：ActivateSeed 收到 `SEED_COMMIT_MISMATCH` 就進入種子警示，不自動重試、冷卻中不顯示重試鈕，換種子紀錄記為已結束；伺服器之後換上新的待啟用種子，已經看過的 `client_seed` 不得配上它（第 7 項）。L3：假冒的伺服器對公開過的承諾回不符，用戶端停在種子警示、不送出任何 ActivateSeed（第 6 項） |
| 版本更新提示、種子資料一致、這個瀏覽器的種子期與冷卻中都由保存的值推出，不另外設定或清除；提示不擋旋轉 | 畫面與實際狀態不會脫鉤（[game-rules §2.1](docs/spec/game-rules.md)）；舊種子期照自己的版本續用（§10） | 待建（第 7 項）：`games/slots/web` 狀態層：收到 Welcome、SeedActivated、VersionChanged 或附帶種子資料的拒絕之後，四個推出值恰好等於定義：這個瀏覽器的種子期 = 記憶體裡的已啟用種子期與核對過的種子期三項相同；提示 = 這個瀏覽器的種子期存在、而且版本組合 ≠ 生效版本組合；種子資料一致 = 待啟用種子的版本組合 = 生效版本組合；冷卻中由注入的時鐘與違規紀錄推出。提示成立時旋轉鍵可按，提示文字同時顯示兩個回報率 |
| 新的 ActivateSeed 只經一道關卡：冷卻中、種子資料不一致都不放行；版本更新提示成立時只有「確認版本更新」能送出；已送出請求的重送不經關卡 | 換到新版本（新的 RTP）之前，玩家一定先看到新的回報率；關卡放在唯一的出口，之後新增的入口也繞不過（GLI-19 v4.0 §6.6.2(c)(iii)；[game-rules §2.3](docs/spec/game-rules.md) 第 2 點、§12.1）。確認送出後到 SeedActivated 回來前提示仍成立，重送若也被擋，換種子永遠完成不了 | 待建（第 7 項）：`games/slots/web` 狀態層：提示成立時，除了「確認版本更新」以外的觸發都不送出 ActivateSeed（收到時不改狀態並計數），換種子的入口送出的是「確認版本更新」；提示不成立、要啟用的是新版本時（別處啟用之後換種子、種子警示的重試），換種子畫面與重試鈕顯示要啟用的那個版本的回報率；換種子紀錄是進行中時，確認中、重送與退避計時到的重送，以及 Welcome 第 1.2 步「還沒生效」的重送，在冷卻中、提示成立時都照樣送出同一個期望承諾與 `client_seed` |
| 換種子途中遇到版本切換，照送出的待啟用種子自己的版本啟用，啟用後提示成立；序號用完遇到版本切換，回待機等玩家確認，不自動啟用 | [game-rules §2.1](docs/spec/game-rules.md) 的 `SEED_EXHAUSTED`、§8 第 5 步、§10 | 待建（第 5、7 項）：結算套件：ActivateSeed 送出後切換版本，伺服器啟用期望承諾對應的保留中種子，種子期帶它的舊版本組合（第 5 項）。`games/slots/web` 狀態層：SeedActivated 帶回舊版本的種子期時，核對結果是啟用成功、提示出現、旋轉照常可按；下一個序號等於 2^48 時，`SEED_EXHAUSTED` 附帶版本不同、而且與附帶的生效版本一致的待啟用種子，斷言回待機、提示出現、不自動送出 ActivateSeed、待決的局清掉（第 7 項） |
| 種子資料不一致時不送出新的 ActivateSeed、不停在待機：送出前的關卡（第 1 項）與待機的不變式兩處接住 | 伺服器每則訊息之前先換掉過期的待啟用種子，不一致就代表伺服器違規（[game-rules §2.1](docs/spec/game-rules.md) 的不變式、§2.3 第 2 點、§8） | 待建（第 7 項）：`games/slots/web` 狀態層，一張表格測試分兩部分。關卡：不經過待機的送出路徑，資料不一致時都進入種子警示、不送出，包括同版本 `SEED_EXHAUSTED` 的自動啟用、Welcome 第 1.2 步的第一次進入、重試；提示成立時也一樣（這一項排在提示那一項之前）。不變式：轉移表每一列下一個狀態是待機的格子，加上在待機時收到 VersionChanged，注入不一致的資料，斷言進入種子警示、原因欄第一項是不一致；序號用完（版本不同）時附帶生效版本 A、待啟用種子 B，或生效版本 C、待啟用種子 B，都直接進入種子警示、不先回待機。不打斷的對照列：在等待結果、呈現、換種子中時收到不一致的 VersionChanged，斷言狀態不變、這一局照常完成，回到待機那一刻才進入警示；Welcome 第 1.2 步「還沒生效」的重送照常送出。代價那一列：這個瀏覽器的種子期等於生效版本、Welcome 帶來不一致的資料，斷言直接進入警示、不能旋轉。之後收到的 VersionChanged 讓資料變一致、沒有提示、冷卻已過時，重試鈕出現 |
| 序號用完（版本不同）的拒絕不送出請求，回待機之後這一期不能再旋轉 | 送出前的關卡看不到這份資料；序號擋住旋轉，玩家才不會無限收到同一個拒絕（[game-rules §2.3](docs/spec/game-rules.md) 第 6 點、§12.1 條件 3） | 待建（第 7 項）：`games/slots/web` 狀態層：已啟用種子期是版本 A、下一個序號等於 2^48，`SEED_EXHAUSTED` 附帶的生效版本與待啟用種子都是 B：回待機、提示出現、旋轉鍵旁顯示「這一期已經用完，請確認新的回報率」、按旋轉不送出 Spin；同版本用完之後收到 Welcome 也一樣不能旋轉，顯示「這一期已經用完，請換種子」。附帶的資料不一致的兩列，斷言寫在「種子資料不一致」那一列 |
| 收到 `SEED_EXHAUSTED` 先核對用戶端自己記的下一個序號等於 2^48，不等就是違規 | 伺服器假稱序號用完，就能讓用戶端換一個 `client_seed` 補抽（[game-rules §2.1](docs/spec/game-rules.md)、§8；定理 4 的不變量丁） | 待建（第 7 項）：`games/slots/web` 狀態層表格測試：下一個序號取自 Welcome 與 SeedActivated 的 `next_nonce`，每收到這一期的 SpinResult（含補看的局）設為那一局的序號加一；小於 2^48 時收到 `SEED_EXHAUSTED`（同版本、不同版本各一列），進入種子警示（原因：序號沒用完卻回報用完）、不送出 ActivateSeed、待決的局清掉；等於 2^48 時照轉移表那兩列 |
| 進入種子警示後，冷卻時間內（§16）這個瀏覽器不送出新的 `client_seed`；違規紀錄存在 localStorage，啟用成功不清除，同一個違規重複出現時不更新時間 | 違規之後用戶端不自動、也不立刻替伺服器補抽（定理 4 的不變量丙；[game-rules §2.3](docs/spec/game-rules.md) 第 2、5 點） | 待建（第 6、7 項）：`games/slots/web` 狀態層，注入時鐘：進入種子警示後、冷卻時間（§16）內，要求換種子、確認版本更新、序號用完的自動啟用、Welcome 第 1.2 步的第一次進入，全部不送出 ActivateSeed，重新整理與重新連線前後都一樣，重試鈕不顯示、顯示冷卻結束的時間；冷卻中仍可在這個瀏覽器的種子期上旋轉；冷卻結束後重試鈕出現（沒有提示、種子資料一致），按下只送出一個新的 `client_seed`，再違規就再等一個冷卻時間；原因與兩個承諾都相同的違規重複出現時，違規時間不變；Welcome 說沒有已啟用種子期時，這個瀏覽器沒有任何紀錄才自動送出，有已結束的換種子紀錄就進入種子警示（第 7 項）。L3：假冒的伺服器五種劇本（反覆回假的序號用完、改寫玩家種子、對公開過的承諾回不符、說種子期不存在、反覆切斷連線），注入時鐘跑一個冷卻時間，用戶端送出的不同 `client_seed` 不超過 2 個（第 6 項） |
| 種子警示的出路由冷卻、版本更新提示、種子資料一致三項推出，落在五格之一：冷卻中顯示冷卻結束的時間；冷卻已過時，提示不成立而且一致才有重試鈕，提示成立而且一致顯示「確認新回報率」，不一致顯示「稍後重新整理」 | 出路之外沒有別的按鈕，選錯句子會卡住玩家；不一致時叫玩家再確認新的回報率，確認一定會被關卡擋回同一個警示，那句出路是假的；重試鈕顯示要啟用的版本的回報率，玩家不會沒看到新的回報率就換到新版本（[game-rules §2.3](docs/spec/game-rules.md) 第 5 點、§10） | 待建（第 7 項）：`games/slots/web` 狀態層：表格測試，五格各一列，斷言重試鈕與出路文字；重試鈕上的回報率是要啟用的待啟用種子的版本。玩家種子被改寫（已啟用承諾等於期望承諾或核對過的種子期、玩家種子不同）：換種子紀錄進行中（SeedActivated 帶來）、已結束（Welcome 帶來）與 Spin 的 `SEED_COMMIT_MISMATCH` 附帶的種子狀態三種入口各一列，斷言進入種子警示，顯示原因、承諾與兩邊的玩家種子，冷卻中沒有重試鈕、顯示冷卻結束時間；冷卻結束並重新整理後出現重試鈕，按下送出新的 `client_seed`。Welcome 第 1.2 步的核對結果是違規時，斷言待啟用種子與生效版本照 Welcome 更新、已啟用種子期不寫進記憶體，第 2 到 4 步不做（未確認的局不呈現、待決的局不重送） |
| 這個瀏覽器只在自己啟用並核對過的種子期上送出 Spin；同一條連線上出現不是自己啟用的種子期就是違規；別處啟用的種子期不能旋轉，別處啟用後換種子有次數上限 | 伺服器不得自行設定或修改玩家種子（GLI-19 v4.0 §5.5.3(b)(i)）；核對只看 localStorage 裡核對過的種子期，結果不因入口或有沒有重新整理而不同（[game-rules §2.3](docs/spec/game-rules.md) 第 3 點、§12.1 條件 3；定理 4 的不變量乙、丁） | 待建（第 6、7 項）：`games/slots/web` 狀態層：§2.3 第 3 點核對表的 13 列各一列表格測試。誠實伺服器的重複回應不算違規：同一局的兩個重送交錯（第二個回覆晚到、附帶的種子期等於這一期、承諾等於已更新的期望承諾），以及換種子成功後馬上再換、前一個請求的重複 SeedActivated 在換種子中到達，斷言整則忽略、不進入種子警示、不停止計時、不更新記住的值。另有明確案例：Welcome 帶來的已啟用種子期對核對過的種子期，三項相同可以旋轉；承諾相同而玩家種子或版本組合不同，進入種子警示；承諾不同，回待機但不能旋轉，旋轉鍵旁顯示「這一期不是在這個瀏覽器啟用的」那一句、換種子入口可用；這個瀏覽器沒有核對過的種子期而伺服器有，結果和承諾不同的那一例相同。同一條連線上，Spin 的 `SEED_COMMIT_MISMATCH` 附帶承諾不同的已啟用種子期：進入種子警示，不更新期望承諾、不重送。送出新的 ActivateSeed 之後重新整理，Welcome 回報舊種子期同一個承諾、不同的玩家種子：進入種子警示。換種子紀錄的結束方式（啟用成功、別處啟用、ActivateSeed 被拒）不改變同一個伺服器回報的核對結果。注入時鐘：同一個窗口（§16）內，別處啟用後換種子到上限次數都送出，超過上限的那一次別處啟用進入種子警示、不送出。PR #48 第五、六輪審查的反例各一列，斷言違規的那一期不會被旋轉。驗算面板：同一個種子期裡有兩局的 `client_seed` 不同，或和這個瀏覽器紀錄的玩家種子不同，顯示驗算失敗（第 7 項）。L3：假冒的伺服器切斷連線後回報一個自選玩家種子的種子期，用戶端不在那一期上送出任何 Spin（第 6 項） |
| 種子期內版本組合固定；版本切換之後，舊的種子期照自己的版本續用 | 不能逐局切換版本，也不能用切換截斷種子期（[game-rules §10](docs/spec/game-rules.md)；定理 4 的不變量甲） | 待建（第 5 項）：結算套件：切換版本後，舊種子期的 Spin 照舊版本結算、序號不斷；L1 性質測試：在任意時間點插入任意次版本切換，舊種子期的結果序列與沒有切換時逐局相同，序號 0…n−1 連續，全部通過驗算；同一個請求裡換掉的待啟用種子在拒絕後仍保留（§11.3 的唯一例外） |
| 同一種子期的序號從 0 起連續、不跳號（含並行衝突與換種子交錯） | 能跳號就能看了結果再決定用不用（GLI-19 v4.0 §5.5.3(c)） | 待建（第 5 項）：結算套件：Spin 與 Spin、Spin 與 ActivateSeed 反覆交錯後，每個種子期的序號仍是 0…n−1，所有局都通過驗算 |
| 每（玩家、款式）最多 1 局未確認 | [game-rules §6](docs/spec/game-rules.md) 不變量 5 | 待建（第 5 項）：結算套件：並行與重送下的性質測試 |
| 拒絕的檢查有固定順序；已結算的局號在任何狀況下重送都拿回原結果 | 用戶端要能依錯誤碼決定重送或放棄（[game-rules §6](docs/spec/game-rules.md)） | 待建（第 5、6 項）：結算套件：每種條件組合對應唯一錯誤碼的表格測試（第 5 項）；L3：已結算的局在每種拒絕條件下重送，都回原結果、餘額不變（第 6 項） |
| 局紀錄寫入後位元組不變；確認另記為 Ack 紀錄 | 只增不改；驗算要依紀錄的 `rules_version` 取規則（[game-rules §9](docs/spec/game-rules.md)） | 待建（第 5 項）：結算套件：Ack 前後局紀錄相同 |
| 用戶端局的狀態機：事件是封閉清單，每個（狀態、事件）都有唯一的下一個狀態，未列出的忽略並計數 | [game-rules §2](docs/spec/game-rules.md) | 待建（第 7 項）：`games/slots/web` 狀態層：全部狀態 × 全部事件的表格測試，每格斷言唯一的下一個狀態，未列出的組合斷言為不改狀態且計數；另有明確案例：`SEED_EXHAUSTED` 先核對序號，再依待啟用種子的版本組合相同或不同只走兩列之一、`UNAVAILABLE` 與 `RATE_LIMITED` 用完次數後要求重建連線、換種子中逾時與 `UNAVAILABLE` 都有出口、`UNSEEN_RESULTS` 帶回已呈現的局時只送 Ack、冷卻結束計時到不改狀態；VersionChanged 附帶的資料一致時版本更新提示出現、旋轉照常可按，不一致時照「種子資料不一致」那一列 |
| 同一玩家、同一款式同時只有一條連線 | 避免兩個分頁各自補看與換種子（[game-rules §7](docs/spec/game-rules.md)） | 待建（第 6 項）：L3：第二條連線建立後，第一條以 `SESSION_REPLACED` 關閉 |
| 局號以玩家為範圍 | 別人送出同一個局號只會開自己的新局，拿不到別人的結果 | 待建（第 5 項）：結算套件：兩個玩家用同一個局號各得一筆紀錄 |
| 結果與網路無關 | 同一局號重送只會拿到同一個結果（GLI-19 v4.0 §6.7.2） | 待建（第 6 項）：L3：結算後斷線、重連、重送同一局號，結果與餘額不變 |
| 顯示的盤面就是停點算出的盤面 | 不得把輸的結果換成另一個輸的盤面（GLI-19 v4.0 §6.6.2(e)） | 待建（第 2、9 項）：`games/slots/internal/sim`：盤面只由停點與輪帶算出（第 2 項）；L4 比對畫面盤面與伺服器紀錄（第 9 項） |
| 停輪節奏與結果無關 | 不製造「差一格」的演出（GLI-19 v4.0 §6.7.1(a)(iii)） | 待建（第 7 項）：`games/slots/web`：同一個到達時間下，不同結果的停輪時間完全相同 |
| 贏分大於 0 但小於總押注時呈現為「回收」，不用中獎演出 | 不把淨輸呈現成贏 | 待建（第 7 項）：`games/slots/web`：結果呈現的表格驅動測試 |
| 引擎內沒有依款式名稱或 id 的分支 | 新款只加資料與機制 | 待建（第 2 項）：腳本：在 `games/slots/internal/` 的非測試檔搜尋各款式 id 字串，出現即失敗；建立後接進 L0 |
| 每個上架版本的版本雜湊都有對應的數學複核紀錄 | 改了資料沒複核不能上線 | 待建（第 3 項）：conformance：`docs/math-review/` 裡找得到每個上架版本的雜湊（本遊戲在第 3 項提出，專案擁有者接進 conformance） |
| 已出現在局紀錄的版本資料不刪、不改 | 驗算要能取回當時的資料 | 待建（第 4 項）：腳本：已發布版本的資料檔只能新增 |
| 第一款每輪相鄰兩格（含頭尾）符號不同；Wild 在每輪的位置讓同一輪的視窗裡最多一個 | 相鄰不同讓同一輪的視窗裡同一符號最多兩次；Wild 最多一個靠的是位置：第 1–4 輪各一個，第 5 輪兩個相距 14 格（[neon-orchard §6.2](docs/spec/titles/neon-orchard.md)） | 待建（第 4 項）：第一款資料的測試：三個版本每一輪相鄰兩格不同，每一輪任何連續 3 格裡 W 最多一個 |
| 惡意與格式錯誤的請求全數被拒，積分不變，其他玩家不受影響 | 憲法第 1 條、驗收條件 B7 | 待建（第 6 項）：L3 惡意用戶端 |

## 弱網路門檻

四種網路條件照驗收條件：基準；輕度（80 ms、0.5% 掉包）；中等（150 ms、抖動 30 ms、2%）；惡劣（300 ms、抖動 80 ms、3%）。用 `tools/netsim` 的共用套件。
名詞：**去同步**是畫面上的餘額或盤面與伺服器紀錄不同；**輸入遺失**是按下旋轉後，既沒有對應的結算、也沒有看到拒絕原因。
「按下到停輪」的門檻是暫定值【推論：最短轉動 1.0 秒加上各條件的來回延遲與重傳】，第 9 項實測後改成實測依據並在 PR 說明。

| 網路條件 | 指標 | 門檻 | 測試 |
|---|---|---|---|
| 四種 | 去同步 | 0 | 待建（第 9 項）：L4 弱網路套件 |
| 四種 | 輸入遺失；重複結算 | 0；0 | 待建（第 9 項）：L4 弱網路套件，對照伺服器局紀錄 |
| 基準、輕度 | 按下到第 1 輪停下，p95 | ≤ 1.3 秒（暫定） | 待建（第 9 項）：L4 弱網路套件 |
| 中等 | 誤判重連 | 0 | 待建（第 9 項）：L4 弱網路套件 |
| 中等 | 按下到第 1 輪停下，p95 | ≤ 1.5 秒（暫定） | 待建（第 9 項）：L4 弱網路套件 |
| 惡劣 | 出現「連線失敗」 | 0 | 待建（第 9 項）：L4 弱網路套件 |
| 惡劣 | 降級提示 | 連線不穩時顯示提示並停用旋轉鍵；進行中的那一局照常完成 | 待建（第 9 項）：L4 弱網路套件 |
| 惡劣 | 按下到第 1 輪停下，p95 | ≤ 2.5 秒（暫定） | 待建（第 9 項）：L4 弱網路套件 |
| 斷線 5 秒後恢復 | 網路恢復到畫面繼續，p95 | ≤ 2 秒 | 待建（第 9 項）：L4 弱網路套件 |

## 斷線時的行為

完整規則在 [game-rules §7](docs/spec/game-rules.md)。伺服器端的局是原子的，「中斷的局」只有「已結算、結果還沒讓玩家看到」一種。

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| 按下旋轉、請求還沒送出或還沒到伺服器 | 沒有這一局 | 用同一局號重送，照常結算並呈現 | 待建（第 9 項）：L4 |
| 已結算、結果還沒送達 | 有這一局，未確認 | 重連後直接呈現這一局，標示「斷線期間完成的局」；餘額已含這一局 | 待建（第 6、9 項）：L3（第 6 項）、L4（第 9 項） |
| 結果已送達、停輪或演出中 | 有這一局，未確認 | 演出照常完成；重連後補送確認 | 待建（第 9 項）：L4 |
| 重新整理或關分頁再開 | 同上兩列之一 | 以「上一局結果」呈現未確認的局；已呈現過的不重播 | 待建（第 9 項）：L4 |
| 伺服器重啟或換版排空 | 要嘛已結算、要嘛沒有 | 同上；排空期間的新請求收到「維護中」，積分不變 | 待建（第 6 項）：L3 |
| 網路不穩或重連中 | 不受影響 | 旋轉鍵停用並寫出原因；恢復後才能開新局 | 待建（第 9 項）：L4 |
| 換種子的請求送出後 | 換種子是冪等的：要嘛已生效、要嘛沒有 | 重連後依 Welcome 判斷是否已生效（game-rules §2.2 第 1.2 步）：已生效就核對玩家種子，揭露的舊伺服器種子到紀錄頁看；沒生效就重送同一個請求，期間待啟用種子被換掉也照樣啟用（被換掉的保留到下一次啟用成功，game-rules §8） | 待建（第 6 項）：L3 |
| 在別的分頁或裝置開啟同一款 | 舊連線以 `SESSION_REPLACED` 關閉 | 舊分頁顯示「已在其他地方開啟」；新分頁看得到舊分頁已結算的局 | 待建（第 6、9 項）：L3（第 6 項）、L4（第 9 項） |

## UI 門檻

編號對應 UI 驗收條件 U1–U16（驗收條件併入 `docs/acceptance/` 後以那裡為準）。

| 項目 | 門檻 | 測試 |
|---|---|---|
| U1 視窗尺寸 | 手機橫向 844×390、915×412；平板 1024×768；桌機 1280×720、1920×1080；截圖比對容許差異 1% | 待建（第 7、9 項）：Playwright 截圖基準 |
| U2 重疊 | 帶測試標記的互動元件兩兩不重疊、不被遮住、不超出畫面 | 待建（第 9 項）：Playwright 外框交集檢查 |
| U3 觸控目標 | 旋轉、線注、說明、紀錄等按鈕不小於 44×44 | 待建（第 9 項）：Playwright 量測 |
| U4 字級 | 手機尺寸下數字與主要文字不小於 12 CSS 像素；畫布內文字依縮放換算 | 待建（第 9 項）：腳本 |
| U5 對比 | 一般文字 ≥ 4.5:1；大字與圖形 ≥ 3:1 | 待建（第 9 項）：axe；畫布內文字以符記計算 |
| U6 鍵盤 | 空白鍵或 Enter 可旋轉；焦點順序：線注、旋轉、說明、紀錄；焦點可見、不困住 | 待建（第 9 項）：Playwright 鍵盤走訪加 axe |
| U7 減少動態 | 不播放轉動模糊，改為「轉動中」指示，結果以淡入呈現（時間見 game-rules §16） | 待建（第 9 項）：Playwright 模擬該設定並截圖 |
| U8 狀態 | [企劃書 §6](docs/design-brief.md) 表中每個畫面的每個狀態都有設計稿與截圖基準；主畫面的狀態由 [game-rules §2.1、§12.1](docs/spec/game-rules.md) 導出 | 待建（第 9 項）：每個狀態一張截圖基準；conformance 檢查清單齊全 |
| U9 符記 | 不寫死色碼與尺寸 | 待建（第 7 項）：lint 或腳本 |
| U10 共用元件 | 連線面板、聲明、按鈕用 `platform/web/ui-kit`，不另做 | 待建（第 7 項）：共用元件只有一份截圖基準 |
| U11 首次載入 | 首次載入 JS gzip 合計 ≤ 240,000 B；首屏圖集與字型 ≤ 300 KB gzip（兩者都是暫定值，沿用搶記憶體的預算與量法） | 待建（第 7 項）：建置檢查，比照 `scripts/check-bundle-size.mjs`；L6 |
| U12 影格時間 | 轉輪動畫期間 p95 ≤ 20 ms（Chromium、1280×720、CPU 降速 4 倍；暫定，第 7 項實測後改） | 待建（第 9 項）：Playwright 加效能追蹤 |
| U13 素材 | 尺寸、透明背景、風格一致、可辨識、無品牌 | 待建（第 7 項，素材進來時）：`asset-reviewer` 清單 |
| U14 弱網路 | 四種網路條件下畫面可操作，降級狀態正確出現；換種子遇到 `RATE_LIMITED` 時等待後重送同一個請求，不卡住 | 待建（第 9 項）：L4 弱網路套件 |
| U15 聲明 | 每個畫面都有「純積分遊戲：無儲值、無兌換」 | 待建（第 9 項）：L4 |
| U16 與設計稿一致 | 實作截圖對照 Design 產物，差異都有理由 | 待建（第 7 項）：`design-reviewer` 對照設計稿 |

## 數學複核紀錄

- 狀態：**待複核**。複核通過前不寫引擎程式（[路線圖](docs/roadmap.md) 第 1 項）。
- 對象：[neon-orchard.md](docs/spec/titles/neon-orchard.md) 全文，加上 [game-rules §2.3、§4、§6（含定理 4 的前提、四條不變量與偏離的四類）、§8、§10、§16 的種子違規冷卻與別處啟用次數](docs/spec/game-rules.md) 與 [engine §5.3、§7](docs/spec/engine.md)；版本雜湊見 neon-orchard §11.1。
- 複核者：`math-reviewer`（模型與等級見 [docs/ai-workflow.md](../../docs/ai-workflow.md)），由專案擁有者安排。結論檔：`docs/math-review/neon-orchard-<日期>.md`，記下被複核的三個版本雜湊。
