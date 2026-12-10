# Z 審查改成每張 PR 一份、一輪、只擋三類：驗收條件

來源：擁有者 2026-12-11 經協調線轉達，紀錄 [D-2026-12-11-Z-01](../decisions/2026-12-11-Z-01.md)。

範圍：派審腳本、審查提示與範本、審查閘門、審查 workflow 的結構化輸出，以及寫到審查規定的文件。不改憲法、`.claude/` 與 `CLAUDE.md`。

| # | 條件 | 檢查方式 |
|---|---|---|
| SP1 | `scripts/review-plan.sh` 第一輪對任何變更都只輸出一列；角色依路徑帶 `-security`、`-math`，模型依路徑是 Fable、Opus 或 Sonnet；不再派畫面或架構審查 | `scripts/review-plan.test.sh` |
| SP2 | 第二輪要帶第一輪的角色，第一輪沒有必須修（`-`）就拒絕；第三輪一律拒絕；舊的角色名稱不收 | `scripts/review-plan.test.sh` |
| SP3 | 審查閘門只在「通過」且必須修為 0 時放行；每條必須修都要標「不能玩」「積分或機率」「資安」之一、條數相符，否則算格式不對；審查者名單只有空白也擋 | `scripts/review-gate.test.sh` |
| SP4 | 審查 workflow 的結構化輸出必填 `must_fix_kinds`，只收三類，和閘門一致 | PR 說明附 schema 的 `jq` 檢查與 `make lint-ci` |
| SP5 | 審查範本寫明必須修只限三類，代理定義裡其他種類改列建議；第二輪複查把不屬於修法的改動列為必須修；四種角色在 workflow、fallback、recheck 三種模式都組得出提示 | `scripts/review-plan.test.sh` 的提示案例 |
| SP6 | 文件裡沒有留下舊做法：「必須修只限四種」「第三輪交裁決」「`general-reviewer`」只剩歷史紀錄（build-log、lessons、decisions） | PR 說明附 `git grep` 的輸出 |
| SP7 | `CONSTITUTION.md`、`.claude/`、`CLAUDE.md` 沒有改動 | `git diff --stat origin/main` |
| A | 07 A 節：A1、A2 | CI |
