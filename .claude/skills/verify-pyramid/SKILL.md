---
name: verify-pyramid
description: 跑驗證金字塔指定的層並輸出「指令＋結果」證據表。宣稱完成、通過或要開 PR 前使用。
argument-hint: "[fast|L0|L1|L2|L3|L4|L5|all]"
context: fork
agent: test-verifier
---

執行 `scripts/verify-report.sh $ARGUMENTS`（未指定時不帶參數，由腳本依「變更範圍 → 必跑層」表決定），把它的輸出原樣回傳。

- 證據表由腳本依每條指令的結束碼產生，格式見 `docs/verification.md`「證據表」。這份表要原樣貼進回報與 PR 的「證據」欄（憲法第 7 條），不可改寫或摘要。
