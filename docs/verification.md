# 驗證金字塔（L0–L6）

「沒有驗證就不合併」（[CONSTITUTION.md](../CONSTITUTION.md) 第 6 條）的具體內容。每層列出工具、斷言、指令、CI job、失敗門檻。
L0–L4 是合併門檻；L5 每夜與手動；L6 部署後才啟用。

## 總表

| 層 | 名稱 | 指令 | CI job | 典型時間 | 門檻 |
|---|---|---|---|---|---|
| L0 | 靜態檢查 | `make verify-l0` | `l0-static` | < 2 分 | 任何錯誤或警告即失敗 |
| L1 | sim 單元與性質 | `make verify-l1` | `l1-unit` | < 3 分 | 任一失敗 |
| L2 | 黃金重播 | `make verify-l2` | `l2-golden` | < 1 分 | 任一雜湊不符 |
| L3 | 進程內整合 | `make verify-l3` | `l3-integration` | < 5 分 | 任一失敗、race、洩漏 |
| L4 | 瀏覽器端到端 | `make verify-l4` | `l4-e2e` | < 6 分 | 任一失敗、去同步 > 0 |
| L5 | 壓測與 profile | `make verify-l5` | `l5-perf`（夜間／手動） | 10–30 分 | 相對基準退步 > 10% |
| L6 | 部署後冒煙 | `make verify-l6 URL=…` | 保留 | — | 部署後再定 |

`make verify-fast`：L0 快速子集（格式、`go vet`、受影響套件的 golangci-lint、`tsc`）＋ 受影響 Go 套件與 Vitest 相關檔的單元測試，目標 < 60 秒。Claude Code 的 `Stop` hook 每次收工前執行。

## 證據表

回報與 PR「證據」欄用的表由 `scripts/verify-report.sh [fast|L0…L5|all]` 產生，不由模型整理（[ai-workflow.md](ai-workflow.md) §1 第 7 條）。

- 參數對應：`fast` = `make verify-fast`；`L0`…`L5` = `make verify-l0`…`make verify-l5`；`all` = L0–L4 逐層；不帶參數時依下一節「變更範圍 → 必跑層」以 `git diff --name-only main...HEAD` 加上未提交變更決定。
- 每一層逐一執行並記錄：指令全文、結束碼、耗時（秒）、結果（結束碼 0 才算「通過」）、失敗時輸出的最後 30 行。
- 輸出 Markdown：第一行 `## 驗證結果：全部通過` 或 `## 驗證結果：N 項失敗`；接著 `| 層 | 指令 | 結果 | 結束碼 | 耗時 |` 表；再來每個失敗層的輸出片段；最後一行列出 commit（`git rev-parse --short HEAD`，有未提交變更時加 `-dirty`）。
- 任一層失敗時腳本結束碼為 1。

## 變更範圍 → 必跑層

| 變更觸及 | 必跑 |
|---|---|
| `docs/**` 以外的任何檔案 | L0 |
| `internal/sim/**`、`shared/**` | L0、L1、L2、L3、L4 |
| `internal/room/**`、`internal/match/**`、`cmd/**` | L0、L1、L3、L4 |
| `internal/api/**`、`internal/store/**`、`db/**` | L0、L3 |
| `proto/**` | L0（含 buf breaking）、全部 |
| `web/src/state/**`、`web/src/net/**` | L0、L1（Vitest）、L4 |
| `web/src/view/**`、`web/src/ui/**` | L0、L4 |
| `bots/python/**` | L0（ruff）、`make bot-py` |
| 效能相關（PR 標題 `perf:`） | 上述 + L5，並附結果檔 |

CI 以路徑過濾決定跑哪些 job，但 `main` 上每次都全跑。

## L0 靜態檢查

