@AGENTS.md

# Claude Code 專屬

## 這個 repo 已經替你強制的事（不用記，會自動發生）

- 編輯檔案後自動格式化（`PostToolUse` hook）。
- 收工前自動跑 `make verify-fast`，涵蓋相對 `origin/main` 的全部變更（已 commit、未 commit、未追蹤），失敗會把輸出丟回來（`Stop` hook）。
- 推送非 `main` 的分支放行；推送 `main`、強制推送、刪遠端分支、打 tag、核准 `prod` 部署、設定 commit 狀態或檢查結果、改規則集、秘密與變數、`aws` 與 `tofu` 指令一律被拒。
- 產生碼、黃金重播、`.env` 受 deny 規則保護；編輯 `CONSTITUTION.md` 與 `.claude/settings.json` 會先詢問。
- 重寫黃金重播或三角函數表的四條路都會先詢問（憲法第 5 條）：`make golden-update`、`make gen-tables`，以及它們底下的 `go run …/cmd/replay record`、`go generate`。
- `.github/**` 可直接編輯（workflow 這幾天要頻繁新增）；補償是動到它的 PR 一律加 `security-reviewer`，審查 workflow 用基準分支的版本。
- 本機 commit、加套件、改規格與協定、`make migrate*` 放行（2026-12-05 擁有者為了無人值守開發決定）。

設定在 `.claude/settings.json`；hook 腳本在 `.claude/hooks/`。真正的防線是 `main` 的規則集與必要檢查，這裡是第二層。

## Skills

| 指令 | 用途 |
|---|---|
| `/verify-pyramid [fast\|L0…L5\|all]` | 跑驗證層並輸出證據表 |
| `/acceptance <項目>` | 從 `docs/acceptance/` 取出條件並逐項驗證 |
| `/review-independent [範圍]` | 交給沒看過實作過程的審查代理 |
| `/new-game <id>` | 新增一款遊戲：骨架、規章、企劃書、設計產物、conformance |
| `/lesson <發生了什麼>` | 把一類錯誤記成 `docs/lessons/<編號>.md`（一條一檔）並補上防線 |
| `/spec-change <要改什麼>` | 改規格、協定或規則數值的標準流程 |
| `/perf-run <情境>` | 壓測與 profile 流程 |
| `/asset-review <檔案或目錄>` | 素材自我審查 |

名稱刻意避開內建的 `/verify` 與 `/code-review`。

## Subagents

定義在 `.claude/agents/`：`code-reviewer`、`architecture-reviewer`（設計評分表）、`security-reviewer`、`math-reviewer`（Fable）、`design-reviewer`（UI 檢查清單）、`judge`（裁決）、`test-verifier`、`perf-analyst`、`asset-reviewer`。
模型與思考等級照 [docs/ai-workflow.md](docs/ai-workflow.md)（內容依 `docs/handoff/11`）；Fable 用於數學規格、核心路徑的獨立審查與高風險裁決。派子代理時明確指定模型與等級。
碰到 `games/*/internal/sim`、`games/*/internal/room`、`proto/`、`platform/` 的變更一律走獨立審查。

## 工作方式

- 一個 session 做一件事，對應 `games/<遊戲>/docs/roadmap.md` 的一個交付項；做完 `/clear`。目錄與抽取規則見 docs/adr/0001-monorepo-platform.md。
- 先寫會失敗的測試，再寫實作；測試從規格推導，不從實作推導。
- 回報時貼指令與輸出，不要只說「通過」。
- 需要外部事實（版本、API 行為）時先查證，結果登記到 `docs/references.md`。
- 遇到要決定的事照 AGENTS.md「自主決策」處理，不停下來等人。
- 不得審查自己寫的 PR；審查由審查 workflow 或另一個全新情境的 session 執行。
- 生圖只在擁有者本機、有 easel 的 session 進行；其他 session 遇到需要素材的工作，把需求寫進 `art/requests/` 後繼續用占位。
