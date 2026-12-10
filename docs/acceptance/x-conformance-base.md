# X 符合性檢查的比對基準改成分岔點：驗收條件

來源：協調線 2026-12-10 交辦。#116 移掉老虎機 `stats-interface` 那列待補項目之後，在它之前開的分支（GM PR、mr/lobby-link、p/sourcelimit、mr/arcadeops-stats 等）在 PR 頂端跑 `scripts/check-game-conformance.sh` 都被誤判成「新增待補項目」，L0 紅、擋合併，#132 因此重切一次。這次只收緊誤判，不放寬「PR 自己新增待補列要附新裁決」。

| # | 條件 | 檢查方式 |
|---|---|---|
| XC1 | 沒有指定 `CONFORMANCE_BASE` 時，「待補清單只能變短」（第 5 項）與 platform 模組清單「只能收緊」（第 11 項）都以 HEAD 與 `origin/main` 的分岔點（`git merge-base`）比對：主線在分岔後移掉的待補列、加上的 platform 清單列，分支沒動就不算分支新增或刪除 | `scripts/check-game-conformance.test.sh`「基準：主線在分岔後移掉一列…」「基準：主線在分岔後加了一列平台清單…」 |
| XC2 | 分支自己新增的待補列，沒附這個 PR 新增的裁決照樣擋 | 同檔「基準：分支自己新增一列、沒附新裁決（PR 頂端），照樣擋」 |
| XC3 | 兩種 checkout 都對：PR 頂端（本機的 verify、證據表）與合併結果（CI 的 l0，checkout 的預設）；合併結果裡分支自己新增的列照樣擋 | 同檔「基準：合併結果（CI 的 checkout）也放行」「基準：合併結果裡分支自己新增的一列，照樣擋」 |
| XC4 | `CONFORMANCE_BASE` 照樣可以覆寫基準（腳本測試用）；找不到分岔點時退回 `origin/main`，沒有 `origin/main` 時沿用原本的處理（CI 失敗、本機略過並提示） | 既有的 `check-game-conformance.test.sh` 各案 |
