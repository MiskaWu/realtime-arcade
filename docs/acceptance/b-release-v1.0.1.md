# B 線：v1.0.1 上架（營運後台與 GM 後台以示範資料上正式站）

擁有者 2026-12-11 01:40（協調線轉述）：「趕快看能不能把正式頁上去」「GN 後台跟營運後台，他們也趕快把正式最正常的補上去」。
兩個後台放正式環境的部署設定在 `b/platform-prod`（GM：裁決 [D-2026-12-11-B-01](../decisions/2026-12-11-B-01.md)；營運後台：分來源限流 #161 之後）；這一項只升上架清單的版本、寫更新紀錄、對齊大廳的標籤。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.0.1`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；上架檢查的嚴格格式 |
| V2 | 正式環境放三款與兩個後台（`services.sh prod list` 是 `baccarat memory-rush slots gm backoffice`）；正式部署包產生得出來並通過 `check.sh`，有兩個後台各自的單元，正式大廳的「開啟」各自連到 `/gm/`、`/backoffice/`，三款標「試營運」 | `deploy/ci/services.sh prod list`；`build.sh`＋`check.sh`；產生的 `site.caddy` |
| V3 | tag `v1.0.1` 格式合格，本機與遠端都還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.0.1` 一節（日期寫「未上架」，部署成功後補）與連結；寫明兩個後台是示範資料，沒有驗算、公平這類宣稱 | 上架檢查（`grep` 那一節） |
| V5 | 大廳 GM 那格的標籤和現況一致：這一版免登入，標「免登入」 | `web-lobby/catalog.json`（`jq`） |
