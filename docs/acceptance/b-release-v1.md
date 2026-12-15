# B 線：第一次正式上架（v1.0.0，三款試營運）

擁有者 2026-12-10：「三款都上 後面繼續修」。三款都還有第 14 條的待補項目，依修正案（[D-2026-12-10-Z-01](../decisions/2026-12-10-Z-01.md)）只能以試營運上架。
這個 PR 只放上架清單與更新紀錄；合併進 `main` 就觸發 `release.yml`，擁有者核准 `prod` 環境後才部署。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| R1 | `release/manifest.json` 是 `v1.0.0`，`games` 是陣列，三款都寫成 `{"id": "<遊戲>", "stage": "trial"}`；符合性檢查放行（三款各印一行「以試營運上架」的警告） | `CI=true scripts/check-game-conformance.sh`（`release.yml` 的 `check` 第一步、L0 的治理檢查） |
| R2 | 正式環境放三款（`services.sh prod list` 是 `baccarat memory-rush slots`，沒有略過的）；正式部署包產生得出來並通過 `check.sh` | `deploy/ci/services.sh prod list`、`prod skipped`；`deploy/bundle/build.sh arcade …` |
| R3 | 正式與預備的大廳三款都標「試營運」，不再有「預覽版」 | 產生的 `site.caddy` 裡每款都有 `data-testid="lobby-trial-<遊戲>"`、沒有 `lobby-unlisted-` |
| R4 | tag `v1.0.0` 格式合格，本機與遠端都還沒有 | `release.yml` 的 `tag` 步驟（jq＋`git rev-parse`）；`git ls-remote --tags origin` |
| R5 | `CHANGELOG.md` 有 `v1.0.0` 一節，日期寫「未上架」（部署成功後補）；不寫已通過數學複核、不宣稱玩家可以驗算、不寫伺服器不能挑選結果（百家樂規章狀態行、老虎機規章 §171） | 人工核對；`grep -nE '驗算\|重算\|複核\|挑選' CHANGELOG.md` 沒有結果 |
| R6 | 大廳目錄的介紹不宣稱還沒做好的功能：驗算面板還在待補清單時，沒有驗算、重算、公平這類字；GM 後台那格寫明是示範（2026-12-16 起寫「用示範身分」、示範的帳只記在後台） | `web-lobby/render.test.sh`（「大廳目錄沒有驗算、重算、公平這類宣稱」）；教訓 [L-304](../lessons/L-304.md) |
