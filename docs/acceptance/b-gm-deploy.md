# B 線：GM 後台上預備與正式環境（唯讀示範頁）

擁有者 2026-12-10：「全部服務都要有喔 後台 營運那些」「展示用的 所以可以給對方進去」。GM 後台的部署路徑（單元範本、`/gm/` 路由、大廳格子）在 [PS1–PS7](b-platform-services.md) 已經做好，缺的是伺服器。
伺服器由 GM 線做（`platform/gm/cmd/server`：給訪客看的唯讀示範頁，權限表與示範稽核紀錄，只收讀取、沒有登入與寫入路徑；讀 `MR_ADDR`、根路徑 `/readyz`、`/healthz`、補回 edge 剝掉的 `/gm` 前綴，和營運後台同一個形狀）；這一項把 GM 的宣告改成有伺服器，再放進正式環境（裁決 [D-2026-12-11-B-01](../decisions/2026-12-11-B-01.md)）。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| GD1 | `deploy/services.json` 的 `gm` 宣告 `caps: ["server"]`、`envs: ["next", "prod"]`：映像收 `/app/gm/server`，預備環境照真正的宣告放 GM 後台與營運後台 | `deploy/bundle/check.test.sh`（預備環境照宣告放兩個後台）；`deploy/ci/services.sh next platform`、`dirs server` |
| GD2 | 預備環境的部署包有 GM 自己的單元（只帶伺服器讀的與對外服務都要的變數、關機期限照程式實際的 10 秒、不拿秘密、只掛 edge），大廳的「開啟」連到 `/gm/` | `check.test.sh`（GM 的部署包、GM 單元的變數） |
| GD3 | 部署後 L6 走大廳點 GM 那一格：`/gm/` 與 `/gm/healthz` 都 200 | `deploy/smoke/l6.sh`（大廳每一格後台的「開啟」）；`image.yml` 的 `l6-next` |
| GD4 | 正式環境放 GM（`envs` 有 `prod`）：正式包有 GM 自己的單元、`check.sh` 放行，不拿秘密與 GM 的權杖、變數，帶 edge 的固定位址，正式大廳的「開啟」連到 `/gm/`；伺服器只收讀取（GR5）；宣告沒列 `prod` 時 `build.sh`、`check.sh` 照舊擋 | `check.test.sh`（正式環境放 GM、只放預備的宣告）；GM 線的 `TestOnlyGetAndHead` |