| 工具 | 斷言 | 指令 |
|---|---|---|
| gofumpt、Prettier | 無格式差異 | `make fmt-check` |
| golangci-lint v2（含 depguard、staticcheck） | 0 個問題 | `make lint-go` |
| govulncheck | 0 個可達漏洞 | `make vuln` |
| `scripts/check-sim-purity.sh` | sim 無浮點、無 goroutine、無 map 走訪 | `make lint-sim` |
| `tsc`（7.x）`--noEmit` | 0 個錯誤 | `pnpm -C web typecheck` |
| ESLint（typescript-eslint，6.x API） | 0 錯 0 警告 | `pnpm -C web lint` |
| dependency-cruiser | 0 違規 | `pnpm -C web depcheck` |
| knip | 無未使用檔案／匯出／依賴；無金流 SDK | `pnpm -C web knip` |
| buf lint / buf breaking | 0 問題；對 `main` 無破壞性變更 | `make proto-check` |
| 產生碼漂移 | `make proto sqlc` 後 `git diff --exit-code` | `make gen-check` |
| `check-versions.sh` | 設定檔釘選版本 = references.md | `make check-versions` |
| 正式建置無 test hook | `dist/` 內 `__MR_TEST__` 0 筆 | `make web-build-check` |
| ruff | Python bot 0 問題 | `make lint-py` |

細節與豁免政策見 [static-analysis.md](static-analysis.md)。

## L1 sim 單元與性質

對應 [game-rules.md](spec/game-rules.md) §10 的四個定理，以及跨語言一致性。

| 斷言 | 測試 | 規格 |
|---|---|---|
| 每 tick 結束 `Σchips + escrow + house = 4000` | `TestLedgerConservation`（性質：200 個種子 × 隨機輸入 × 1800 tick） | 定理 1 |
| `chips ≥ 0` | 同上 | 定理 2 |
| 每種目標「每次命中」期望派彩恰為 0.96 × bet | `TestRTPExhaustive`：對 10^6 個 `ppm` 值逐一加總（翻新貨再乘真假 10^6），結果以整數比較 | 定理 3 |
| 大量命中後 RTP 收斂 | `TestRTPConvergence`：10^7 次命中，容許誤差 = 4σ（σ 由 §10 變異數表推導） | 定理 3 |
| 行情換成任意函式不改變籌碼結果 | `TestMarketIndependence`：同種子同輸入，行情替換為常數與隨機，比對所有 tick 的帳本 | 定理 4 |
| 同種子同輸入 → 同雜湊 | `TestDeterminism`，`-count=20 -race` | 憲法第 2 條 |
| 穩態 `Step` 零配置 | `TestStepAllocs`（`testing.AllocsPerRun == 0`） | 憲法第 2 條 |
| 三角表、路徑檔內容固定 | `TestTablesHash`（SHA-256 比對） | §3、§5 |
| PRF、uniform、路徑公式、子彈 fold、雜湊：Go = TS | 共用向量 `shared/testdata/{prf,path,bullet,hash}_vectors.json`，Go 與 Vitest 各跑一次 | netcode §7 |
| 開火驗證每個拒絕原因 | 表格驅動 `TestFireValidation` | §4 |
| 生成排程只依 `(seed, tick)` | 隨機輸入兩組，比對 `Spawned` 序列 | §5 |
| 解碼與 Step 不會 panic | `FuzzDecodeClientMessage`、`FuzzStep`（CI 30 秒） | — |

指令：`go test -race -count=1 ./internal/sim/... ./internal/botai/...`、`go test -run=^$ -fuzz=FuzzStep -fuzztime=30s ./internal/sim`、`pnpm -C web vitest run`。

## L2 黃金重播

- `testdata/golden/*.replay.pb`：至少 5 局（無人開火、bot 全速、全押 5、頻繁被拒、Boss 期間集中射擊）。
- 斷言：`replay(log)` 在每個 20 tick 檢查點與最終雜湊都一致；表頭 `rules_version` 與 `sim.RulesVersion` 一致，不一致直接失敗並提示走 `/spec-change`。
- 更新只能經 `make golden-update`（Claude Code `ask` 規則保護），PR 必須說明哪條規則改了。
- 指令：`go run ./cmd/replay verify testdata/golden/*.replay.pb`；前端同樣以 TS 重算一級驗牌項目比對（D4 起）。

## L3 進程內整合

在單一 `go test` 進程內啟動完整伺服器（記憶體 PostgreSQL 替身或 testcontainers，見下），用 `cmd/bot` 的同一套用戶端程式連線。

