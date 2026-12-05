# 給程式代理的工作守則

適用於任何 AI 程式代理。Claude Code 專屬的部分在 [CLAUDE.md](CLAUDE.md)。
不可違反的原則在 [CONSTITUTION.md](CONSTITUTION.md)；本檔是慣例與指令，遇到不適用的情況可以判斷，但要在回報中說明。

## 指令

```bash
make help            # 列出所有目標
make setup           # 安裝工具鏈與依賴（版本見 docs/references.md）
make proto           # buf lint + 產生 Go/TS/Python 程式碼
make fmt             # 格式化全部
make verify-fast     # L0 快速子集 + 受影響套件的單元測試（< 60 秒，收工前必跑）
make verify-l0       # 全部靜態檢查
make verify-l1       # sim 單元與性質測試（-race）
make verify-l2       # 黃金重播
make verify-l3       # 進程內整合
make verify-l4       # Playwright
make verify          # L0–L4
make dev             # 本機啟動 postgres + server + web
```

單一測試：`go test ./internal/sim/... -run TestName -count=1`；`pnpm -C web vitest run path/to/file.test.ts`。

## 目錄地圖

```text
cmd/server  cmd/bot  cmd/replay     進入點（組裝，不放邏輯）
internal/sim        純函式模擬（ledger / combat / market / spawn / view）
internal/room       房間 actor、WebSocket 連線、廣播
internal/match      配對與 bot 補位
internal/api        HTTPS 路由
internal/store      PostgreSQL（pgx + sqlc）
internal/botai      bot 決策（只看公開視圖）
gen/go              proto 產生碼（勿手改）
proto/              協定來源
shared/             Go 與前端共用的資料（paths.json、測試向量）
web/src/{net,state,view,ui,app,shared,gen}
bots/python         Python bot
db/migrations       goose 遷移
docs/               規格與治理文件
```

## 慣例

- 改行為前先讀對應規格：規則 → `docs/spec/game-rules.md`；訊息 → `docs/spec/protocol.md`；同步 → `docs/spec/netcode.md`。規格與程式衝突時，規格為準；若規格錯了，先改規格（`/spec-change`）。
- 規則數值只定義在 game-rules.md 與 `internal/sim/rules.go`，其他地方一律引用。
- Go：錯誤用 `fmt.Errorf("做什麼: %w", err)` 包裝；哨兵錯誤以 `errors.Is` 比對；日誌只用 `log/slog` 且帶 context；介面定義在使用端。
- TypeScript：不用 `enum`、不用 `any`、不用非空斷言；proto 型別不得離開 `web/src/net`；`web/src/state` 不得碰 DOM、PixiJS 或時間來源。
- 測試檔與被測檔放一起；表格驅動；性質測試用固定種子清單加隨機種子（失敗時印出種子）。
- 提交訊息用 Conventional Commits（`feat:`、`fix:`、`test:`、`docs:`、`perf:`、`refactor:`、`chore:`）。`fix:` 必須帶 `Lesson:` 行。

## 容易踩的地方

- `gen/`、`web/src/gen/`、`bots/python/gen/` 是產生碼：改 proto 後跑 `make proto`，不要手改。
- `testdata/golden/` 不能直接編輯；規則真的變了才跑 `make golden-update`，並在 PR 說明原因。
- `internal/sim` 不能 import `time`、`math`、`math/rand`、`sync`、`os`、`net`、`log/slog`；要亂數用 `prf`，要時間用 tick。
- `testing/synctest` 的 bubble 內不能用真實網路；L3 用 `httptest.NewTestServer` 的記憶體網路。
- TypeScript 有兩個版本並存：`tsc` 是 7.x（型別檢查），ESLint 用的是 6.x 的 API。升級時兩個一起看。
- 行情的中間值必須維持在 2^53 以內，前端驗牌才能用 `number` 重算。
- 前端性質測試要產生負數時寫 `0 - x`，不寫 `-x`：x = 0 時 `-x` 是 `-0`，protobuf 解回 `+0`，`toEqual` 判不相等（lessons L-005）。
- 一個檢查因為已知原因失敗（例如產生檔還沒產生、golangci-lint 報 typecheck）時，它的其他結果也一起看不到，不能當成「其餘都過」。先用別的方式拿到真正的結果，例如在放入產生檔的副本裡跑（lessons L-014）。
- 改 Markdown 表格或任何含 `|` 的文字，用精確字串替換，不用以 `|` 為分隔符的 `perl`／`sed` 正則（`\|` 進到正則會變成「或」，見 lessons L-002）；改完看 `git diff --stat`。

## 完成定義

一項工作算完成，必須同時滿足：

1. 行為符合規格；規格有變就已更新。
2. 新行為有測試，且測試在實作前曾經失敗過。
3. `make verify-fast` 通過；變更觸及的驗證層（見 `docs/verification.md` 的對照表）全部通過。
4. 回報附上指令與輸出（憲法第 7 條）。
5. 修 bug 時已處理 `docs/lessons.md`（憲法第 11 條）。
6. 沒有留下 TODO 而不建追蹤項目；沒有新增未在 `docs/references.md` 登記的依賴。
