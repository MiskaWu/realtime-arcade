# B 線：GM 後台上預備環境（唯讀加展示身分）

擁有者 2026-12-10：「全部服務都要有喔 後台 營運那些」「展示用的 所以可以給對方進去」。GM 後台的部署路徑（單元範本、`/gm/` 路由、大廳格子）在 [PS1–PS7](b-platform-services.md) 已經做好，缺的是伺服器。
伺服器由 GM 線做（`platform/gm/cmd/server`：唯讀加免登入展示身分；讀 `MR_ADDR`、根路徑 `/readyz`、`/healthz`、補回 edge 剝掉的 `/gm` 前綴，和營運後台同一個形狀）；這一項只把 GM 的宣告改成有伺服器。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| GD1 | `deploy/services.json` 的 `gm` 宣告 `caps: ["server"]`、`envs: ["next"]`：映像收 `/app/gm/server`，預備環境照真正的宣告放 GM 後台與營運後台 | `deploy/bundle/check.test.sh`（預備環境照宣告放兩個後台）；`deploy/ci/services.sh next platform`、`dirs server` |
| GD2 | 預備環境的部署包有 GM 自己的單元（`MR_GM_ENV=staging`、不拿秘密、只掛 edge），大廳的「開啟」連到 `/gm/`；正式環境照舊不收 | `check.test.sh`（GM 的部署包、正式包擋 GM） |
| GD3 | 部署後 L6 走大廳點 GM 那一格：`/gm/` 與 `/gm/healthz` 都 200 | `deploy/smoke/l6.sh`（大廳每一格後台的「開啟」）；`image.yml` 的 `l6-next` |
