# 驗證金字塔（L0–L6）

「沒有驗證就不合併」（[CONSTITUTION.md](../CONSTITUTION.md) 第 6 條）的具體內容。每層列出工具、斷言、指令、CI job、失敗門檻。
L0–L4 是合併門檻；L5 每夜與手動；L6 對起好的伺服器跑：映像 workflow 對剛建好的映像跑，部署後對預備環境再跑（見下方「L6」）。

## 總表

| 層 | 名稱 | 指令 | CI job | 典型時間 | 門檻 |
|---|---|---|---|---|---|
| L0 | 靜態檢查 | `make verify-l0` | `gate`（憲法閘門，最先跑）、`l0-static` | < 2 分 | 任何錯誤或警告即失敗 |
| L1 | sim 單元與性質 | `make verify-l1` | `l1-unit` | < 3 分 | 任一失敗 |
| L2 | 黃金重播 | `make verify-l2` | `l2-golden` | < 1 分 | 任一雜湊不符 |
| L3 | 進程內整合 | `make verify-l3` | `l3-integration` | < 5 分 | 任一失敗、race、洩漏 |
| L4 | 瀏覽器端到端 | `make verify-l4` | `l4-e2e` | < 6 分 | 任一失敗、去同步 > 0 |
| L5 | 壓測與 profile | `make verify-l5`、`make bench-report` | `l5-perf`（夜間／手動） | 10–30 分 | 不是合併門檻；效能變更以 benchstat 前後比較 |
| L6 | 部署後冒煙 | `make verify-l6 URLS="<遊戲>=<網址> …"`、本機 `make -C deploy smoke-local` | `image` workflow 的 `smoke`（amd64、arm64 各一） | — | 任一項未通過；宣告了 `server` 的遊戲漏給網址也算 |

`make verify-fast`：L0 快速子集（格式、`go vet -tags=integration`（整合測試檔也要編得過）、受影響套件的 golangci-lint、`tsc`；改到 Python bot 時加 ruff 與 pytest，改到工作流程時加 actionlint，改到 `scripts/` 或 `Makefile` 時加腳本測試；每次都跑 CI 只在 PR 跑的兩項 git 檢查：動到 sim 要附測試、提交訊息與作者信箱）＋ 受影響 Go 套件與 Vitest 相關檔的單元測試，目標 < 60 秒（2026-12-05 實測約 20 秒）。Claude Code 的 `Stop` hook 每次收工前執行。

逐款的驗證層（L1、L2、L4）只走訪 `games/<id>/game.mk` 的 `CAPS_<id>` 宣告了對應能力的遊戲：不設 `GAME` 時走訪所有宣告了該能力的遊戲，`GAME=<id>` 只對那一款，`GAME=` 空值直接報錯。L3、`lint-go`、`vuln` 跑 `./...`，不受 `GAME` 影響。同時跑多份（例如多個 worktree）時，`PORT_OFFSET=<n>` 把本機服務與測試的埠號錯開。`make new-game` 產生的空遊戲，逐款規則、sim 純度與 lint 要全過（`make test-scaffold`）。

## 證據表

回報與 PR「證據」欄用的表由 `scripts/verify-report.sh [fast|L0…L5|all]` 產生，不由模型整理（[ai-workflow.md](ai-workflow.md) §1 第 7 條）。

- 參數對應：`fast` = `make verify-fast`；`L0`…`L5` = `make verify-l0`…`make verify-l5`；`all` = L0–L4 逐層；不帶參數時依下一節「變更範圍 → 必跑層」以 `git diff --name-only main...HEAD` 加上未提交變更決定。
- 每一層逐一執行並記錄：指令全文、結束碼、耗時（秒）、結果（結束碼 0 才算「通過」）。
- 失敗的層（[驗收 z-verify-report-full](acceptance/z-verify-report-full.md)）：完整輸出存成 repo 根目錄 `verify-logs/<層>-<commit>-<時間>-<亂數>.log`（git 忽略；`VERIFY_LOG_DIR` 可改位置，腳本測試都指到暫存目錄），同一顆重跑不蓋掉；報告寫出檔名與行數、從完整輸出摘出的失敗行（帶行號，最多 40 行：Go 的 `--- FAIL`、`FAIL <套件>`、`panic:` 與測試檔的錯誤行，Playwright 與 vitest 的失敗列，腳本測試的「失敗」，make 的 `***`），再加最後 30 行。偶發紅時看摘出的失敗行或打開檔，不靠重跑。
- 輸出 Markdown：第一行 `### 驗證結果：全部通過` 或 `### 驗證結果：N 項失敗`（三級標題：報表要原樣貼進 PR 的「## 證據」段落底下，二級標題會把那個段落切斷，見 lessons L-019）；接著 `| 層 | 指令 | 結果 | 結束碼 | 耗時 |` 表；再來每個失敗層的片段（`#### <層> 失敗輸出`：完整輸出的檔名、失敗行、最後 30 行）；最後一行列出 commit（`git rev-parse --short HEAD`，有未提交變更時加 `-dirty`）。
- 任一層失敗時腳本結束碼為 1。

## 變更範圍 → 必跑層

