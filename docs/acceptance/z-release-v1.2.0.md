# Z 線：v1.2.0 上架（營運後台在正式站讀真實統計）

把營運後台接三款真實統計帶上正式站（ADR-0006 決策 5、D-2026-12-18-D-01，#382）。
平台那件的條件已成立：主機平台的租戶檢查改成擋下（ADR-0006 步驟 2、3），擁有者 2026-12-18 承擔剩下的一條通道（「先放」），正式環境的憑據、營運金鑰、演練金鑰與 GitHub 的演練金鑰都由擁有者放好。
v1.1.3（9ee8b428）之後主線多了 24 顆：營運後台正式站（#382）、三款憑據過期照常收玩家（#363、#367、#374）、GM 後台（#361、#365、#366、#368、#370–#372、#375、#379、#383）、演練（#362、#373、#377）、內部連線（#360）、測試修正（#364、#369、#376、#378）與文件（#359、#381）。
沒有資料庫遷移，協定沒有改；三款的規則書只多了憑據過期與演練流量的說明，規則、機率、賠率都沒有改。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署；部署完 `drill-prod` 對三款跑一段演練。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.2.0`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；`release.yml` 的 `tag` 步驟的格式檢查 |
| V2 | 正式環境放三款與兩個後台（`services.sh prod list` 是 `baccarat memory-rush slots gm backoffice`） | `deploy/ci/services.sh prod list` |
| V3 | tag `v1.2.0` 格式合格，遠端還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.2.0` 一節（日期寫「未上架」，部署成功後補），列出這一版正式環境看得到的改動 | 上架檢查（讀那一節） |
| V5 | v1.1.3 之後沒有資料庫遷移與協定改動 | `git diff --name-only 9ee8b428..origin/main` 沒有 `db/migrations` 與 `proto/` |
| V6 | 部署後營運後台經 edge 就緒，三款的演練跑完（ADR-0006 步驟 7） | `release.yml` 的 `drill-prod` job 綠 |
