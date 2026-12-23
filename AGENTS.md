# 給程式代理的工作守則

適用於任何 AI 程式代理。Claude Code 專屬的部分在 [CLAUDE.md](CLAUDE.md)。
不可違反的原則在 [CONSTITUTION.md](CONSTITUTION.md)，每款遊戲另有 `games/<id>/RULES.md`；本檔是慣例與指令，遇到不適用的情況可以判斷，但要在回報中說明。
目錄與平台抽取規則見 [docs/adr/0001-monorepo-platform.md](docs/adr/0001-monorepo-platform.md)。
目前狀態與待辦見 [docs/handoff.md](docs/handoff.md)，接手先讀。

## 指令

`GAME` 的語意：逐款的驗證層（L1、L2、L4）只走訪 `games/<id>/game.mk` 的 `CAPS_<id>` 宣告了對應能力的遊戲。不設 `GAME` 時，逐款的層走訪所有宣告了該能力的遊戲，單款遊戲的目標（`dev`、`bots`…）用 memory-rush；`GAME=<id>` 兩者都只對那一款；`GAME=` 空值直接報錯。`verify-l3`、`lint-go`、`vuln` 跑 `./...`，不受 `GAME` 影響。同時跑多份（例如多個 worktree）時，用 `PORT_OFFSET=<n>` 把本機服務與測試的埠號錯開。

```bash
make help            # 列出所有目標
make setup           # 安裝工具鏈與依賴（版本見 docs/references.md）
make proto           # buf lint + 產生 Go/TS/Python 程式碼
make fmt             # 格式化全部
make verify-fast     # L0 快速子集 + 受影響套件的單元測試（< 60 秒，收工前必跑）
make verify-l0       # 全部靜態檢查（含治理檢查：conformance、金鑰與樣式掃描；腳本測試 make test-scripts）
make verify-l1       # sim 單元與性質測試（-race）
make verify-l2       # 黃金重播
make verify-l3       # 進程內整合
make verify-l4       # Playwright
make verify          # L0–L4
make dev             # 本機啟動 postgres + server + web
make new-game ID=<id> KIND=<realtime|request|table>  # 產生空遊戲骨架，並在待補清單登記缺的項目
make golden-init GAME=<id>  # 新遊戲第一次建立黃金重播（已有黃金檔就拒絕；覆寫要用 golden-update）
```

單一測試：`go test ./games/memory-rush/internal/sim/... -run TestName -count=1`；`pnpm -C games/memory-rush/web exec vitest run path/to/file.test.ts`。

## 目錄地圖

```text
proto/memoryrush/v1/          搶記憶體協定（套件名與目錄不變）
gen/go/                       全部 proto 的 Go 產生碼（勿手改）
platform/                     多款遊戲共用的模組（清單見 ADR-0003，P 線撰寫中；合併前只有 README）
games/memory-rush/
  RULES.md                    本遊戲的規章：憲法條文對應、數值、不變量，每條指向測試
  docs/                       spec/{game-rules,netcode,protocol}.md、art-direction.md、roadmap.md
  cmd/                        server、bot、replay、gentables、genvectors（進入點，不放邏輯）
  internal/                   本遊戲所有可 import 的 Go：
                                sim（純函式模擬）、room（房間 actor、WebSocket、廣播）、match（配對與 bot 補位）、
                                api（HTTPS 路由）、store（PostgreSQL）、botai（bot 決策，只看公開視圖）、gen/sqlc（產生碼）…
  web/                        H5 前端 pnpm 套件：src/{gen,net,state,view,ui,app,shared}、e2e/、設定檔
  shared/                     Go 與前端共用的資料（paths.json、trig.json、testdata/*_vectors.json）
  bots/python/                Python bot（gen/ 為產生碼）
  db/migrations/              goose 遷移（sqlc.yaml 在 games/memory-rush/）
  testdata/golden/            黃金重播
  perf/                       results/（只收租用雲端機器的量測）、profiles/（忽略）、explain/
games/slots/                  老虎機（C 線建立）
release/                      上架清單 manifest.json（B 線建立；變更合併後觸發上架 workflow）
deploy/                       部署包（B 線建立）
art/                          美術素材；requests/ 放待生成的素材需求
scripts/                      repo 層腳本；conformance-pending.tsv 是第 14 條的待補清單
docs/                         全 repo 共用的文件；adr/ 架構決策、decisions/ 裁決紀錄、acceptance/ 驗收條件
.github/                      workflows/{ci,review,release}.yml、review/ 審查範本、pull_request_template.md
```

## Monorepo 規則