| 變更觸及 | 必跑 |
|---|---|
| `docs/**` 以外的任何檔案 | L0 |
| `games/memory-rush/internal/sim/**`、`games/memory-rush/shared/**` | L0、L1、L2、L3、L4 |
| `games/memory-rush/internal/room/**`、`games/memory-rush/internal/match/**`、`games/memory-rush/cmd/**` | L0、L1、L3、L4 |
| `games/memory-rush/internal/api/**`、`games/memory-rush/internal/store/**`、`games/memory-rush/db/**` | L0、L3 |
| `proto/**` | L0（含 buf breaking）、全部 |
| `platform/**` | 所有遊戲的 L0–L4 |
| `games/memory-rush/web/src/state/**`、`games/memory-rush/web/src/net/**` | L0、L1（Vitest）、L4 |
| `games/memory-rush/web/src/view/**`、`games/memory-rush/web/src/ui/**` | L0、L4 |
| `games/memory-rush/bots/python/**` | L0（ruff）、L1（pytest）、L3（`make bot-py`） |
| 效能相關（PR 標題 `perf:`） | 上述 + L5，並附結果檔 |

CI 以路徑過濾決定跑哪些 job，但 `main` 上每次都全跑。

## L0 靜態檢查

| 工具 | 斷言 | 指令 |
|---|---|---|
| gofumpt、Prettier | 無格式差異 | `make fmt-check` |
| golangci-lint v2（含 depguard、staticcheck） | 0 個問題 | `make lint-go` |
| govulncheck | 主模組與每個工具模組（`tools/go.mod`、`tools/*/go.mod`）都 0 個可達漏洞 | `make vuln` |
| `scripts/check-sim-purity.sh` | sim 無浮點、無 goroutine、無 map 走訪 | `make lint-sim` |
| `tsc`（7.x）`--noEmit` | 0 個錯誤 | `pnpm -C games/memory-rush/web typecheck` |
| ESLint（typescript-eslint，6.x API） | 0 錯 0 警告 | `pnpm -C games/memory-rush/web lint` |
| dependency-cruiser | 0 違規 | `pnpm -C games/memory-rush/web depcheck` |
| knip | 無未使用檔案／匯出／依賴；無金流 SDK | `pnpm -C games/memory-rush/web knip` |
| buf lint / buf breaking | 0 問題；對 `main` 無破壞性變更 | `make proto-check` |
| 產生碼漂移 | `make proto sqlc` 後 `git diff --exit-code` | `make gen-check` |
| `check-versions.sh` | 設定檔釘選版本 = references.md | `make check-versions` |
| 無金流（憲法第 12 條） | 依賴與鎖檔不含已知的金流、內購、廣告 SDK（`check-no-payment.sh`） | `make check-no-payment` |
| 文件與程式一致 | lessons「已強制」的強制手段存在；教訓檔 `docs/lessons/<編號>.md` 的檔名與標題的編號相符、一檔只有一條、入口頁 `docs/lessons.md` 程式碼區塊以外不得有條目標題（`check-lessons.sh`）；指標表與程式註冊的指標一致；文件提到的 Go 測試名都存在（`check-doc-tests.sh`） | `make check-docs` |
| repo 層腳本的回歸測試 | `scripts/*.test.sh` 全部通過（新增的自動納入）；每支在誘餌 repo 裡跑（工作目錄與 `GIT_DIR` 都是誘餌），跑完誘餌的分支、HEAD、reflog、設定檔與工作樹都不變；一支失敗不中斷，全部跑完才判定（`run-script-tests.sh`）。執行器自己的測試 `run-script-tests.test.sh` 先在執行器外直接跑一次，執行器把失敗吞掉時才看得到；兩支都跑完才判定 | `make test-scripts` |
| 動到 sim 要附測試（憲法第 5 條） | 分支相對 HEAD 與 `origin/main` 分岔點的變更（本機含未 commit 與未追蹤的檔）動到某款遊戲的 sim 原始碼時，同一款的測試或 testdata 也有變更；在 main 上或沒有 `origin/main` 時略過並印原因。CI 只在 PR 跑同一個目標，基準是 `origin/<基準分支>`（`PR_BASE`，不略過，只看 commit）；`CI=true` 而沒有 `PR_BASE` 時失敗 | `make check-sim-tests` |
| 提交訊息與作者信箱（憲法第 11、15 條） | 分支上每顆非合併 commit 符合 Conventional Commits、`fix` 帶 `Lesson:` 行且編號有教訓檔、作者與提交者是 GitHub noreply；基準同上，分支還沒有 commit 時略過並印原因。CI 在 PR 跑，推上 `main` 時也跑（基準是推送前的那顆：squash 的訊息是合併時寫的，PR 裡查過的不算數） | `make check-commit-msgs` |
| PR 說明與標題（憲法第 7、11 條） | 說明有六段與 `scripts/verify-report.sh` 的證據表、驗收條件連到的檔存在；標題符合 Conventional Commits（squash 後就是 `main` 上的第一行），`fix` 的說明有 `Lesson:` 行。改說明或標題也會重跑。本機沒有 PR 資料，不在 verify-l0 | CI `pr-text.yml`；本機 `PR_BODY=… scripts/check-pr-evidence.sh`、`PR_TITLE=… PR_BODY=… scripts/check-pr-title.sh` |
| 正式建置無 test hook | `dist/` 內只給測試建置的字樣 0 筆（`scripts/check-dist.sh` 的表：搶記憶體的 `__MR_TEST__`、老虎機的 `test_seed`） | `make web-build-check` |
| ruff | Python bot 0 問題 | `make lint-py` |
| actionlint | GitHub Actions 工作流程 0 問題；`uses:` 全部釘 commit SHA（`check-versions` 檢查） | `make lint-ci` |

細節與豁免政策見 [static-analysis.md](static-analysis.md)。

## L1 sim 單元與性質

對應 [game-rules.md](../games/memory-rush/docs/spec/game-rules.md) §10 的四個定理，以及跨語言一致性。

