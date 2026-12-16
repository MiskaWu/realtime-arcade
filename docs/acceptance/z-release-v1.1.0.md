# Z 線：v1.1.0 上架（GM 示範身分、三款的驗算與重新整理處理）

擁有者 2026-12-16 17:30（台北）：「我希望能抓個時間今天晚上我們一起部屬到正式」「時間可以馬上 你好就做」。
v1.0.1（95365fd8）之後主線多了 109 顆，沒有新的資料庫遷移；正式環境照 ADR-0006 決策 5 不收依環境的秘密，範本的秘密和 v1.0.1 相同。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.1.0`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；`release.yml` 的 `tag` 步驟的格式檢查 |
| V2 | 正式環境放三款與兩個後台（`services.sh prod list` 是 `baccarat memory-rush slots gm backoffice`） | `deploy/ci/services.sh prod list` |
| V3 | tag `v1.1.0` 格式合格，遠端還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.1.0` 一節（日期寫「未上架」，部署成功後補）；GM 示範身分寫在 v1.1.0，v1.0.1 那一節改回當時上線的唯讀示範頁；v1.0.0、v1.0.1 補上部署日期，連結指向當時的 commit，並寫明 tag 沒建立的原因 | 上架檢查（讀那三節與連結） |
| V5 | 老虎機第三到五款不進正式環境：款式檔沒有 `stages`（裁決 D-2026-12-15-S2-01 決定 4、5，D-2026-12-16-S2-01 決定 4、5；律師看過專利之前不加 `prod`） | `TestStagingOnlyTitles`、`TestShippedTitleStages`（L1/L3） |
