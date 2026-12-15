# 靜態檢查

L0 的完整內容。指令與 CI 對應見 [verification.md](verification.md) §L0；版本見 [references.md](references.md)。
原則：**能用機器檢查的規則，就不要寫在文件裡要人記**。每次新增規則都說明它防的是哪一類錯誤；來自真實 bug 的規則在 [lessons/](lessons/) 有對應條目（一條一檔，入口見 [lessons.md](lessons.md)）。

## 1. 執行點

| 時機 | 跑什麼 | 設定 |
|---|---|---|
| Claude Code 編輯檔案後 | 該檔的格式化；`.ts` 另跑 `tsc` 增量型別檢查（只回報該檔錯誤） | `.claude/settings.json` `PostToolUse` |
| Claude Code 收工前 | `make verify-fast` | `.claude/settings.json` `Stop` |
| `git commit` | 暫存檔的格式、lint（快速）、commit 訊息格式與 `Lesson:` 行 | `lefthook.yml` |
| `git push` | `make verify-l0` | `lefthook.yml` |
| PR／`main` | 全部 | `.github/workflows/ci.yml` |

## 2. Go

設定：[`.golangci.yml`](../.golangci.yml)（golangci-lint v2 格式）。

### 2.1 啟用的 linter 與理由

| linter | 防什麼 |
|---|---|
| errcheck、govet、ineffassign、staticcheck、unused | 基本面（顯式啟用，不依賴 `standard` 預設，見 references §6 第 3 項） |
| depguard | 模組邊界、sim 純度（§2.2） |
| forbidigo | `fmt.Print*`、`log.*`、`time.Now` 出現在 sim、`panic` 出現在非 `main` |
| errorlint、wrapcheck、err113 | 錯誤比對與包裝 |
| contextcheck、noctx | 遺失 context、無 context 的 HTTP 請求 |
| sloglint | slog 鍵值風格一致 |
| exhaustive | `switch` 涵蓋所有列舉值（proto 列舉、Phase） |
| gosec | 常見資安問題（`crypto/rand` vs `math/rand`、檔案權限） |
| bodyclose、sqlclosecheck、rowserrcheck | 資源洩漏 |
| gocritic、revive | 慣用法 |
| nolintlint | `//nolint` 必須指定 linter 並附理由 |
| testifylint 以外的測試檢查：`thelper`、`tparallel` | 測試輔助函式與平行化 |
| prealloc、perfsprint | 熱路徑上的小效能問題 |
| gofumpt、gci（formatters） | 格式與 import 分組；gofumpt 明寫 `module-path`，lint 與 fmt 兩種模式的分組判斷才一致（lessons L-013） |

staticcheck 另外以獨立 CLI 跑一次（全檢查集），govulncheck 獨立跑：主模組之外，每個工具模組（`tools/go.mod`、`tools/*/go.mod`，Makefile 自動找）掃它宣告的工具。

### 2.2 depguard 規則

名稱帶 `-<id>` 的規則是逐款產生的：範本在 `scripts/templates/golangci-game.yml.tmpl`，`scripts/gen-golangci.sh` 依 `games/*` 寫進 `.golangci.yml` 的 games:begin／games:end 之間（`make gen-lint` 重產，`make lint-games` 檢查同步）；新增遊戲不必手補規則，`make new-game` 會重產。depguard 的 `pkg` 只做前綴比對（lessons L-025），所以隔離規則同時放帶斜線的前綴與結尾 `$` 的精確比對（lessons L-030）。其餘規則手寫。

下表「套用檔案」的 `<目錄>/**` 指目錄本身與底下所有子目錄的檔。`.golangci.yml` 裡要寫成兩條：`**/<目錄>/*.go`（頂層）與 `**/<目錄>/**/*.go`（子目錄）。depguard 的檔案樣式裡，`/**/` 至少要有一層目錄，只寫後一條的規則對頂層的檔完全無效（lessons L-605）。`make lint-depguard`（`scripts/check-depguard.sh`）擋下只有子目錄樣式的規則，並對每條禁止規則涵蓋的目錄，在頂層與子目錄各放一個 import 被禁套件的探針，要求 depguard 都擋下。`verify-l0` 與 CI 的 `lint-go` 都會跑。

