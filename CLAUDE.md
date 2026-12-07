@AGENTS.md

# Claude Code 專屬

## 這個 repo 已經替你強制的事（不用記，會自動發生）

- 編輯檔案後自動格式化（`PostToolUse` hook）。
- 收工前自動跑 `make verify-fast`，失敗會把輸出丟回來（`Stop` hook）。
- 產生碼、黃金重播、`.env` 受 deny 規則保護；`git push`、編輯 `CONSTITUTION.md` 與 `.claude/settings.json` 會先詢問。
- 重寫黃金重播或三角函數表的四條路都會先詢問（憲法第 5 條）：`make golden-update`、`make gen-tables`，以及它們底下的 `go run …/cmd/replay record`、`go generate`。2026-12-07 擁有者決定恢復；只改 make 目標擋不住，因為底下的指令原本直接放行。
- 2026-12-05 起，專案擁有者為了無人值守開發，放行本機 commit、加套件、改規格與協定、`make migrate*`（原本都要詢問），目前維持放行。

設定在 `.claude/settings.json`；hook 腳本在 `.claude/hooks/`。

## Skills

| 指令 | 用途 |
|---|---|
| `/verify-pyramid [fast\|L0…L5\|all]` | 跑驗證層並輸出證據表 |
| `/review-independent [範圍]` | 交給沒看過實作過程的審查代理 |
| `/lesson <發生了什麼>` | 把一類錯誤記進 lessons.md 並補上防線 |
| `/spec-change <要改什麼>` | 改規格、協定或規則數值的標準流程 |
| `/perf-run <情境>` | 壓測與 profile 流程 |
| `/asset-review <檔案或目錄>` | 素材自我審查 |

名稱刻意避開內建的 `/verify` 與 `/code-review`。

## Subagents

`code-reviewer`、`test-verifier`、`perf-analyst`、`security-reviewer`、`asset-reviewer`，定義在 `.claude/agents/`。
哪種工作用哪個模型與思考等級，見 `docs/ai-workflow.md`；碰到 `games/*/internal/sim`、`games/*/internal/room`、`proto/`、`platform/` 的變更一律走獨立審查。
開發途中不用 Fable：派子代理時不指定 `fable`，原本該交給 Fable 的工作登記到 `docs/fable-queue.md`，收尾時統一處理。

## 工作方式

- 一個 session 做一件事，對應 `games/<遊戲>/docs/roadmap.md` 的一個交付項；做完 `/clear`。目錄與抽取規則見 docs/adr/0001-monorepo-platform.md。
- 先寫會失敗的測試，再寫實作；測試從規格推導，不從實作推導。
- 回報時貼指令與輸出，不要只說「通過」。
- 需要外部事實（版本、API 行為）時先查證，結果登記到 `docs/references.md`。
