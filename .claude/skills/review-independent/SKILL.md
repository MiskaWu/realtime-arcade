---
name: review-independent
description: 交給沒看過實作過程的獨立審查代理。PR 前、或動到 internal/sim、internal/room、proto/ 後使用。
argument-hint: "[git 範圍，預設 main...HEAD] [--security]"
context: fork
agent: code-reviewer
disable-model-invocation: true
---

審查範圍：$ARGUMENTS（預設 `main...HEAD`）。

你只依據 diff、規格、憲法與你自己執行的檢查做判斷；跳過風格。
依 code-reviewer 的清單與輸出格式回報。若參數含 `--security` 或 diff 動到 `internal/api`、token、限流、依賴，另在結尾列出需要 `security-reviewer` 複審的項目。

注意：`context: fork` 是否完全不帶主對話歷史尚待實測（docs/references.md §6 第 7 項）。
