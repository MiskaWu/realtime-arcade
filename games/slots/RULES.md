# 老虎機規章（games/slots）

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊，不能放寬。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）；規格階段的例外見下方。
數值的唯一來源是規格與款式資料；本檔只摘要並指向章節，兩者不一致時以規格為準，並修正本檔。

**目前階段：規格階段**（裁決 [D-2026-12-08-G0-02](../../docs/decisions/2026-12-08-G0-02.md)）。`games/slots/` 底下只有本檔與 `docs/`，也還沒有 `proto/slots/`；待補清單 `scripts/conformance-pending.tsv` 登記了老虎機的 `spec-stage` 列。這段期間 conformance 只檢查本檔存在，老虎機不得上架。

各表「測試或腳本」欄標「待建（第 N 項）」的格子，測試還不存在：反引號裡是預定的測試名、路徑或 `make` 目標，後面寫要斷言什麼；N 是[路線圖](docs/roadmap.md)的項次。

**離開規格階段時**（第一個帶程式碼的 PR，預計是路線圖第 2 項），conformance 改照完整規則：

- 每張有「測試」或「腳本」欄的表，每一列都要用反引號指向存在的 Go 測試名、repo 內的路徑或 `make` 目標；「同上」「見下方」不算。
- 測試欄裡的反引號一律被當成參照檢查。其他各表測試欄裡的錯誤碼、欄位名與代理名稱（共 13 列）要拿掉反引號。
- 那個 PR 要刪掉 `spec-stage` 列；當時還沒建好的項目逐項列進待補清單，附自己的裁決。
- conformance 只看參照存不存在，看不出共用的檢查有沒有涵蓋老虎機。depguard 的 `sim-pure` 與 `games-isolation`、`scripts/check-sim-purity.sh`、`scripts/check-sim-tests.sh`、`scripts/check-no-payment.sh` 的預設清單目前都寫死只涵蓋 memory-rush，所以「憲法條文對應」的每一列都另外指向老虎機自己的測試；只能靠共用設定的第 13 條例外，見那一列。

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
| 第 4 條 | 協定只做向後相容變更。`slots.v1`（`proto/slots/v1/`）的語意照 [game-rules §11](docs/spec/game-rules.md)；`buf.yaml` 的模組是整個 `proto/`，建立後自動納入 `buf breaking` 與產生碼漂移檢查 | 待建（第 6 項）：`proto/slots/v1`、`make proto-check`、`make gen-check` |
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
| 命中頻率、變異數、最大贏分、贏分分布 | neon-orchard §8 的精確值 | [neon-orchard §8](docs/spec/titles/neon-orchard.md) | 待建（第 3 項）：CI 重新產生 `titles/neon-orchard/math-report.md` 並 `git diff --exit-code` |
| 盤面與線 | 5 輪 × 3 列；10 條固定線 | [neon-orchard §1、§4](docs/spec/titles/neon-orchard.md) | 待建（第 2 項）：`games/slots/internal/engine`：結構驗證 V2、V8 |
| 線注 | 1、2、5、10 積分；總押注 = 10 × 線注 | [neon-orchard §1](docs/spec/titles/neon-orchard.md)、[game-rules §3](docs/spec/game-rules.md) | 待建（第 2、6 項）：`games/slots/internal/engine`：V5（第 2 項）；伺服器拒絕不在選項內的線注（第 6 項） |
| 判獎 | `lines`，至少 3 連；Wild 連線與第一個非 Wild 的連線取大，同分記 Wild | [neon-orchard §5](docs/spec/titles/neon-orchard.md)、[engine §5.3](docs/spec/engine.md) | 待建（第 2 項）：`games/slots/internal/mech/lines`：表格驅動，含 §5 的三個 Wild 開頭例子與同分例子 |
| 承諾、亂數與停點 | 承諾涵蓋 `server_seed` 與版本組合；`K`、PRF、`counter = nonce × 2^16 + draw`、拒絕取樣 | [game-rules §4](docs/spec/game-rules.md) | 待建（第 2 項）：`games/slots/internal/sim`：neon-orchard §11 的三個承諾與八組測試向量（三個版本、Wild 開頭、同分）；以可注入的亂數來源強制走到重抽與抽樣次數用完 |
| 版本雜湊 | neon-orchard §11.1 的三個值 | [engine §3.6](docs/spec/engine.md)、[neon-orchard §11.1](docs/spec/titles/neon-orchard.md) | 待建（第 2、4 項）：`games/slots/internal/engine`：標準文字與雜湊等於 §11.1（第 2 項）；資料檔算出的雜湊等於 §11.1（第 4 項） |
| 帳本不變量 | 所有帳戶（玩家加各莊家帳戶）的餘額加總 = 平台發出的總積分；每局分錄加總為 0；玩家餘額恆 ≥ 0；莊家帳戶允許為負 | [game-rules §6](docs/spec/game-rules.md) 定理 1、2 | 待建（第 5 項）：結算套件 `games/slots/internal/settle` 的 L1 性質測試：記憶體內帳本替身跑隨機操作序列，每一步斷言加總等於累計發放、每局分錄加總為 0、玩家餘額 ≥ 0；固定種子清單加隨機種子 |
| 每局只結算一次 | 同一（玩家、局號）最多一筆紀錄、一組分錄 | [game-rules §6](docs/spec/game-rules.md) 定理 3、§7 | 待建（第 5、6 項）：結算套件：重複、亂序、並行送同一局號（L1，第 5 項）；經真實連線重送（L3，第 6 項） |
| 限制值與時間 | [game-rules §16](docs/spec/game-rules.md) 整張表（同時連線、未確認的局、重算與重送次數、換種子速率、版本切換頻率、筆數、轉動與確認中的時間） | [game-rules §16](docs/spec/game-rules.md) | 待建（第 5、6、7 項）：伺服器端的邊界測試（第 5、6 項）；`games/slots/web` 以注入的時鐘驗證時間（第 7 項） |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 伺服器能影響結果的選擇（`server_seed` 與版本組合）在玩家選定該期 `client_seed` 之前固定，承諾涵蓋它們 | 定理 4 的前提 (a)；伺服器看了玩家種子之後換不了自己的種子或版本（[game-rules §4、§8](docs/spec/game-rules.md)） | 待建（第 2、5 項）：`games/slots/internal/sim`：承諾等於 neon-orchard §11 的三個值（第 2 項）。結算套件：啟用後種子期與每一局紀錄的版本組合，等於待啟用種子建立時的版本組合；驗算第 1 步能偵測被換掉的版本（第 5 項） |
| ActivateSeed 帶的期望承諾與待啟用種子的不同時拒絕：生效版本組合沒變時，已啟用種子期、序號、待啟用承諾、版本計數都不變；有變時，這四項裡唯一的變化是換掉待啟用種子（版本計數因此加一）。兩種情況的換種子速率計數都照 §8 第 1 步加一 | 拒絕時積分、已啟用種子期、序號不變；待啟用承諾與版本計數唯一的例外是 [game-rules §8](docs/spec/game-rules.md) ActivateSeed 第 2 步，速率計數照第 1 步計入（§11.3） | 待建（第 5 項）：結算套件的 L1 表格測試，兩列。版本組合沒變：回 `SEED_COMMIT_MISMATCH`，已啟用種子期、序號、待啟用承諾、版本計數與請求前相同，速率計數加一。版本組合有變：回 `SEED_COMMIT_MISMATCH`，待啟用種子換成生效版本組合的新種子、版本計數加一，已啟用種子期與序號不變，速率計數加一，附帶的種子狀態已經是換過的 |
| 待啟用的種子只在生效中的版本組合改變時更換，換上的帶不同的版本組合；伺服器看過的 `client_seed` 不配上新的待啟用種子 | 堵住「看過玩家種子不滿意就換一個待啟用種子」（[game-rules §2.3、§8](docs/spec/game-rules.md)，定理 4 的前提 (d)） | 待建（第 5、6、7 項）：結算套件：版本組合沒變時，Hello、Spin、ActivateSeed 任何路徑都不更換待啟用承諾；換上的待啟用種子版本組合與被換掉的不同；被拒的 ActivateSeed 計入每分鐘 5 次的上限（第 5 項）。`games/slots/web` 狀態層：ActivateSeed 被拒、伺服器換上新的待啟用種子 P 之後，**這個新 P 不得配上已經看過的 X**；同版本組合的 `SEED_COMMIT_MISMATCH` 不自動重試、進入種子警示；連續 2 次後不再提供重試，改顯示第 5 點的出路；[game-rules §2.3](docs/spec/game-rules.md) 第 4 點的三個例子各一列表格測試，各斷言出路：第一次進入（沒有已啟用種子期，提示不成立）與版本沒變卻換掉（沒有版本更新提示）兩例是「稍後重新整理」，已有種子期遇到版本切換那一例是「確認新回報率」（提示成立、待啟用種子與生效版本一致）；版本沒變卻換掉另加一列提示成立的（玩家按「確認版本更新」之後才被換掉），斷言第 1 次就沒有重試鈕、顯示「確認新回報率」（第 7 項）。L3：假冒的伺服器在版本沒變時換掉待啟用種子，用戶端停在種子警示、不送出任何 ActivateSeed（第 6 項） |
| 版本更新提示由已啟用種子期與生效版本推出，不另外設定或清除 | 提示與實際狀態不會脫鉤（[game-rules §2.1](docs/spec/game-rules.md)） | 待建（第 7 項）：`games/slots/web` 狀態層：收到 SeedActivated、Welcome、VersionChanged 或附帶生效版本的拒絕之後，提示存在與否恰好等於「已啟用種子期的版本組合 ≠ 生效版本組合」 |
| 版本更新提示成立時，只有「確認版本更新」能送出新的 ActivateSeed；已送出請求的重送不經這道關卡 | 已有種子期的玩家換到新版本（新的 RTP）之前，一定先看到新的回報率並確認；關卡放在唯一的出口，之後新增的入口也繞不過（GLI-19 v4.0 §6.6.2(c)(iii)；[game-rules §2.3](docs/spec/game-rules.md) 第 2 點、§12.1）。確認送出後到 SeedActivated 回來前提示仍成立，重送若也被擋，換種子永遠完成不了。例外：記憶體裡沒有已啟用種子期時提示不成立，§2.3 第 5 點重新整理後的重試與 §6 定理 4 第五條通道的自動送出，會不經確認啟用新版本（待 #29） | 待建（第 7 項）：`games/slots/web` 狀態層：提示成立時，除了「確認版本更新」以外的觸發都不送出 ActivateSeed，至少覆蓋要求換種子與種子警示的重試（重試鈕不顯示，出路照第 5 點，斷言寫在「種子警示的出路」那一列；收到時不改狀態並計數）；換種子的入口送出的是「確認版本更新」；提示成立、換種子紀錄是進行中時，確認中、重送與退避計時到的重送，以及 Welcome 第 1.1 步的重送，都照樣送出同一個期望承諾與 `client_seed` |
| 已有種子期時，換種子或序號用完遇到版本切換，回待機等玩家確認，不自動啟用 | [game-rules §2.3](docs/spec/game-rules.md) 第 4 點、§2.1 的 `SEED_EXHAUSTED`、§10 | 待建（第 7 項）：`games/slots/web` 狀態層：已有舊版種子期時，ActivateSeed 收到版本組合不同的 `SEED_COMMIT_MISMATCH`，斷言提示出現、回待機、不自動送出第二個 ActivateSeed；`SEED_EXHAUSTED` 附帶版本不同、而且與附帶的生效版本一致的待啟用種子時同樣斷言，且待決的局清掉（附帶的資料違規時進入種子警示，斷言寫在「Spin 被拒而回待機」那一列） |
| 沒有已啟用種子期的第一次進入，版本切換造成的不符自動啟用 | 玩家還沒玩過任何版本，看到的第一個回報率就是新的（[game-rules §2.3](docs/spec/game-rules.md) 第 4 點、§10） | 待建（第 7 項）：`games/slots/web` 狀態層：沒有已啟用種子期時，版本組合不同的 `SEED_COMMIT_MISMATCH` 自動以新的 `client_seed` 啟用新的待啟用種子 |
| 要啟用的待啟用種子，版本組合等於同一則訊息的生效版本組合 | 伺服器換待啟用種子前一定先換成生效版本（[game-rules §8](docs/spec/game-rules.md)） | 待建（第 7 項）：`games/slots/web` 狀態層：送出 ActivateSeed 前（[game-rules §2.3](docs/spec/game-rules.md) 第 2 點）、待啟用種子被換掉時（第 4 點第 1 項），以及 Spin 被拒而回待機前（第 6 點，斷言寫在「Spin 被拒而回待機」那一列），待啟用種子與生效版本的版本組合不同，就進入種子警示、不送出；這項核對排在版本更新提示的關卡之前：`SEED_EXHAUSTED` 附帶的待啟用種子與已啟用種子期同版本、卻與附帶的生效版本不同時，即使提示成立，也進入種子警示，不停在原狀態。對照列（證明擋下的是核對本身，不靠提示成立）：沒有版本更新提示時，待機、要求換種子，記住的待啟用種子與生效版本的版本組合不同（Welcome 帶來不一致的資料），同樣進入種子警示、不送出。這樣進入的種子警示都不顯示重試鈕（第 5 點：重試用同一份資料核對，結果一樣不通過），提示成立與否都顯示「稍後重新整理」出路；之後收到的 VersionChanged 讓兩者一致、又沒有版本更新提示，而且連續不符次數未達上限時，重試鈕出現 |
| Spin 被拒而回待機等玩家確認版本更新之前，先確認待啟用種子等於生效版本、版本更新提示會出現 | 這兩列不送出請求，送出前的關卡看不到這份資料；提示不出現時旋轉沒被擋住，玩家會無限收到同一個拒絕（[game-rules §2.3](docs/spec/game-rules.md) 第 6 點、§8、§10） | 待建（第 7 項）：`games/slots/web` 狀態層：表格測試，序號用完（附帶的待啟用種子與已啟用種子期版本不同）與以版本更新拒絕各三列，已啟用種子期都是版本 A。序號用完：附帶的生效版本 A、待啟用種子 B（提示不成立），進入種子警示，不回待機、不送出，待決的局清掉；生效版本 C、待啟用種子 B（提示成立），同樣直接進入種子警示，不先回待機等玩家確認；生效版本與待啟用種子都是 B，回待機、提示出現。以版本更新拒絕：生效版本與待啟用種子都是 A（版本沒變卻拒絕），進入種子警示，原因是版本沒變卻以版本更新拒絕旋轉；生效版本 C、待啟用種子 B，進入種子警示，不先回待機；兩者都是 B，回待機、提示出現、旋轉被擋住。版本沒變卻拒絕的那一列，連續不符次數未達上限時的重試循環讓伺服器能挑結果（[game-rules §2.3](docs/spec/game-rules.md) 第 6.2 點、§6 定理 4 第 1 條），對應的斷言 #29 決定前不建。對照列：連續不符次數等於上限（之前連續不符到上限、重新整理之後還沒啟用成功過）時，同樣的輸入進入種子警示，不顯示重試鈕，顯示「稍後重新整理」出路 |
| 種子警示的出路：有重試鈕，或顯示 §2.3 第 5 點兩句出路之一；「確認新回報率」只在版本更新提示成立、而且待啟用種子與生效版本一致時使用；已啟用種子期核對不通過又沒有重試鈕時（不論換種子紀錄進行中或已結束），兩句都不顯示（不顯示出路的情況，待 #29 決定） | 出路之外沒有別的按鈕，選錯句子會卡住玩家；兩者不一致時叫玩家再確認新的回報率，確認一定會被送出前的核對擋回同一個警示，那句出路是假的；已啟用種子期核對不通過時，每次 Welcome 都核對同一個種子期（第 1.1 或 1.3 步），到不了待機。這時次數已達上限，重新整理後也沒有重試鈕，兩句都是假的；次數未達上限，重新整理後出現的重試會跳過新回報率的確認，被改寫的那一期還可能通過核對（§6 定理 4 第七條通道），所以刻意不引導（[game-rules §2.3](docs/spec/game-rules.md) 第 5 點） | 待建（第 7 項）：`games/slots/web` 狀態層：表格測試，原因不是已啟用種子期核對不通過，「提示成立／不成立」×「待啟用種子與生效版本一致／不一致」×「連續不符次數未達上限／等於上限」八格，每格各斷言重試鈕與出路：只有提示不成立、兩者一致、次數未達上限那一格有重試鈕、沒有出路文字；提示成立且兩者一致的兩格（次數未達上限、等於上限）沒有重試鈕、顯示「確認新回報率」；其餘五格沒有重試鈕、顯示「稍後重新整理」。次數：換種子紀錄已結束時，收到 Welcome（重新整理或重新連線）前後連續不符次數不變；SeedActivated 核對通過時歸零；換種子紀錄進行中、Welcome 第 1.1 步確認啟用已生效而且核對通過時也歸零。重新連線也會送出新的 `client_seed`：沒有已啟用種子期、換種子紀錄已結束、連續不符次數等於上限時，斷線後收到 Welcome，第 1.2 步不需要玩家動作就以新的 `client_seed` 送出 ActivateSeed；已有種子期時收到 Welcome 回到待機，玩家按「確認版本更新」或換種子之前不送出。不顯示出路（行為待 #29 決定）：已啟用承諾等於紀錄的期望承諾、玩家種子卻不同，入口分換種子紀錄進行中（SeedActivated 帶來）、已結束（Welcome 帶來），以及 Spin 的 `SEED_COMMIT_MISMATCH` 附帶的種子狀態三種，各做下面幾列；沒有註明時記憶體裡還有原本的已啟用種子期（同一個頁面內）、待啟用種子與生效版本一致。提示成立、次數未達上限：斷言沒有重試鈕、兩句出路都不顯示、顯示原因、承諾與兩邊的玩家種子（紀錄裡送出的、伺服器回報的）；斷線後重新連線收到 Welcome，再進入同一個警示、仍沒有重試鈕、不送出 ActivateSeed；重新整理（記憶體清空）後收到 Welcome，再進入種子警示、提示不成立、出現重試鈕。提示不成立、次數等於上限：重新連線與重新整理後都斷言再進入同一個警示、沒有重試鈕、兩句出路都不顯示、不送出 ActivateSeed。提示不成立、待啟用種子與生效版本不一致、次數未達上限：斷言沒有重試鈕、兩句出路都不顯示。記憶體裡沒有已啟用種子期（剛載入的頁面第一次收到 Welcome 就核對不通過）：斷言提示不成立；次數未達上限時有重試鈕，等於上限時沒有重試鈕、兩句出路都不顯示。第 1.1 或 1.3 步核對不通過時，斷言待啟用種子與生效版本照 Welcome 更新、已啟用種子期不更新，第 2 到 4 步不做（未確認的局不呈現、待決的局不重送）。對照列提示不成立、待啟用種子與生效版本一致、次數未達上限，斷言有重試鈕 |
| 啟用的種子期帶著玩家送出的 `client_seed` | 伺服器不得自行設定或修改玩家種子（GLI-19 v4.0 §5.5.3(b)(i)；[game-rules §2.3](docs/spec/game-rules.md)） | 待建（第 7 項）：`games/slots/web` 狀態層：SeedActivated、Welcome 或 Spin 被拒附帶的種子狀態中，`client_seed` 或版本組合與換種子紀錄不同時，進入種子警示、不允許旋轉。下面三列的行為待 #29 決定（[game-rules §6](docs/spec/game-rules.md) 定理 4 第六、七條通道），先照目前的規格斷言：沒有換種子紀錄時，Welcome 帶回已啟用的種子期，回到待機、標示「這一期不是在這個瀏覽器啟用的」、不擋；Spin 的 `SEED_COMMIT_MISMATCH` 附帶的已啟用種子期既不是紀錄的期望承諾、也不是送出前的已啟用承諾時，同樣標示、不擋，待決的局以同一局號在新的那一期重送；在已啟用種子期核對不通過的警示按重試時，新紀錄的「送出前的已啟用承諾」是記憶體裡的已啟用種子期（重新整理之後是空值），不是伺服器回報的那一期 |
| 種子期內版本組合固定 | 不能逐局切換版本（[game-rules §10](docs/spec/game-rules.md)） | 待建（第 5 項）：結算套件：切換版本後，舊種子期的 Spin 收到 `VERSION_CHANGED`、積分不變；同一個請求裡換掉的待啟用種子在拒絕後仍保留（§11.3 的唯一例外） |
| 同一種子期的序號從 0 起連續、不跳號（含並行衝突與換種子交錯） | 能跳號就能看了結果再決定用不用（GLI-19 v4.0 §5.5.3(c)） | 待建（第 5 項）：結算套件：Spin 與 Spin、Spin 與 ActivateSeed 反覆交錯後，每個種子期的序號仍是 0…n−1，所有局都通過驗算 |
| 每（玩家、款式）最多 1 局未確認 | [game-rules §6](docs/spec/game-rules.md) 不變量 5 | 待建（第 5 項）：結算套件：並行與重送下的性質測試 |
| 拒絕的檢查有固定順序；已結算的局號在任何狀況下重送都拿回原結果 | 用戶端要能依錯誤碼決定重送或放棄（[game-rules §6](docs/spec/game-rules.md)） | 待建（第 5、6 項）：結算套件：每種條件組合對應唯一錯誤碼的表格測試（第 5 項）；L3：已結算的局在每種拒絕條件下重送，都回原結果、餘額不變（第 6 項） |
| 局紀錄寫入後位元組不變；確認另記為 Ack 紀錄 | 只增不改；驗算要依紀錄的 `rules_version` 取規則（[game-rules §9](docs/spec/game-rules.md)） | 待建（第 5 項）：結算套件：Ack 前後局紀錄相同 |
| 用戶端局的狀態機：事件是封閉清單，每個（狀態、事件）都有唯一的下一個狀態，未列出的忽略並計數 | [game-rules §2](docs/spec/game-rules.md) | 待建（第 7 項）：`games/slots/web` 狀態層：全部狀態 × 全部事件的表格測試，每格斷言唯一的下一個狀態，未列出的組合斷言為不改狀態且計數；另有明確案例：`SEED_EXHAUSTED` 依待啟用種子的版本組合相同或不同，只走兩列之一、`UNAVAILABLE` 與 `RATE_LIMITED` 用完次數後要求重建連線、換種子中逾時與 `UNAVAILABLE` 都有出口、`UNSEEN_RESULTS` 帶回已呈現的局時只送 Ack、`VERSION_CHANGED` 讓版本更新提示出現並擋住旋轉 |
| 同一玩家、同一款式同時只有一條連線 | 避免兩個分頁各自補看與換種子（[game-rules §7](docs/spec/game-rules.md)） | 待建（第 6 項）：L3：第二條連線建立後，第一條以 `SESSION_REPLACED` 關閉 |
| 局號以玩家為範圍 | 別人送出同一個局號只會開自己的新局，拿不到別人的結果 | 待建（第 5 項）：結算套件：兩個玩家用同一個局號各得一筆紀錄 |
| 結果與網路無關 | 同一局號重送只會拿到同一個結果（GLI-19 v4.0 §6.7.2） | 待建（第 6 項）：L3：結算後斷線、重連、重送同一局號，結果與餘額不變 |
| 顯示的盤面就是停點算出的盤面 | 不得把輸的結果換成另一個輸的盤面（GLI-19 v4.0 §6.6.2(e)） | 待建（第 2、9 項）：`games/slots/internal/sim`：盤面只由停點與輪帶算出（第 2 項）；L4 比對畫面盤面與伺服器紀錄（第 9 項） |
| 停輪節奏與結果無關 | 不製造「差一格」的演出（GLI-19 v4.0 §6.7.1(a)(iii)） | 待建（第 7 項）：`games/slots/web`：同一個到達時間下，不同結果的停輪時間完全相同 |
| 贏分大於 0 但小於總押注時呈現為「回收」，不用中獎演出 | 不把淨輸呈現成贏 | 待建（第 7 項）：`games/slots/web`：結果呈現的表格驅動測試 |
| 引擎內沒有依款式名稱或 id 的分支 | 新款只加資料與機制 | 待建（第 2 項）：腳本：在 `games/slots/internal/` 的非測試檔搜尋各款式 id 字串，出現即失敗；建立後接進 L0 |
| 每個上架版本的版本雜湊都有對應的數學複核紀錄 | 改了資料沒複核不能上線 | 待建（第 3 項）：conformance：`docs/math-review/` 裡找得到每個上架版本的雜湊（本遊戲在第 3 項提出，專案擁有者接進 conformance） |
| 已出現在局紀錄的版本資料不刪、不改 | 驗算要能取回當時的資料 | 待建（第 4 項）：腳本：已發布版本的資料檔只能新增 |
| 第一款每輪相鄰兩格（含頭尾）符號不同 | 同一輪的視窗裡同一符號最多兩次、Wild 最多一個 | 待建（第 4 項）：第一款資料的測試 |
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
| 換種子的請求送出後 | 換種子是冪等的：要嘛已生效、要嘛沒有 | 重連後依 Welcome 判斷是否已生效：已生效就核對玩家種子，揭露的舊伺服器種子到紀錄頁看；沒生效就重送；待啟用種子被換掉時照 game-rules §2.3 第 4 點 | 待建（第 6 項）：L3 |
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
- 對象：[neon-orchard.md](docs/spec/titles/neon-orchard.md) 全文，加上 [game-rules §2.3、§4、§6（含定理 4 的殘留通道）、§8、§16 的版本切換頻率](docs/spec/game-rules.md) 與 [engine §5.3、§7](docs/spec/engine.md)；版本雜湊見 neon-orchard §11.1。
- 複核者：`math-reviewer`（模型與等級見 [docs/ai-workflow.md](../../docs/ai-workflow.md)），由專案擁有者安排。結論檔：`docs/math-review/neon-orchard-<日期>.md`，記下被複核的三個版本雜湊。