| 斷言（搶記憶體） | 測試 | 規格 |
|---|---|---|
| 每 tick 結束 `Σchips + escrow + house = 4000` | `TestLedgerConservation`（性質：200 個種子 × 隨機輸入 × 1800 tick） | 定理 1 |
| `chips ≥ 0` | 同上 | 定理 2 |
| 每種目標「每次命中」期望派彩恰為 0.96 × bet | `TestRTPExhaustive`：對 10^6 個 `ppm` 值逐一走結算函式 `combat.Settle` 與帳本（翻新貨再乘真假 10^6），結果以整數比較 | 定理 3 |
| 大量命中後 RTP 收斂 | `TestRTPConvergence`：每種 2 個固定種子 × 10^6 次命中（共 10^7 次），容許誤差 = 4σ（σ 由 §10 變異數表推導，並先核對表值） | 定理 3 |
| 單段掃掠的最早交點：穿過、相切、起點在圓內或圓周上、遠離、段尾、目標迎面或同速 | `TestSweep`（期望值由整數規格手算） | §7 |
| 碰牆拆段：各段相接、涵蓋整個 tick、在場內、牆面連續 | `TestCrossing`、`TestPiecesFoldAtWalls`（全部座位 × 每 7 個角度 × 整個壽命） | §7 |
| 同顆子彈取交點最早者、同時取 `target_id` 最小；子彈依 ID 處理，擊殺後目標當場移除 | `TestHitPicksEarliestIntersection`、`TestHitTieGoesToSmallerTargetID`、`TestBulletsSettleInIDOrder` | §7 |
| 行情換成任意函式不改變籌碼結果 | `TestMarketIndependence`：同種子同輸入，行情替換為常數與隨機，比對所有 tick 的帳本 | 定理 4 |
| 同種子同輸入 → 同雜湊 | `TestDeterminism`，`-count=20 -race` | 憲法第 2 條 |
| 穩態 `Step` 零配置 | `TestStepAllocs`（`testing.AllocsPerRun == 0`） | 憲法第 2 條 |
| 三角表、路徑檔內容固定 | `TestTablesHash`（SHA-256 比對） | §3、§5 |
| PRF、uniform、路徑公式、子彈 fold、雜湊：Go = TS | 共用向量 `games/memory-rush/shared/testdata/{prf,path,bullet,hash}_vectors.json`，Go 與 Vitest 各跑一次 | netcode §7 |
| 行情（每一 tick，含事件漸變）、生成序列、擲骰、翻新貨真假：Go = TS | `market_vectors.json`：每 100 tick 抽樣（失敗時好讀）＋整條曲線的 SHA-256（`market.Curve.Digest`，鎖住抽樣之間的漸變） | §8 |
| 開火驗證每個拒絕原因 | 表格驅動 `TestFireValidation` | §4 |
| 生成排程只依 `(seed, tick)` | 隨機輸入兩組，比對 `Spawned` 序列 | §5 |
| 解碼與 Step 不會 panic；開火欄位原樣進模擬 | `FuzzDecodeClientMessage`（`games/memory-rush/internal/room`）、`FuzzStep`（CI 30 秒） | — |

指令：`go test -race -count=1 ./games/memory-rush/internal/sim/... ./games/memory-rush/internal/botai/...`、`go test -run=^$ -fuzz=FuzzStep -fuzztime=30s ./games/memory-rush/internal/sim`、`pnpm -C games/memory-rush/web exec vitest run`。

## L2 黃金重播

- `games/memory-rush/testdata/golden/*.replay.pb`：至少 5 局（無人開火、bot 全速、全押 5、頻繁被拒、Boss 期間集中射擊）。
- 斷言：`replay(log)` 在每個 20 tick 檢查點與最終雜湊都一致；表頭 `rules_version` 與 `sim.RulesVersion` 一致，不一致直接失敗並提示走 `/spec-change`。
- 新遊戲第一次建立黃金重播用 `make golden-init GAME=<id>`：已有黃金檔就拒絕。之後的更新只能經 `make golden-update`（Claude Code `ask` 規則保護），PR 必須說明哪條規則改了。
- 指令：`go run ./games/memory-rush/cmd/replay verify games/memory-rush/testdata/golden/*.replay.pb`；前端同樣以 TS 重算一級驗牌項目比對（D4 起）。
- 重產要在 linux/amd64、預設 `GOAMD64=v1` 上做（CI 的架構）。錄製時的開火輸入由 `games/memory-rush/internal/botai` 決定，它用浮點與 `math.Atan2`／`math.Hypot`：arm64 的編譯器會把 `a + x*y` 自動合併成單一乘加指令，amd64 在 `GOAMD64>=3` 時也會（Go 1.27.4 `src/cmd/compile/internal/ssa/_gen/{ARM64,AMD64}.rules`），`math.Hypot` 也有各架構的組合語言版本。換機器重產，輸入序列可能不同、檔案整批變動。**驗證**不受影響：輸入已錄在檔裡，模擬本身是整數。

## L3 進程內整合

在單一 `go test` 進程內啟動完整伺服器（`games/memory-rush/internal/app`），用 `games/memory-rush/cmd/bot` 的同一套用戶端程式（`games/memory-rush/internal/botclient`）連線。測試在 `games/memory-rush/internal/app/*_integration_test.go`，以 `-tags=integration` 開啟。

