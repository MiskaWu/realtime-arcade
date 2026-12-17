# Z 線：v1.1.3 上架（三款遊戲的演出）

擁有者 2026-12-17 看過演出樣稿：「演出不錯 補上去」。三款都上預備環境、擁有者看過之後才合併這一張。
v1.1.2（a32520ea）之後主線多了 6 顆：三款的演出（#351、#353、#354、#357）、老虎機部署後檢查的修正（#356）與文件（#350）。
只動三款的前端、素材、部署後檢查與文件，沒有資料庫遷移，伺服器、協定、`deploy/bundle` 都沒有改。
合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| V1 | `release/manifest.json` 是 `v1.1.3`，三款照舊 `stage: trial`；符合性檢查放行 | `scripts/check-game-conformance.sh`（`CI=true`）；`release.yml` 的 `tag` 步驟的格式檢查 |
| V2 | 正式環境放三款與兩個後台（`services.sh prod list` 是 `baccarat memory-rush slots gm backoffice`） | `deploy/ci/services.sh prod list` |
| V3 | tag `v1.1.3` 格式合格，遠端還沒有 | `release.yml` 的 `tag` 步驟；`git ls-remote --tags origin` |
| V4 | `CHANGELOG.md` 有 `v1.1.3` 一節（日期寫「未上架」，部署成功後補），列出這一版正式環境看得到的改動 | 上架檢查（讀那一節） |
| V5 | v1.1.2 之後沒有動到伺服器、協定、遷移與部署範本 | `git diff --name-only a32520ea..origin/main` 只有 `games/*/web`、`games/*/docs`、`games/baccarat/RULES.md`、`art/`、`deploy/smoke/games`、`docs/` 與根目錄的說明文件 |
