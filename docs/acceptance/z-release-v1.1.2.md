# Z 線：v1.1.2 上架（老虎機自訂玩家種子、百家樂與 GM 的來源限制）

擁有者 2026-12-17：「發 v1.1.2」。
v1.1.1（4fe31563）之後主線多了 11 顆，沒有新的資料庫遷移；正式環境照 ADR-0006 決策 5 不收依環境的秘密，範本的秘密和 v1.1.1 相同（`deploy/bundle/vars.tsv` 的改動只在預備環境的 GM 列）。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.1.2`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；`release.yml` 的 `tag` 步驟的格式檢查 |
| V2 | 正式環境放三款與兩個後台（`services.sh prod list` 是 `baccarat memory-rush slots gm backoffice`） | `deploy/ci/services.sh prod list` |
| V3 | tag `v1.1.2` 格式合格，遠端還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.1.2` 一節（日期寫「未上架」，部署成功後補），列出這一版正式環境看得到的改動；只在預備環境的改動（搶記憶體的 GM 局紀錄查詢）不列 | 上架檢查（讀那一節） |