| 情境（搶記憶體） | 斷言 |
|---|---|
| 4 bot 打完一局 | 收到 `RoundResult`；`sha256(seed) == seed_commit`；伺服器重播雜湊 = 用戶端鏡像雜湊；去同步 = 0；結果已落庫 |
| 掛在網址前綴底下 | 伺服器前面模擬 edge-caddy 的 `handle_path`（`http.StripPrefix`，前綴以外 404），bot 的服務根是 `…/memory-rush`：`ws_url` 不以 `/` 開頭，4 bot 打完一局、以 1000 關線、最終雜湊一致（`TestFourBotsPlayFullRoundUnderPathPrefix`，protocol.md §4「網址的基準」） |
| 惡意 bot：非法角度、超速、押注 3、偽造 `client_seq`、超大訊息、未知 oneof | 全數被拒或關線（碼依 protocol.md §5–6）；籌碼不變；其他玩家不受影響 |
| 慢用戶端（停止讀取） | 開局之後才停止讀取（倒數 3 秒不送訊息，lessons L-915）；寫入期限 2 秒加一個 tick 內觸發踢除並計數，在寫入期限加兩個 tick 時檢查；重連後以快照追上；其他連線的 Frame 間隔恆為 50 ms |
| 斷線重連 | 座位保留；預測子彈依 netcode §6 處理；`client_seq` 接續 |
| 同座位雙連線 | 舊連線 4009 |
| 優雅關機 | 進行中局打完並落庫；新配對收到 `SHUTTING_DOWN` |
| 公開埠 | `/metrics`、`/debug/pprof` 回 404 |
| WebSocket 的 Origin | 別的網站、白名單的子網域在升級時回 403；同源、白名單、沒帶 Origin 的非瀏覽器用戶端照常升級（`TestWebSocketOriginCheck`） |
| 前端靜態檔 | dist 裡指向外部的符號連結、編碼過斜線的 `/v1%2f…` 都不送出內容；前端目錄開不了時啟動失敗（`TestStaticAndUnknownPaths`、`TestServedWebDirBlocksSymlinkEscape`、`TestNewFailsWhenWebDirMissing`，lessons L-017） |
| 重複配對 | 同一位玩家反覆呼叫配對不會多開房；已入座者立刻拿回原座位（`TestRepeatedJoinDoesNotOpenRooms`） |
| 慢速請求本文 | 只送標頭、不送本文的請求在 5 秒讀取期限到時回 400（`TestSlowRequestBodyIsCutOff`） |
| 關機總期限 | 落庫卡住時關機仍在總期限內結束，並記下沒落庫的局數（`TestShutdownStaysWithinTotalDeadline`、`TestShutdownLogsUnpersistedMatches`） |
| goroutine 洩漏 | 每個情境的 synctest bubble 離開前所有 goroutine 都已結束；整個套件結束時 `goroutineleak` profile 為 0 |
| 真實局終結果落庫 | 一局（含 bot 座位）的結果寫進 PostgreSQL 滿足所有約束，排行榜只有真人、重播可讀回 |
| 跨語言 | `make bot-py`：腳本自己起伺服器（記憶體儲存），兩個 Python bot 加兩個伺服器 bot 打完一局；斷言種子承諾相符、以 1000 關線。Python 端的純邏輯（序號不倒退、只在可開火階段開火、角度在座位範圍內）由 `make test-py` 在 L1 測 |

計時情境用 `testing/synctest` + `httptest.NewTestServer`（記憶體網路）：2026-12-05 實測 coder/websocket 在 bubble 內能握手與收發，一整局 1800 tick 約 0.3 秒，Frame 間隔在假時鐘下恰為 50 ms，可以做精確斷言。

- 記憶體網路預設緩衝無上限，伺服器的寫入永遠不會卡住。慢用戶端情境要從自己的 transport 拿到底層連線，呼叫它的 `SetReadBufferSize(0)`（`internal/nettest.Conn` 的方法，以介面斷言取得）。
- 「睡一段時間再檢查」的檢查時刻，不能和伺服器某個計時器到期落在同一個假時鐘時刻：synctest 只保證時間不早走，同一刻醒來的 goroutine 誰先跑由排程決定，機器忙時才會輸（lessons L-915）。檢查時刻從規格的常數算，和最晚的到期時刻至少隔一個 tick。
- bubble 內不能用真實網路，所以 PostgreSQL 不進 bubble：落庫情境在 bubble 內打完一局並記下要落庫的內容，離開 bubble 後再寫進資料庫驗證。
- bubble 內不能呼叫 `t.Run`；表格情境改用迴圈加 `t.Log` 標出情境名稱。

資料庫：用 `make db-up` 起的 podman PostgreSQL（`MR_DATABASE_URL`），每個測試開一個新 schema 套用遷移、結束時刪掉（`games/memory-rush/internal/store/storetest`），可平行跑。不用 testcontainers：這台開發機只有 rootless podman，少一層相依。CI 用 service container 提供同一個 `MR_DATABASE_URL`；GitHub Actions 會設 `CI=true`，Makefile 據此不起 podman（`DB_DEPS`）。記憶體版與 Postgres 版跑同一組契約測試；單元測試（不帶 tag）只跑記憶體版。

指令：`go test -race -count=1 -tags=integration ./...`、`make bot-py`。

## L4 瀏覽器端到端（Playwright）

`VITE_TEST_HOOK=1` 建置（`games/memory-rush/web/dist-test`）+ 本機 `bin/server`（`MR_TEST_MODE=1`、記憶體儲存、`MR_MATCH_WAIT_MS=3000`），由 `games/memory-rush/web/playwright.config.ts` 的 `webServer` 啟動；`workers: 1`。四個 browser context 同房（不足由 bot 補）。`prefix` 專案另外以 `go run` 起剝前綴代理（埠 19080 + `PORT_OFFSET`）。

