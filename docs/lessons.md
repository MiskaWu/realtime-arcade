# Lessons：錯誤 → 規則

同一類錯誤犯第二次，是流程的錯（[CONSTITUTION.md](../CONSTITUTION.md) 第 11 條）。
每遇到一類 bug（包含 AI 代理犯的、審查抓到的、CI 抓到但本該更早抓到的），就記一筆（一條一檔，見「條目」），並**盡可能**把它變成機器規則。

## 流程

```mermaid
flowchart LR
    A[發現 bug] --> B[寫重現測試，確認失敗]
    B --> C[修正，測試轉綠]
    C --> D{能變成機器規則嗎？}
    D -->|lint 規則| E[改 .golangci.yml / eslint.config.js / depcruise]
    D -->|測試| F[加性質測試 / 黃金重播 / 共用向量]
    D -->|CI 檢查| G[加 scripts/check-*.sh 與 ci.yml job]
    D -->|hook| H[改 .claude/settings.json 或 lefthook.yml]
    D -->|都不行| I[寫進 AGENTS.md「容易踩的地方」並說明為何無法自動化]
    E & F & G & H & I --> J["新增 docs/lessons/L-xxx.md，狀態標記"]
    J --> K["commit：fix: … + Lesson: L-xxx"]
```

在 Claude Code 中用 `/lesson <發生了什麼>` 走這個流程（`.claude/skills/lesson/`）。

**狀態**

| 狀態 | 意義 |
|---|---|
| 已強制 | 有 lint／測試／CI／hook 會擋下同類錯誤；「強制手段」欄必須指向實際存在的檔案與規則名（`scripts/check-lessons.sh` 檢查） |
| 部分強制 | 只擋下部分情況，說明缺口 |
| 僅慣例 | 無法自動化，已寫進 AGENTS.md；說明為什麼 |

**commit 規則**：`fix:` 開頭的 commit 必須有一行 `Lesson: L-xxx`，或 `Lesson: none（理由）`，例如「拼字錯誤」。由 lefthook `commit-msg` 與 CI 檢查。任何 commit 的 `Lesson:` 行裡寫到的每一個編號，都要有那一條的 `docs/lessons/<編號>.md`，檔內行首的標題就是 `### <編號>`（範本 L-000 不算）；CI 的 `scripts/check-commit-msgs.sh` 看合併後的樹檢查。

## 範本

```markdown
### L-000　<一句話描述這一類錯誤>

- 日期：YYYY-MM-DD　發現於：<L0–L6 / 審查代理 / 手動遊玩 / 線上>
- 症狀：<看到什麼>
- 根因：<為什麼會發生，指出是哪一類錯誤，而不只是這一次>
- 為什麼沒有更早被抓到：<哪一層應該抓到但沒抓到>
- 修正：<commit 或 PR>
- 強制手段：<檔案:規則名 或 測試名>
- 狀態：已強制 / 部分強制 / 僅慣例
- 相關：<其他 L-xxx、規格章節>
```

## 條目

條目一條一檔放在 [lessons/](lessons/)，檔名就是編號（`L-001.md`、`L-1500.md`，不補零），編號照 [docs/handoff/04](handoff/04-lanes.md)「減少衝突的設計」的分段遞增、不重用；本檔不列索引（每條都要加一列，衝突就搬回來了），條目寫回本檔會被 `scripts/check-lessons.sh` 擋下（[D-2026-12-09-Z-09](decisions/2026-12-09-Z-09.md)）。
