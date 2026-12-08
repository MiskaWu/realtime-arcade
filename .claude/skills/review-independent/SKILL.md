---
name: review-independent
description: 交給沒看過實作過程的獨立審查代理。PR 前、或動到 games/*/internal/{sim,room}、proto/、platform/ 後使用。
argument-hint: "[git 範圍，預設 origin/main...HEAD] [--security]"
context: fork
agent: code-reviewer
disable-model-invocation: true
---

審查範圍：$ARGUMENTS（預設 `origin/main...HEAD`）。

你只依據 diff、規格、憲法與你自己執行的檢查做判斷；跳過風格。
依 code-reviewer 的清單與輸出格式回報。若參數含 `--security` 或 diff 動到 `games/memory-rush/internal/api`、token、限流、依賴，另在結尾列出需要 `security-reviewer` 複審的項目。