| 測試（搶記憶體） | 斷言 |
|---|---|
| `four-players.spec.ts` | 四頁都載入、填好名稱後才一起按開始（`joinTogether`），四頁同房、座位各不相同；每秒取四頁都已套用的快照 tick `t`，四頁的 `hashAt(t)` 都等於伺服器 `/debug/hash?room=…&tick=t`（只在測試模式開啟），整局至少比到 80 個點；全程 `desyncCount() == 0`；`hashAt(1800)` 等於 `RoundResult.final_state_hash`；錯誤計數 0；按「我要驗牌」六項全過 |
| `fire-predict.spec.ts` | `fire()` 前後在同一個 JS 工作內取樣：權威籌碼不動、`displayChips` 已扣押注、預測狀態為 `pending`；1 秒內綁定 `bullet_id`；連發 5 顆（每發前先等過本地開火間隔）全被接受；過一個快照後去同步 0，同一份取樣裡 `displayChips` 等於權威籌碼 |
| `reject-rollback.spec.ts` | 以 `fireUnchecked` 在同一 tick 送兩發（本地預檢會擋，所以繞過），同一瞬間 `displayChips` 扣兩發 → 兩發都有結果後取樣：第一發綁定、第二發的預測標成 `rejected`（`RATE_LIMITED`），取樣時第一發還沒到期（子彈壽命，game-rules §4），`displayChips` 等於同一瞬間的權威籌碼，權威籌碼扣掉派彩後只少了第一發的押注；過一個快照後去同步 0（拒絕也推進 `last_client_seq`）；之後照常開火、序號接續。原本寫的「籌碼不足」需要先輸光籌碼、在 L4 時限內做不到，改用冷卻；太快被退時押注鈕不抖，押注不合法被退才抖 |
| `reconnect.spec.ts` | (1) `context.setOffline(true)` 斷網 3 秒，沒在開火與全程按住連射各一次：tick 停住、1 秒看門狗觸發重連；恢復後連線回到 open、下一個快照點雜湊等於伺服器、去同步 0。(2) 有一發在途時以 `dropConnection()` 主動斷線 → 重連成功、雜湊一致；重連後的序號大於斷線前送出的任何一發且被接受（lessons L-003） |
| `hold-fire.spec.ts` | 不走 `fire()`，從輸入一路驗到伺服器（art-direction §8）：(1) 真實滑鼠按住 1 秒打出 4～6 發，放開後 0.5 秒內不再多開；(2) 真實鍵盤按住空白鍵 1 秒同樣 4～6 發；(3) 冷卻中連點三下打出 2 發：第一下立刻開、後兩下合成補開的一發。這段在頁面內同一個 JS 工作對場地送三組指標事件：用 Playwright 的真實輸入，三下之間隔著每個事件的往返，機器忙時會超過冷卻（本機實測 242 ms）；三下仍超過 200 ms 就直接失敗並說明。每一段之後等全部綁定：沒有任何一發被伺服器退回（尤其不是 `RATE_LIMITED`），去同步 0；另一條：滑鼠左右鍵交錯放開、按著 Option 放開空白鍵（lessons L-703）也會停火 |
| `verify-seed.spec.ts` | 打完一局；開局就按下空白鍵、一路按著撐到結算，接著在「再來一局」上按住滑鼠：按多久按鈕都不開放，放開也不會按到；停手後開放、焦點在「再來一局」；押注鈕停用、矮視窗下動作列看得到（art-direction §7、§8）；「再來一局」在「我要驗牌」右邊、同一列、主要外觀、右緣貼著面板內緣（art-direction §7）→ 結算面板出現（自己那一列高亮）→ 按「我要驗牌」→ `commit`、`market`、`spawn`、`roll`、`refurb`、`score` 六項 `data-ok="true"`；去同步 0 |
| `mobile.spec.ts` | `iPhone 15 landscape`、`Pixel 7 landscape` 裝置描述檔（以 Chromium 執行）：押注按鈕 ≥ 44×44、點選押注生效、觸控按下即開火並被接受；第一指按著連射時第二指能換押注；觸控被系統取消就停火，之後點一下只開一發；按住時第二指不搶瞄準與連射、失焦與轉成直向都停火；改成直向時顯示「請轉橫向」 |
| `fx.spec.ts` | 擊破演出（docs/acceptance/m-fx-memory-rush.md）：在 `?gallery=1` 用 `demoFx` 走對局同一條路播，讀 `fxStats`：自己打下 Boss 才滿版、開頭 1 秒內按空白鍵不收掉、1 秒後按才在 150 ms 內收掉壓暗與大字而金幣照飛；別人的大獎只有座位區提示；分級的金幣枚數與文字；Boss 警告 2.5 秒後收掉；送 `visibilitychange` 後全部收掉不補播；減少動態沒有粒子、金幣與震動；手機橫拿尺寸截圖。閃光量測用 `fxProbe` 停下畫面時鐘逐幀讀像素，任何區域 1 秒內亮暗反轉不超過 6 次（量法與實測數字在 art-direction §8） |
| `placeholder-visual.spec.ts` | `?gallery=1` 靜態畫面截圖比對（容許 1%）；基準圖在 `games/memory-rush/web/e2e/placeholder-visual.spec.ts-snapshots/`，素材刻意改變時以 `--update-snapshots=all` 重產並審過 |
| `prefix.spec.ts` | `prefix` 專案：頁面開在 `/memory-rush/`，中間經過剝前綴代理（`games/memory-rush/cmd/stripprefix`，模擬 edge-caddy 的 `handle_path`，前綴以外一律 404）。打完一局、驗牌六項全過、去同步 0、錯誤計數 0；沒有任何請求打到前綴以外，WebSocket 連到 `/memory-rush/v1/ws`（protocol.md §4「網址的基準」） |