- 一個 session 只動一款遊戲，或只動 `platform/`。
- `platform/` 放 ADR-0003 列出的模組；新遊戲必須使用它們，不得複製。
- 不得跨遊戲 import；`platform/` 不得依賴任何遊戲（憲法第 13 條）。
- 新增一款遊戲 = `make new-game`（F0 線建立）產生骨架 + `games/<id>/RULES.md` 規章 + 企劃書 + 設計產物 + 通過 `scripts/check-game-conformance.sh`。
  `make new-game` 還不會處理、要手動改的地方：該遊戲的 `buf.gen.yaml`（照抄根目錄的 `managed` 區塊，ci-parity 測試會擋）、`make setup`、`.github/workflows/ci.yml` 裡寫死 memory-rush 的路徑、lefthook 的根設定、vite dev 的後端埠 8080。
- 有標誌檔（`internal/sim`、`web/package.json` 等）的遊戲目錄一定要有 `games/<id>/game.mk` 宣告能力（`make new-game` 會產生）：沒宣告或宣告和目錄樹不一致時，任何 `make` 目標（含 `make help`）都會在解析時失敗（lessons L-035）。
- 只有規格、還沒有程式的遊戲，在 `scripts/conformance-pending.tsv` 登記一列 `spec-stage`：期間只查規章存在、不得上架；一出現程式碼就要刪掉這一列，完整規則生效（[D-2026-12-08-G0-02](docs/decisions/2026-12-08-G0-02.md)）。

## 設計取向

| 情境 | 做法 | 不要 |
|---|---|---|
| 遊戲階段、連線狀態、下注回合 | 狀態機；轉移寫成表格；每個狀態一個處理者 | 散落各處的 `if phase == …` |
| 老虎機機制、賠付計算、bot 行為 | 策略介面加註冊表；新增機制是加一個實作 | 在引擎裡加 `switch title` |
| 玩家動作與結果 | 動作是指令，結果是事件；狀態只由事件推進；可重播 | 直接改狀態再補廣播 |
| 儲存、時鐘、亂數、對外呼叫 | 介面定義在使用端，實作注入（連接埠與轉接器）；介面小；契約測試鎖行為 | 業務邏輯直接呼叫資料庫 |
| 數值、賠付表、輪帶、網路門檻 | 資料檔加結構驗證 | 寫成程式分支 |
| 錯誤 | 哨兵錯誤加包裝；對映到錯誤碼的表 | 比字串 |
| 前端 | 單向資料流；狀態層不碰 DOM；元件吃符記 | 元件裡寫死顏色與尺寸 |
| Python | 型別標註、dataclass、純函式為主 | 動態屬性與全域狀態 |

新增一種情況時，先問能不能加一筆資料或一個策略；需要改到三處以上的分支就該重構成資料或策略。門檻數值見 [docs/static-analysis.md](docs/static-analysis.md)，由 lint 強制。

## 先設計再實作

UI 的 PR 之前要有企劃書、Design 產物與已核准的風格，流程見 `docs/ui-design.md`（UX 線建立）。

## 自主決策

遇到原本要等擁有者的問題或決定，不停工。先看規格、憲法、驗收條件與 [docs/decisions/](docs/decisions/) 有沒有答案；沒有就啟動全新情境的裁決代理（`judge`），依憲法、七個主張、驗收條件與期限做決定，把紀錄存進 `docs/decisions/` 並列在 PR 的「本次裁決」欄，然後繼續。

只有六類事情停下來問擁有者：花費超過上限（單次演練 10 美元、每月 80 美元）、刪除或銷毀非臨時的資料與基礎設施、涉及真實金錢、資安漏洞或秘密外洩、強制推送與改寫歷史、aws-infra 的變更。

上架、美術風格、追加的修憲、重寫既有黃金重播是「排隊」：代理先做到能做的地方，留給擁有者按，自己繼續做別的。違反憲法的做法永遠不是選項。

## 分支與合併

- PR 以 `main` 為目標；獨立審查通過（`review-passed`）且必要檢查全綠後可自動合併。
- 不得審查自己寫的 PR；審查由審查 workflow 或另一個全新情境的 session 執行（[docs/ai-workflow.md](docs/ai-workflow.md) §4、§6）。
- 上架需要擁有者核准 `prod` 環境的部署。

## 設備

開發、測試、量測只用擁有者個人的設備與專案租用的雲端機器。

## 慣例

