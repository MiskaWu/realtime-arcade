---
name: verify-pyramid
description: 跑驗證金字塔指定的層並輸出「指令＋結果」證據表。宣稱完成、通過或要開 PR 前使用。
argument-hint: "[fast|L0|L1|L2|L3|L4|L5|all]"
context: fork
agent: test-verifier
---

依 `docs/verification.md` 執行驗證層：$ARGUMENTS（未指定時，依「變更範圍 → 必跑層」表由 `git diff --name-only main...HEAD` 決定）。

- `fast` = `make verify-fast`；`L0`…`L5` = `make verify-l0`…`make verify-l5`；`all` = `make verify`。
- 回傳 test-verifier 規定格式的證據表。這份表要原樣貼進回報與 PR 的「證據」欄（憲法第 7 條）。
