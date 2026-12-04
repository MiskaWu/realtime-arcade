# Lessons：錯誤 → 規則

同一類錯誤犯第二次，是流程的錯（[CONSTITUTION.md](../CONSTITUTION.md) 第 11 條）。
每遇到一類 bug（包含 AI 代理犯的、審查抓到的、CI 抓到但本該更早抓到的），就在這裡記一筆，並**盡可能**把它變成機器規則。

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
    E & F & G & H & I --> J[在本檔新增條目，狀態標記]
    J --> K["commit：fix: … + Lesson: L-xxx"]
```

在 Claude Code 中用 `/lesson <發生了什麼>` 走這個流程（`.claude/skills/lesson/`）。

**狀態**

| 狀態 | 意義 |
|---|---|
| 已強制 | 有 lint／測試／CI／hook 會擋下同類錯誤；「強制手段」欄必須指向實際存在的檔案與規則名（`scripts/check-lessons.sh` 檢查） |
| 部分強制 | 只擋下部分情況，說明缺口 |
| 僅慣例 | 無法自動化，已寫進 AGENTS.md；說明為什麼 |

**commit 規則**：`fix:` 開頭的 commit 必須有一行 `Lesson: L-xxx`，或 `Lesson: none（理由）`，例如「拼字錯誤」。由 lefthook `commit-msg` 與 CI 檢查。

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

### L-001　依記憶寫工具版本與 API，結果與現況不符

- 日期：2026-12-05　發現於：規格撰寫階段的查證
- 症狀：模型記憶中的 TypeScript、Go、Claude Code 設定格式與官方現況不同（例如 TypeScript 7 不含編譯器 API，ESLint 必須另用 6.x；`goroutineleak` profile 在 Go 1.27 已正式可用）。
- 根因：模型知識有截止時間，工具鏈每月都在變。
- 為什麼沒有更早被抓到：當時還沒有任何檢查。
- 修正：建立 [references.md](references.md) 作為唯一來源，未查證項目明列。
- 強制手段：`scripts/check-versions.sh`（CI `l0-static`）比對設定檔釘選版本與 references.md。
- 狀態：部分強制（只能檢查版本號一致，無法檢查「記憶中的 API 用法」；後者靠 L0 型別檢查與 lint 在實作時抓）
- 相關：憲法第 9 條

<!-- 新條目加在這裡，編號遞增，不重用 -->