| 規則名 | 套用檔案 | 內容 |
|---|---|---|
| `sim-pure-<id>` | `games/<id>/internal/sim/**` | **白名單**：`$gostd` 中只允許 `crypto/sha256`、`encoding/binary`、`math/bits`、`errors`、`fmt`、`slices`、`cmp`、`embed`、`encoding/json`、`hash/fnv`，以及 `github.com/MiskaWu/realtime-arcade/games/<id>/internal/sim/...`、`games/<id>/shared`（只有 `go:embed` 的路徑檔）、`platform/fairness`（隨機只來自它）。測試檔另有一組 `sim-pure-test-<id>`，再允許 `testing`、`os`、`crypto/rand`、`math`、`encoding/hex`、`path/filepath`、`strings`、`strconv` |
| `ledger-no-market` | `games/memory-rush/internal/sim/ledger/**`、`games/memory-rush/internal/sim/combat/**` | 禁止 `github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/market`（[game-rules.md](../games/memory-rush/docs/spec/game-rules.md) 定理 4） |
| `botai-public-only` | `games/memory-rush/internal/botai/**` | 只允許 `github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view`，禁止其他 `games/memory-rush/internal/sim/*` |
| `room-no-store-<id>` | `games/<id>/internal/room/**` | 禁止 `games/<id>/internal/store`、`games/<id>/internal/api` |
| `match-no-store-<id>` | `games/<id>/internal/match/**` | 禁止 `games/<id>/internal/store`、`games/<id>/internal/api`（落庫經 `room` 的 Persister 介面，由 `games/<id>/internal/app` 接線） |
| `client-public-only` | `games/memory-rush/internal/botclient/**`、`games/memory-rush/internal/loadtest/**`、`games/memory-rush/cmd/bot/**` （`cmd/bot/gameday.go` 除外：演練結束後讀資料庫對帳，不是上桌的用戶端） | 禁止 `games/memory-rush/internal/room`、`games/memory-rush/internal/store` 與 `games/memory-rush/internal/sim` 除 `view`、`rules`、`geom` 以外的子套件：無頭用戶端與壓測只看伺服器送出的公開資訊，跟瀏覽器一樣 |
| `api-no-sim-<id>` | `games/<id>/internal/api/**` | 禁止 `games/<id>/internal/sim` |
| `store-leaf-<id>` | `games/<id>/internal/store/**` | 禁止 `games/<id>/internal/room`、`games/<id>/internal/sim` |
| `no-payment` | 全部 | 禁止 `github.com/stripe/*`（憲法第 12 條）；完整的依賴掃描在 `scripts/check-no-payment.sh` |
| `no-legacy-ws` | 全部 | 禁止 `github.com/gorilla/websocket`（統一用 coder/websocket） |
| `platform-no-games` | `platform/**` | 禁止 `github.com/MiskaWu/realtime-arcade/games`（憲法第 13 條）。遊戲之間的隔離由 Go 的 `internal/` 規則與 `games-isolation-<id>` 保證 |
| `fairness-pure` | `platform/fairness/**`（測試檔除外） | **白名單**：只允許 `crypto/sha256`、`encoding/binary`、`math/bits` 與 `platform/fairness` 自己。它被每一款的 sim import，純度和 sim 一樣。測試檔另有 `fairness-pure-test`，再允許 `testing`、`os`、`path/filepath`、`encoding/json`、`encoding/hex`、`strconv`、`math`、`math/big`、`crypto/rand` |
| `platform-no-protocol-<id>` | `platform/**` | 禁止 `github.com/MiskaWu/realtime-arcade/gen/go/<協定套件>/`（斜線前綴）與 `…/gen/go/<協定套件>$`（根套件精確比對）：平台不得依賴遊戲協定產生碼（憲法第 13 條） |
| `games-isolation-<id>` | `games/<id>/**` 與 `gen/go/<協定套件>/**` 以外的全部 | 禁止 import `github.com/MiskaWu/realtime-arcade/games/<id>`（含根目錄的套件，精確比對 `…/games/<id>$`；加斜線的前綴擋底下的 `shared` 等，`internal/` 擋不到的部分）與 `…/gen/go/<協定套件>`（同樣前綴加精確比對）（憲法第 13 條） |

