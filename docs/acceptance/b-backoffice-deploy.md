# B 線：營運後台上預備環境（示範版）

營運後台（`platform/backoffice`，#156）照平台服務的宣告式路徑（[PS1–PS7](b-platform-services.md)）加一項，先放預備環境，正式站跟著上架再加 `prod`。
這一版是示範資料（契約替身與演練 bot 的數字）：不連遊戲、不連資料庫、不拿秘密。進入點由 D 線補（`platform/backoffice/cmd/server`：讀 `MR_ADDR`、根路徑 `/readyz`、`/healthz`、把 edge 剝掉的前綴補回去）。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| BO1 | `deploy/services.json` 宣告 `backoffice`（`kind: platform`、`caps: ["server"]`、`envs: ["next"]`）：映像收 `/app/backoffice/server`，預備環境的部署包有它的單元，正式環境的不收（`build.sh` 擋、`check.sh` 也擋） | `deploy/ci/services.sh next list`、`dirs server`；`deploy/bundle/check.test.sh`（正式包收營運後台的兩種寫法都擋） |
| BO2 | 單元範本 `<專案>-x-backoffice@.container`：進入點 `/app/backoffice/server`、只掛 edge、環境變數只收它自己那一列名單（`MR_ADDR`、`MR_SHUTDOWN_TIMEOUT_MS`、`MR_TRUSTED_PROXIES`、`GOMEMLIMIT`）、不收秘密、卷、`Exec=`；寫錯的每一種都擋下並說出是哪一條 | `check.test.sh`（營運後台的 11 個案例） |
| BO3 | edge 把 `/backoffice/` 照遊戲的區塊轉送：剝前綴、覆寫 `X-Real-IP`、帶內容安全政策、少斜線補上、管理路徑 404；大廳的「開啟」連到 `/backoffice/` | `DOCKER=podman deploy/bundle/site.test.sh`（實際打） |
| BO4 | L6 走 edge 時，大廳每一格後台的「開啟」頁面與 `/<後台>/healthz` 都 200；連到站外或少了結尾斜線記未通過 | `deploy/smoke/l6.test.sh` |
