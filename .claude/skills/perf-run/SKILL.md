---
name: perf-run
description: 壓測與 profile 流程：跑 L5、抓 profile、交給 perf-analyst 解讀、更新指標表。做效能相關變更或要更新 README 指標時使用。
argument-hint: "<情境，例如 rooms=200 duration=5m>"
disable-model-invocation: true
---

情境：$ARGUMENTS

1. 確認工作樹乾淨並記下 commit；壓測期間不要跑其他重負載。
2. `make verify-l5`（參數依情境）→ 產出 `games/<遊戲>/perf/results/<日期>-<commit>.json`；`make bench PKG=…` → `games/<遊戲>/perf/profiles/`。
3. 交給 `perf-analyst` 代理解讀（附結果檔與 profile 路徑）。
4. 若做了最佳化：前後各跑一次，用 `benchstat` 比較，貼出輸出。
5. `make perf-report` 更新 README 指標表；沒量到的維持 TBD（憲法第 8 條）。