`scripts/check-sim-purity.sh` 也走訪 `platform/fairness`（不論 `GAME`），補 depguard 抓不到的：`float32`／`float64` 字樣、`go ` 敘述、`select`、對 map 的 `range`。

## 3. TypeScript

| 工具 | 設定 | 防什麼 |
|---|---|---|
| `tsc` 7（`--noEmit`） | [`games/memory-rush/web/tsconfig.json`](../games/memory-rush/web/tsconfig.json) | 型別錯誤；strict 細項見 [frontend.md](frontend.md) §2 |
| ESLint + typescript-eslint | [`games/memory-rush/web/eslint.config.js`](../games/memory-rush/web/eslint.config.js) | `any`、浮動 Promise、非窮舉 switch、`enum`、非空斷言、state 層使用時間與亂數 |
| dependency-cruiser | `games/memory-rush/web/.dependency-cruiser.cjs` | 分層違規（[frontend.md](frontend.md) §1）；`no-escape-package`：以相對路徑跨出遊戲套件（憲法第 13 條） |
| knip | `games/memory-rush/web/knip.json` | 未使用的檔案、匯出、依賴 |
| `check-no-payment.sh` | `go.mod`、`go.sum`、每個工具模組的 `go.mod` 與 `go.sum`（`tools/`、`tools/*/`，自動找）、根目錄與每款遊戲 `web/` 的 `package.json`、`pnpm-lock.yaml`、每款遊戲 `bots/python` 的宣告與鎖檔 | 憲法第 12 條：比對已知的金流、應用程式內購與廣告變現 SDK 名單（含間接依賴）。名單是絆線、不是完備清單；knip 只管「有沒有用到」，擋不了特定套件 |
| Prettier | `games/memory-rush/web/.prettierrc` | 格式 |

## 4. 協定與產生碼

- `buf lint`（`STANDARD`）、`buf format -d --exit-code`、`buf breaking --against '.git#branch=main'`（`FILE`）。設定見 [`buf.yaml`](../buf.yaml)。
- `make gen-check`（`make proto && make sqlc` 後 `git diff --exit-code -- gen/ games/memory-rush/internal/gen/ games/memory-rush/web/src/gen/ games/memory-rush/bots/python/gen/`）。

## 5. 其他

| 檢查 | 工具 |
|---|---|
| 釘選版本與 references.md 一致 | `scripts/check-versions.sh` |
| 正式建置無 test hook | `scripts/check-dist.sh` |
| sim 變更必附測試（憲法第 5 條） | `make check-sim-tests`（分支相對 `origin/main` 分岔點的變更，含未 commit；verify-l0、verify-fast 與 CI 的 PR 都跑） |
| PR 證據欄非空（憲法第 7 條） | CI 讀 PR 本文 |
| `fix:` commit 有 `Lesson:` 行（憲法第 11 條） | lefthook `commit-msg` + `make check-commit-msgs` 檢查分支上所有 commit（verify-l0、verify-fast 與 CI 的 PR 都跑） |
| lessons 中「已強制」條目所指的規則存在 | `scripts/check-lessons.sh` |
| README 指標表只含有結果檔的數字（憲法第 8 條） | `scripts/check-metrics-table.sh` |
| Markdown 連結有效 | `lychee --offline`（未查證版本） |
| YAML／GitHub Actions | `actionlint` 1.7.12（`make lint-ci`，獨立模組 `tools/actionlint/go.mod`）；action 釘 SHA 由 `check-versions` 擋 |
| Python | ruff（全形標點規則 RUF001–003 關閉：註解與訊息用繁體中文） |

## 6. 豁免政策

- 豁免一律**就地**、**單一規則**、**附理由**：Go 用 `//nolint:<linter> // 理由`（nolintlint 強制）；TS 用 `// eslint-disable-next-line <rule> -- 理由`（`eslint-comments/require-description` 強制）；proto 用 `// buf:lint:ignore <RULE>` 加下一行理由。
- 禁止整檔豁免與設定檔層級的路徑排除，`gen/` 等產生碼目錄除外。
- 豁免數量由 CI 統計並印在摘要；新增豁免的 PR 由 `code-reviewer` 代理逐條判斷理由是否成立。
- 同一規則被豁免 3 次以上，代表規則或設計有問題：開 lessons 條目討論，不要繼續豁免。