| 測試（百家樂） | 斷言 |
|---|---|
| `verify.spec.ts` | 驗算面板（docs/acceptance/h-verify.md V5、V7）：(1) 從一局開頭看起、押莊 100、等到開牌，從右上「紀錄」打開那一局按「驗算這一局」：整局「相符」、四項都相符、派彩寫「1 注照賠率都對」；按牌那一項（「看怎麼算」）只展開那一項；Esc 關閉、焦點回到「紀錄」。(2) 視窗 844×390（手機橫放的最小尺寸）：`page.routeWebSocket` 在瀏覽器和伺服器之間把那一局的發牌訊息換掉一張（莊的第 2 張），從路單打開：整局「不符」、結論說「莊的第 2 張被換過」與「勝負沒有變」、牌那一項排第一且框出兩張（字沒被裁，lessons L-817）、承諾仍相符；捲動位置是 0，結論與四項的底都在捲動區裡（第一屏看得完） |
| `notice.spec.ts` | 每個畫面都看得到純積分聲明（docs/acceptance/h-points-notice.md）：U1 五種視窗尺寸各一位玩家同桌，依序量載入中、下注中（押了一注）、離開確認、發牌中、結果、驗算面板的清單與結果、網路不穩、本局作廢、牌桌暫停、重新連線中、在別的分頁開著、有新版本；判斷用 tools/uicheck 的 notice 規則（存在、看得見、在畫面內、中心點最上層是它自己、字級不小於 12px）。異常的畫面在瀏覽器和伺服器之間做：擋住伺服器訊息、丟掉 Pong、送假的作廢與暫停訊息、用關線碼關掉連線；遮罩類的在量之前和量之後標題都要是那個畫面 |
| `weak-network.spec.ts` | 弱網路門檻（docs/acceptance/h-weak-network.md W1–W5）：tools/netsim 的四種網路條件各一位玩家同桌三局，每局在收注時間的開頭、中間、截止前不到 1 秒各押一注（最後一注由頁面自己按確認，時機是「伺服器截止前 600 ms」與「介面截止前 150 ms」較早的那一刻；介面截止讀自測試建置的 `window.__BACCARAT_TEST__`，L-828），另在伺服器截止前 70 ms 再試一次（應該送不出去）；伺服器的實況取自 netsim 和伺服器之間（`e2e/net.ts`）。連線只開一次；連上後沒有重連或遮罩的畫面，基準、輕度、中等也沒有「網路不穩」；每局結果階段結束前畫面的積分、結果那句、三區的籤和伺服器的結果一致；伺服器收到的每一注都有回覆、結果階段前沒有「送出中」；輕度與中等沒有晚到。另一位在中等條件下每局斷網 5 秒兩次（跨截止、跨下一局開局），恢復到畫面的階段追上伺服器的 p95 不超過 2 秒、期間不重連。第二條：中等條件下扣住兩個 Pong 各 0.8 秒，介面依規格提早 600 ms 以上停用，最後一注照樣在介面截止前按到、被收下（固定在伺服器截止前 600 ms 押，3 次紅 3 次） |
| `show.spec.ts` | 一局的演出（docs/acceptance/h-fx-baccarat.md，規格 art-direction.md §6.1）：發牌訊息換成閒補牌的五張牌，勝方照伺服器的那一局。(1) 停止下注、先翻閒再翻莊、報點；瞇牌按住慢慢掀開、放開就停、直接開；籌碼飛過之後積分與路單才在同一刻變。(2) 沒按住照常翻開；略過直接到最後。(3) 發牌中重新整理不補播。(4) 減少動態：籌碼不飛、牌只淡入、瞇牌分三段。(5) 發牌中與瞇牌中打開「紀錄」裡的這一局，逐格比：畫出的牌不比牌桌多，勝負、輸贏與路單按鈕的文字都等籌碼到了才出現。(1) 一律讓下注的籌碼飛 2 秒（`slowBetChip`），記錄要等它停下才開始，不會把它當成派彩的籌碼（L-827） |
| `disconnect.spec.ts` | 斷線時的行為（同一份驗收 D1–D6，規格 table.md §9）：基準網路下一位玩家在一局的各個時機被切斷（netsim 的 cut），另一位一直連著提供開局時刻。按確認前（籌碼收回、不送出）；送出後伺服器收到、回覆沒送到（重連後顯示已收下）；送出後伺服器沒收到（提示沒有送到、沒有扣積分，積分不變）；發牌中（每個畫面翻開的牌不早於伺服器的翻牌時刻；接回來之前最晚到先閒後莊的時刻，由 `SHOW` 的常數逐張算，一直連著的旁觀者整局也照這個上限量；接回來之後符合翻牌時刻）；結果展示中（結果、籤與積分和伺服器一致）；錯過一整局（「上一局…」與快照一致）。伺服器收到的注沒有重複，沒收到的那注始終沒補送 |

百家樂的 L4 由 `games/baccarat/web/playwright.config.ts` 起 `bin/server`（`MR_TEST_MODE=1`、記憶體裡的積分；埠 18180、管理埠 9190，加 `PORT_OFFSET`，和搶記憶體錯開）。一局約 21 秒，十個測試合計約 7 分（弱網路與斷線兩個各要看三、四局）。截圖與閃光量測不屬於 L4：`games/baccarat/web/playwright.shots.config.ts`（四種視窗尺寸加平板直拿）。

