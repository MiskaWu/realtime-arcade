# 本機 L0 也跑 CI 只在 PR 跑的 git 檢查：驗收條件

來源：協調線 2026-12-10 的交辦。#138 本機 `make verify-l0` 綠、CI 的 l0-static 紅在「憲法第 5 條：動到 sim 要附測試」：
這一步只在 `pull_request` 事件跑，本機的 L0 與收工檢查都沒有它。教訓是 [L-028](../lessons/L-028.md) 同一類（本機 L0 與 CI l0 的清單分岔）。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | ci.yml l0-static 只在 `pull_request` 跑、而且只需要 git 的步驟（動到 sim 要附測試、提交訊息與作者信箱）改成呼叫 make 目標，`make verify-l0` 也跑同一個目標；不經 make 的例外只剩需要 PR 說明的證據表 | `scripts/ci-parity.test.sh`（突變：CI 改回直接呼叫腳本、verify-l0 拿掉任一個目標，各自轉紅） |
| S2 | 本機的基準是 HEAD 與 `origin/main` 的分岔點；在 main 上、沒有 `origin/main`、或（提交訊息檢查）分支上還沒有自己的 commit 時略過，印一行原因、結束碼 0；CI 傳了基準（`PR_BASE`）就照用、不略過 | `scripts/pr-check.test.sh` |
| S3 | 動到 sim 要附測試的檢查在本機也看未 commit 與未追蹤的變更；主線在分岔點之後的變更不算分支的 | `scripts/check-sim-tests.test.sh` |
| S4 | 收工前的 `make verify-fast` 也跑這兩個目標，略過時印出原因 | `scripts/ci-parity.test.sh`（突變：verify-fast 拿掉任一個轉紅）；實跑輸出寫在 PR |
| S5 | 對照：從本分支開一個動了 sim 沒附測試的暫時分支，本機 `make verify-l0` 紅並點名那款遊戲；本分支 `make verify-l0` 綠 | 本機實跑，指令與輸出寫在 PR |
| S6 | （#143 資安快審建議）`CI=true` 而 `PR_BASE` 是空的，`pr-check.sh` 失敗並說明，在 main 上或沒有 `origin/main` 也不略過；ci.yml 跑這兩個目標的步驟都傳 `PR_BASE`、只在 `pull_request` 跑 | `scripts/pr-check.test.sh`；`scripts/ci-parity.test.sh`（突變：拿掉任一步的 `PR_BASE`、提交訊息那一步不限 `pull_request`，各自轉紅） |
| S7 | （同上）CI（`PR_BASE` 有值）時，動到 sim 的檢查只看分岔點到 HEAD 的 commit，工作樹裡的檔不算 | `scripts/check-sim-tests.test.sh` |
| S8 | （同上）找不到 repo 的根目錄時，動到 sim 的檢查失敗並說明，不 `cd ""` 留在原地往下跑 | `scripts/check-sim-tests.test.sh` |
| A | 必要檢查全綠、獨立審查「必須修」為 0（動到 `.github/` 加資安審查）、證據表由腳本產生 | CI；審查 workflow |
