# 交接：目前狀態與待辦

更新：2026-12-07 14:11（台北）。接手的人從這份開始讀；做完一項就更新這份，不另開新檔。

## 現況

- repo 已改成遊戲平台 monorepo（[ADR-0001](adr/0001-monorepo-platform.md)）：搶記憶體在 `games/memory-rush/`，`platform/` 刻意留空，Go 模組是 `github.com/MiskaWu/realtime-arcade`。
- 搶記憶體路線圖做到 D7 收尾（[roadmap](../games/memory-rush/docs/roadmap.md)）：本機四個瀏覽器加 bot 打完一局、驗牌 6 項吻合。
- 本機 `make verify`（L0–L4）全綠。L5 壓測停在 600 房（見下方「壓測」）。
- **GitHub 上的 CI 還沒開**：`ci.yml` 以 `vars.CI_ENABLED == 'true'` 為閘門，變數未設時每次都略過。

## 待辦

| # | 事項 | 建議 |
|---|---|---|
| 1 | 在 GitHub repo 設定 Actions 變數 `CI_ENABLED=true` | 設完看第一次 CI 是否全綠，這也是路線圖 D1 的驗收條件 |
| 2 | 憲法第 12 條寫的工具（gomodguard、knip）和實際的強制手段不同 | 修條文字面，改成實際在跑的 `scripts/check-no-payment.sh` 與 golangci depguard；行為不用動。改憲法要經擁有者同意 |
| 3 | README「這個專案是怎麼做出來的」第 5 步，和 [ai-workflow.md](ai-workflow.md) §7 對「誰寫了哪些文件」說法相反：前者說憲法、工作守則是 Opus 5.5 補的，後者把 CONSTITUTION、AGENTS、CLAUDE、references 列在 Fable 5.2 名下 | 問擁有者哪一份正確，只改錯的那幾個字 |
| 4 | README「遊戲一覽」的天數要靠 tag `memory-rush/playable` 與 `memory-rush/v1` 計算，目前都還沒打 | playable 打在端對端第一次跑通的 commit；v1 等 CI 全綠後再打 |

## 已決定

- **2026-12-07　憲法第 5 條恢復人工確認**：`make golden-update`、`make gen-tables`，以及它們底下的 `go run ./games/memory-rush/cmd/replay record`、`go generate`，在 `.claude/settings.json` 都改成詢問。只改 make 目標擋不住，因為底下的指令原本直接放行。
- 2026-12-05 為了無人值守開發放行的本機 commit、加套件、改規格與協定、`make migrate*`，目前維持放行（見 [CLAUDE.md](../CLAUDE.md)）。

## monorepo 改造的驗收（2026-12-07）

在改造 commit 上比較前後兩顆的結果。

| 驗收項 | 結果 |
|---|---|
| 搬移被認成改名 | 199 個改名、54 個修改、3 個新增；`tsconfig.json`、`eslint.config.js` 為 R100 |
| Markdown 相對連結與錨點 | 全部存在 |
| `make help`、`make -n` 十個目標 | 只出現新路徑；`make -n bots` 為 `go run ./games/memory-rush/cmd/bot play --count 3` |
| 設定檔可解析 | 五個 YAML、settings.json、eslint 與 dependency-cruiser 設定、hook 腳本；golangci config verify、buf lint／format、actionlint、shellcheck 全過 |
| 規格與 proto 未變 | 差異 58 行，全是路徑、連結或註解；proto 只有註解變更 |
| 獨立審查（code-reviewer） | 必須修 1 項：憲法第 13 條說跨遊戲 import 都會被編譯器擋，但 `internal/` 外的 `games/memory-rush/shared` 與 `gen/go/memoryrush` 擋不到。已新增 depguard `games-isolation`，用故意越界的暫存檔確認會擋。建議 7 項改了 5 項 |

### 刻意保留的舊式路徑

殘留檢查還剩 22 行，都不是錯誤：

| 位置 | 行數 | 理由 |
|---|---|---|
| `docs/backend.md` 套件表 | 9 | 表頭已註明相對於 `games/memory-rush/` |
| AGENTS.md、README.md 目錄樹 | 6 | 縮排在 `games/memory-rush/` 底下 |
| `storetest/postgres.go` 的註解與錯誤訊息 | 2 | 往上找 `db/migrations` 的相對名稱 |
| `games/memory-rush/perf/results/` 兩份量測紀錄 | 2 | 當時實際執行的指令原文 |
| `games/memory-rush/sqlc.yaml` | 1 | 相對於 sqlc.yaml 自己 |
| `.dependency-cruiser.cjs` 的例外 | 1 | 相對於前端套件 |
| `.claude/hooks/post-edit.sh` | 1 | `$web/node_modules` 是變數 |

### 跟原始任務寫法不同、或還不確定的地方

- [lessons.md](lessons.md) 的強制手段路徑有改：收工檢查會核對檔案存在，不改就過不了。敘事沒動，L-013 補一行說明模組已改名。
- `scripts/perf-report.sh` 仍用自己的參數，沒改吃 Makefile 的 `GAME`；等第二款遊戲再改。
- README 階段紀錄的「平台化」列只寫了模型，沒寫思考等級。
- `tools/go.mod`、`tools/actionlint/go.mod` 的模組名仍是 `memoryrush/tools…`；只給 `go tool -modfile` 用，沒有程式引用。

## 壓測（2026-12-05）

bot、伺服器與資料庫在同一台 16 核開發機上，每階多 150 間房：

| 房數 | tick 耗時 p99 | 排程延遲 p99 | 寫庫 p99 | 錯誤 |
|---|---|---|---|---|
| 150 | 0.299 ms | 1.511 ms | 31.556 ms | 0 |
| 300 | 0.868 ms | 2.841 ms | 57.6 ms | 0 |
| 450 | 2.164 ms | 19.696 ms | 80 ms | 0 |
| 600 | 3.426 ms | 72.173 ms | 235.687 ms | 0 |
| 750 | 6 ms | 190.031 ms | 1,256 ms | 137（127 條連線讀太慢被踢） |

tick 耗時始終低於 10 ms 的上限；750 房時延遲來自同機搶 CPU，這是推論，沒有分程序量。要量伺服器本身的上限，得把 bot 放到另一台（已列進路線圖）。

## 延後的事

- AI 生成的美術素材：畫面仍是程式繪製的占位。
- 手感參數調校：要真人在加延遲的網路上試玩。
- 示範影片、前端 FPS、部署：路線圖「之後」。
- 寫入逾時指標會把任何寫入錯誤都算成逾時：要在真實網路上重現。

## 環境上踩到的事

- 推 GitHub 走 SSH；HTTPS 遠端網址在沒有存憑證的機器上會失敗。
- 搬目錄後 Python bot 的虛擬環境會失效（腳本寫死舊路徑），在 `games/memory-rush/bots/python` 跑一次 `uv sync --reinstall`。
- 某台 WSL 連本機 28080、29090 埠會卡住，L5 改用 `MR_L5_ADDR=127.0.0.1:38080 MR_L5_ADMIN=127.0.0.1:39090`，原因沒查。
- 教訓總表在 [lessons.md](lessons.md)。