- 改行為前先讀對應規格：規則 → `games/memory-rush/docs/spec/game-rules.md`；訊息 → `games/memory-rush/docs/spec/protocol.md`；同步 → `games/memory-rush/docs/spec/netcode.md`。規格與程式衝突時，規格為準；若規格錯了，先改規格（`/spec-change`）。
- 規則數值只定義在 game-rules.md 與 `games/memory-rush/internal/sim/rules/rules.go`，其他地方一律引用。
- Go：錯誤用 `fmt.Errorf("做什麼: %w", err)` 包裝；哨兵錯誤以 `errors.Is` 比對；日誌只用 `log/slog` 且帶 context；介面定義在使用端。
- TypeScript：不用 `enum`、不用 `any`、不用非空斷言；proto 型別不得離開 `games/memory-rush/web/src/net`；`games/memory-rush/web/src/state` 不得碰 DOM、PixiJS 或時間來源。
- 測試檔與被測檔放一起；表格驅動；性質測試用固定種子清單加隨機種子（失敗時印出種子）。
- 提交訊息用 Conventional Commits（`feat:`、`fix:`、`test:`、`docs:`、`perf:`、`refactor:`、`chore:`）。`fix:` 必須帶 `Lesson:` 行。
- commit 的作者與提交者信箱一律用 GitHub 的 noreply（`git -c user.name=<帳號> -c user.email=<id>+<帳號>@users.noreply.github.com commit …`），不改 git config；`make check-commit-msgs` 擋其他信箱（憲法第 15 條；verify-l0、verify-fast 與 CI 的 PR 都跑）。

## 容易踩的地方

- `gen/`、`games/*/internal/gen/`、`games/*/web/src/gen/`、`games/*/bots/python/gen/` 是產生碼：改 proto 後跑 `make proto`（sqlc 跑 `make sqlc`），不要手改。
- `games/memory-rush/testdata/golden/` 不能直接編輯；規則真的變了才跑 `make golden-update`，並在 PR 說明原因。
- `games/memory-rush/internal/sim` 不能 import `time`、`math`、`math/rand`、`sync`、`os`、`net`、`log/slog`；要亂數用 `prf`，要時間用 tick。
- `testing/synctest` 的 bubble 內不能用真實網路；L3 用 `httptest.NewTestServer` 的記憶體網路。
- TypeScript 有兩個版本並存：`tsc` 是 7.x（型別檢查），ESLint 用的是 6.x 的 API。升級時兩個一起看。
- 本機服務與測試的固定埠一律走 `scripts/lib/games.sh` 的 `port`/`local_addr`，基準在 1024–32767：Linux 的臨時埠範圍 32768–60999 會被連出去的連線占用，固定埠放進去會偶發撞埠（lessons L-1500）。
- 行情的中間值必須維持在 2^53 以內，前端驗牌才能用 `number` 重算。
- 前端性質測試要產生負數時寫 `0 - x`，不寫 `-x`：x = 0 時 `-x` 是 `-0`，protobuf 解回 `+0`，`toEqual` 判不相等（lessons L-005）。
- 一個檢查因為已知原因失敗（例如產生檔還沒產生、golangci-lint 報 typecheck）時，它的其他結果也一起看不到，不能當成「其餘都過」。先用別的方式拿到真正的結果，例如在放入產生檔的副本裡跑（lessons L-014）。
- 改 Markdown 表格或任何含 `|` 的文字，用精確字串替換，不用以 `|` 為分隔符的 `perl`／`sed` 正則（`\|` 進到正則會變成「或」，見 lessons L-002）；改完看 `git diff --stat`。
- 部署後檢查與 e2e 要讀會動的數字（跑分、餘額）時，等它到達該有的值，不等固定的時間：演出長度會改，檢查腳本不會跟著改（lessons L-041）。頁面有標出「畫面已對上帳」的標記時（老虎機的 `aria-busy`）等那個標記，不讀某一刻的值；改演出時序時，在 `deploy/smoke` 與 `e2e` 搜讀這些欄位的地方一起改（lessons L-1610）。

## 完成定義

一項工作算完成，必須同時滿足：

1. 開工前在 `docs/acceptance/` 有對應的驗收條件；行為符合規格，規格有變就已更新。
2. 新行為有測試，且測試在實作前曾經失敗過。
3. `make verify-fast` 通過；變更觸及的驗證層（見 `docs/verification.md` 的對照表）全部通過。
4. 四種網路條件下的測試通過（弱網路套件由 F0 線建立；建立前列在 `scripts/conformance-pending.tsv`）。
5. UI 變更附各視窗尺寸的截圖。
6. 回報附上指令與輸出（憲法第 7 條）。
7. 修 bug 時已新增或更新教訓 `docs/lessons/<編號>.md`（一條一檔，流程見 `docs/lessons.md`；憲法第 11 條）。
8. 沒有留下 TODO 而不建追蹤項目；沒有新增未在 `docs/references.md` 登記的依賴。

原則：能用機器檢查的就不靠人看。