| 情境 | 斷言 |
|---|---|
| 4 bot 打完一局 | 收到 `RoundResult`；`sha256(seed) == seed_commit`；伺服器重播雜湊 = 用戶端鏡像雜湊；去同步 = 0；結果已落庫 |
| 惡意 bot：非法角度、超速、押注 3、偽造 `client_seq`、超大訊息、未知 oneof | 全數被拒或關線（碼依 protocol.md §5–6）；籌碼不變；其他玩家不受影響 |
| 慢用戶端（停止讀取） | 64 則後收到 4008；重連後以快照追上；其他連線 tick 抖動不變 |
| 斷線重連 | 座位保留；預測子彈依 netcode §6 處理；`client_seq` 接續 |
| 同座位雙連線 | 舊連線 4009 |
| 優雅關機 | 進行中局打完並落庫；新配對收到 `SHUTTING_DOWN` |
| 公開埠 | `/metrics`、`/debug/pprof` 回 404 |
| goroutine 洩漏 | 測試結束 `goroutineleak` profile 為空 |
| 跨語言 | `make bot-py`：Python bot 打完一局並驗承諾 |

計時情境用 `testing/synctest` + `httptest.NewTestServer`（記憶體網路）。**備案**（若 coder/websocket 在 bubble 內無法握手，[references.md](references.md) §6 第 4 項）：改用真實 loopback + 注入的 `Clock` 介面，計時相關斷言放寬為上下界，並在 lessons 記錄。
資料庫：預設 testcontainers 起 PostgreSQL 18（CI 用 service container）；`-short` 時改用 `store` 介面的記憶體實作。

指令：`go test -race -count=1 -tags=integration ./internal/... ./cmd/...`、`make bot-py`。

## L4 瀏覽器端到端（Playwright）

`VITE_TEST_HOOK=1` 建置 + 本機伺服器；四個 browser context 同房（不足由 bot 補）。

| 測試 | 斷言 |
|---|---|
| `four-players.spec.ts` | 四頁每秒的 `hashAt(t)` 兩兩相等，且等於伺服器 `/debug/hash?tick=t`（只在測試建置的伺服器開啟）；全程 `desyncCount() == 0` |
| `fire-predict.spec.ts` | `fire()` 後 100 ms 內畫面有子彈（state 中預測子彈存在）；ack 後綁定 `bullet_id` |
| `reject-rollback.spec.ts` | 籌碼不足時開火 → 預測回滾、`displayChips` 恢復 |
| `reconnect.spec.ts` | 以 CDP 斷網 3 秒再恢復 → 重連、雜湊一致 |
| `verify-seed.spec.ts` | 結算後按「我要驗牌」→ 一級全部項目通過 |
| `mobile.spec.ts` | iPhone 與 Pixel 裝置描述檔、橫向；觸控開火可用 |
| `placeholder-visual.spec.ts` | 占位幾何截圖比對（容許 1%） |

失敗時保存 trace、影片、四頁的 `publicState()`。
指令：`pnpm -C web exec playwright test`。

## L5 壓測與 profile

- `cmd/bot loadtest --rooms N --duration 5m`：每房 4 bot 全速開火，逐步加房直到 tick p99 > 10 ms 或錯誤率 > 0。
- 同時抓 CPU／heap／goroutine profile 與 `/metrics` 快照。
- 輸出 `perf/results/<日期>-<commit>.json`，含環境欄位（硬體、OS、Go 版本、commit、指令、參數、時間；憲法第 8 條）；`make perf-report` 由此更新 README 指標表。
- 前端：Playwright + CDP 量 150 物件場景 60 秒的 FPS p5、長任務數、JS heap 成長。
- 門檻：與 `perf/baseline.json` 相比退步 > 10% 失敗；第一次量測即建立基準。
- 由 `perf-analyst` 代理解讀（[ai-workflow.md](ai-workflow.md)）。

## L6 部署後冒煙（保留）

部署（Fly.io 東京，見 [roadmap.md](roadmap.md)「之後」）完成後才啟用：對正式網址跑 `/healthz`、一局 Python bot、一局 Playwright 單頁 + 3 bot、`/metrics` 不可從公網存取。細節屆時補。
