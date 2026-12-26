# Z 線：v1.2.1 上架（收尾）

把 v1.2.0 之後合併的收尾帶上正式站（擁有者 2026-12-24：「把我們遺漏的東西把它做完，然後收個尾，就結束」）。
v1.2.0（8ead8176）之後主線多了 10 顆：#385（憑證到期自動開 issue）、#386（GM 示範拆成自己的服務）、#387（百家樂）、#388 與 #392（老虎機）、#389（GM 限流計數）、#390 與 #391（部署與 CI 的檢查）、#393（搶記憶體）、#394（文件）。
沒有資料庫遷移，協定沒有改；規則、機率、賠率都沒有改，百家樂的規則書只多了帳本騰位子、防灌上限與允許來源清單的說明。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署；部署完 `drill-prod` 對三款跑一段演練。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.2.1`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；`release.yml` 的 `tag` 步驟的格式檢查 |
| V2 | 正式環境放三款與三個後台服務（`services.sh prod list` 是 `baccarat memory-rush slots gm gm-demo backoffice`） | `deploy/ci/services.sh prod list` |
| V3 | tag `v1.2.1` 格式合格，遠端還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.2.1` 一節（日期寫「未上架」，部署成功後補），列出這一版正式環境看得到的改動 | 上架檢查（讀那一節） |
| V5 | v1.2.0 之後沒有資料庫遷移與協定改動 | `git diff --name-only 8ead8176..origin/main` 沒有 `db/migrations` 與 `proto/` |
| V6 | 同一個 commit 範圍先在預備站部署成功，部署摘要的資料碟那一列是「通過」 | `image.yml` 在 `main` 的執行紀錄 |
| V7 | 正式部署後，摘要的資料碟那一列是「通過」，三款的演練跑完 | `release.yml` 的部署摘要與 `drill-prod` job |
| V8 | 正式站的 `/gm-demo/` 免登入進得去，營運後台回報憑證到期日 | 部署後開頁面；手動跑一次 `svc-cert-expiry`，摘要的正式站那行讀得到日期 |
