# Z README 的數字表照腳本重跑：驗收條件

來源：作品頁照 README 的數字表引用 repo 的統計，2026-12-11 作品頁那場核對時發現 README 停在 2026-12-09 23:38 的快照（協調線轉述）。

範圍：README 的「被門檻擋下的 PR」那句與「可查的統計」表，以及 `docs/results/gate-stats.json`。只改數字與現查時間，不改說法、限制或連結。

| # | 條件 | 檢查方式 |
|---|---|---|
| RS1 | 「被門檻擋下的 PR」那句的每個數字，和同一次 `scripts/gate-stats.sh` 產生的 `docs/results/gate-stats.json` 的 totals 一致 | 對照 PR 說明附的腳本輸出 |
| RS2 | 「可查的統計」表每一格都能用表上寫的指令在現查時間重現；現查時間是台北時間 | PR 說明附每條指令的輸出 |
| RS3 | 除了數字與時間，README 沒有其他改動 | `git diff` 審查 |
| A | 07 A 節：A1、A2 | CI |