要互相比較的值（籌碼、鏡像狀態）一律用 `e2e/helpers.ts` 的 `sample()`／`sampleAround()` 在同一個 JS 工作內讀：兩次 `page.evaluate` 之間會處理新到的 Frame。擊破演出用 `runFx()` 在頁面裡一次播完並讀：演出照畫面時間走，分成兩次呼叫的話，畫得慢時讀到之前金幣已經落袋。多頁同房用 `joinTogether()`：頁面載入的時間不能算進 3 秒的湊人窗。三條都有 ESLint 規則擋舊寫法（lessons L-040）。
失敗時保存 trace、影片；`four-players` 另附四頁的 `publicState()`。
指令：`corepack pnpm -C games/memory-rush/web exec playwright test`（瀏覽器：`corepack pnpm -C games/memory-rush/web exec playwright install chromium`）。

### 平台模組的頁面（`platform/<模組>/e2e`）

GM 主控台（`platform/gm/e2e`，驗收條件 [g-gm-console-e2e.md](acceptance/g-gm-console-e2e.md)）：`make l4-platform-gm` 先建 `bin/gm-server`，每個測試再自己起一個（`MR_STAGE=next`、記憶體替身的帳本、埠 18500 + `PORT_OFFSET` + 2 × 平行編號）。不共用一個服務：服務每個來源每分鐘只收 10 次登入、30 次寫入，資料也會互相影響。五個測試帳號的金鑰每次在測試行程裡現場產生，寫到磁碟的只有雜湊（暫存的帳號設定檔，測試結束就刪）。回應弄丟的情況用 `page.route` 先把請求送到服務、再把回應斷掉。

| 測試（GM 主控台） | 斷言 |
|---|---|
| `signin.spec.ts` | 格式錯誤標在欄位下方且不送出；金鑰錯一律「帳號或金鑰不對」並清掉金鑰欄；成功進工作台、重新整理仍登入；登出後分頁裡沒有權杖、服務也不再收；服務重開後下一個請求回到表單並說明 |
| `roles.spec.ts` | 四種角色的導覽項目；核准與檢視看不到「調整積分」並寫明原因；切換導覽只顯示選中的那一頁 |
| `drawer.spec.ts` | 焦點進金額、Tab 不會落到抽屜外的頁面元件、Esc 回到「調整積分」；三種尺寸送出鈕不用捲就在畫面內、取消在左；金額的寫法、上限、超過 2^53、服務的上限少了任何一項一律擋；扣回超過餘額、原因空白或有控制字元擋下；擋下時沒有送出請求 |
| `submit.spec.ts` | 直接生效後餘額與清單更新；超過門檻成為申請、待決筆數加一；回應弄丟時鎖住欄位、同一個編號重送只記一次；放棄後照服務的餘額 |
| `requests.spec.ts` | 核准確認寫出餘額變化；駁回理由空白不送；自己提的與客服沒有按鈕；一次只確認一筆；決定的回應弄丟時同一個編號重送 |
| `audit.spec.ts` | 新的在上面；「記帳中」與結果互相標出序號；「重新整理」只抓上次之後的 |
| `layout.spec.ts` | 三種尺寸：整頁不用左右捲；每段看得到的字對實際背景（半透明的底一層層疊上去）的對比到門檻 |

截圖：`make gm-shots`（`playwright.shots.config.ts`，不屬於 L4）重截 `platform/gm/screens/` 的登入表單與工作台。

### 老虎機

`VITE_TEST_HOOK=1` 建置（`games/slots/web/dist-test`）+ 本機 `bin/server`（`MR_TEST_MODE=1`、記憶體帳本、固定伺服器種子 `MR_TEST_SERVER_SEED`），由 `games/slots/web/playwright.config.ts` 的 `webServer` 起，埠的基準是 18280（加 `PORT_OFFSET`）。固定伺服器種子只在測試模式、綁本機時收（`config.loadTestSeed`）；網址帶 `test_seed` 時測試建置用它當玩家種子（`src/app/testSeed.ts`，正式建置不含），兩者合起來每一局的結果事先就定了。桌機 1280×720 與 `Pixel 7 landscape` 各跑一次。

預備站的設定另起第二個 `bin/server`（`MR_STAGE=next`，埠的基準 19280），只開預備環境的款式由它載入；`e2e/staging/` 底下的測試打它，跑桌機 1280×720、`Pixel 7 landscape`（863×360）與 `Pixel 7`（直拿）三種，前兩個專案不跑這個資料夾。

