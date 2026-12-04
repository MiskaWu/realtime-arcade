@AGENTS.md

# Claude Code 專屬

## 這個 repo 已經替你強制的事（不用記，會自動發生）

- 編輯檔案後自動格式化（`PostToolUse` hook）。
- 收工前自動跑 `make verify-fast`，失敗會把輸出丟回來（`Stop` hook）。
- 產生碼、黃金重播、`.env` 受 deny 規則保護；`git push`、`make golden-update`、編輯 `CONSTITUTION.md` 會先詢問。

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
哪種工作用哪個模型與思考等級，見 `docs/ai-workflow.md`；碰到 `internal/sim`、`internal/room`、`proto/` 的變更一律走獨立審查。
開發途中不用 Fable：派子代理時不指定 `fable`，原本該交給 Fable 的工作登記到 `docs/fable-queue.md`，收尾時統一處理。

## 工作方式

- 一個 session 做一件事，對應 `docs/roadmap.md` 的一個交付項；做完 `/clear`。
- 先寫會失敗的測試，再寫實作；測試從規格推導，不從實作推導。
- 回報時貼指令與輸出，不要只說「通過」。
- 需要外部事實（版本、API 行為）時先查證，結果登記到 `docs/references.md`。
