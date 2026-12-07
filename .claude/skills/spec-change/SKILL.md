---
name: spec-change
description: 修改規格、協定或規則數值的標準流程。要改 games/memory-rush/docs/spec/、proto/ 或 games/memory-rush/internal/sim/rules/rules.go 時使用。
argument-hint: "<要改什麼與為什麼>"
disable-model-invocation: true
---

變更內容：$ARGUMENTS

1. 判斷影響：會改變「同種子同輸入的結果」嗎？（是 → `rules_version + 1`）線格式或語意不相容嗎？（是 → 不能在 v1 做，開該遊戲協定套件的 v2（例如 `memoryrush.v2`），憲法第 4 條）
2. 先改規格文件（game-rules / netcode / protocol），寫明變更理由。
3. 改常數或 proto；`make proto`；`buf breaking` 必須通過。
4. 先更新或新增會失敗的測試，再改實作。
5. 規則有變：`make golden-update`（會詢問人），PR 說明哪條規則改了。
6. 跑 `/verify-pyramid all`，再 `/review-independent`。