| 測試（老虎機） | 斷言 |
|---|---|
| `notice.spec.ts` | 純積分聲明在主畫面、說明、紀錄看得到，文字等於 `index.html` 的聲明；同一個玩家在另一個分頁打開時，原本的分頁停下來，停止畫面也有聲明（憲法第 12 條） |
| `fixed-seed.spec.ts` | 兩個互不相干的新玩家用同一組固定種子，第一局的承諾、玩家種子、盤面與事實欄完全相同；沒有測試掛勾的建置時失敗 |
| `staging/hold.spec.ts` | 第三款按「旋轉」到鎖定重轉（玩家種子在 Go 端找，序號 0 觸發：6 顆共 725，第 1 轉新鎖 1 格、次數補回 3，收下 7 顆共 775）：觸發那一行與大字；播放中主鈕是能按的「快停」、「略過全部」看得到能按；播放中主畫面不超出視窗、上列不重疊、招牌不被切、轉輪頂端和閒置時相同（L-1601）；第 1 轉的剩餘次數與補回；結束那行、大字與鎖住的格子；紀錄頁觸發加 4 轉、累計和總贏分一致。播放中按「略過全部」直接顯示最後的盤面。播放中重新整理：直接是結束的那一盤，主鈕沒出現過「快停」、觸發那一行沒出現過、轉輪每輪只動一次，再整理一次不再呈現；播放中關掉分頁再打開：補看的局標「斷線期間完成的局」、不播鎖定重轉（L-1604） |
| `staging/cascade.spec.ts` | 第四款按「旋轉」到連消（共用的固定玩家種子，前端驗算程式算得出：序號 1 是企鵝 3 連 18、第 1 次掉落在 ×2 又中 6、第 2 次沒中，共 24，是「回收」）：播放中主鈕是能按的「快停」、「略過全部」看得到能按；播放中主畫面不超出視窗、上列不重疊、招牌不被切、轉輪頂端和閒置時相同（L-1601）；第 1 次掉落後倍數軌亮 ×2、說明寫「3 × 2 = 6」；結束那行與大字；紀錄頁兩次掉落、贏分明細加起來是總贏分。播到一半重新整理：直接是最後一盤與「掉落 2 次 · 回收 24」，主鈕沒出現過「快停」、「基本局」那一行沒出現過、轉輪每輪只動一次，送確認，再整理一次不再呈現（L-1604）。播放中按「略過全部」直接顯示最後一盤（序號 5） |
| `staging/layout.spec.ts` | 每一款閒置時主畫面不超出視窗、上列元件兩兩不重疊、招牌的字不超出自己的框（L-1601）；新增一款就加一列。直拿時接管主鍵的款式（第三、四款）從閒置就替「略過全部」留一列，停輪後短演出的款式（第五款）不留。每一款打開說明頁捲到底，最後一行和底緣至少留半個字高（L-1603） |
| `staging/neon-hive.spec.ts` | 第五款轉到滿格一次（驗收 H13、H15）：有花蜜的局看得到花蜜格標出與飛進蜂巢，第 10 局後「還差 2 格 · 存了 136」，重新整理後照伺服器恢復、不寫「上次看到的不同」；第 11 局整條亮起，標籤「贏分（含蜂巢 152）」、大字 192、提示行有「蜂巢滿 · 付出 152」；紀錄頁寫花蜜與存入、付出、局前與局後；換種子後驗算這一局相符、步驟有「收集條的前後局」。滿格落在第 11 局由 `internal/app` 的 `TestNeonHiveL4Seed` 釘住；換種子前拿掉網址的固定玩家種子重開（留著的話伺服器把換種子當成重送） |

指令：`corepack pnpm -C games/slots/web exec playwright test`（先要有 `bin/server` 與 `dist-test`，`make verify-l4 GAME=slots` 會做）。

## L5 壓測與 profile

- `bot loadtest --step-rooms 25 --step-every 100s --duration 5m`（`STEP_ROOMS`、`STEP_EVERY`、`DURATION` 可調）：每房 4 bot 以冷卻上限開火，逐階加房。每階暖身 15 秒後量到階末，任一條件成立就停：錯誤 > 0（從開 bot 之前就算，含登入與配對）、沒有 tick 樣本、實際房數 < 目標 80%、tick p99 > 10 ms（`games/memory-rush/internal/loadtest` 的 `judge`，lessons L-006）。
- 所有 bot 從本機連線，是同一個來源：伺服器以 `MR_GUEST_PER_MIN=100000`（預設每個來源每分鐘 10 次）與五個 `MR_CONN_*=100000`（預設同一來源同時 16 條連線，protocol.md §5）啟動。
- 訪客登入的錯誤照 protocol.md §6 處理：伺服器內部錯誤（500）等 0.5 秒重試一次；伺服器忙（503）照 Retry-After 等完再試，最多 4 次；每階的重試次數記在 `login_retries`，README 指標表的房數一列會列出。限流（429）刻意不重試、直接算錯誤：同一個來源打到上限代表壓測設定錯了（`TestLoginRetriesServerErrors`，lessons L-015）。
- 第二階中段抓 30 秒 CPU profile 與 heap，存 `games/memory-rush/perf/profiles/<commit>-{cpu,heap}.pb.gz`。
- 輸出 `games/memory-rush/perf/results/<時間>-<commit>.json`，含環境欄位（硬體、OS、Go 版本、commit、指令、參數、時間；憲法第 8 條）。
- `make bench-report`：`BenchmarkStep` 跑 10 次取中位數，加上首次載入 JS 的 gzip 大小，輸出 `games/memory-rush/perf/results/bench-<時間>-<commit>.json`。
- `make perf-report` 由這兩種結果檔更新 README 指標表；`scripts/check-metrics-table.sh` 檢查表上每個數字都出自結果檔。
- 不做自動的基準比較：本機與 CI 的機器不同，數字不能直接相比。效能變更照 `/perf-run` 前後各跑一次，用 benchstat 比較。
- 由 `perf-analyst` 代理解讀（[ai-workflow.md](ai-workflow.md)）。

## L6 部署後冒煙

對已經起好的伺服器逐款跑冒煙：`make verify-l6 URLS="<遊戲>=<網址> …"`，底下是 `deploy/smoke/l6.sh`。
清單要剛好涵蓋宣告了 `server` 能力的遊戲（`make -s print-games CAPS=server`）：漏一款、多一款沒宣告的、同一款給兩次、或一個網址都沒給，都算未通過。
逐款檢查的項目（健康檢查、公網看不到的路徑、正式版前端、Playwright 單頁加伺服器 bot 各自配對打完一局）、判定與本機跑法見 [deploy/README.md](../deploy/README.md)「L6」，這裡不重抄。

- 本機：`make -C deploy smoke-local`（建映像、每款起一個容器、跑 L6、收掉）。
- CI：`image` workflow 在改到部署相關路徑的 PR 上，對剛建好的映像在 amd64 與 arm64 各跑一次。
- 部署後對預備環境的網址再跑一次，由部署 workflow 接上。
