# B 線：平台服務的部署路徑與 GM 後台

來源：協調線 2026-12-09 給 B 線的兩則工作說明。第一則要 GM 服務呼叫百家樂管理用的兩個內部端點；第二則給 GM 的規格，並要求非遊戲服務的部署路徑要宣告式（服務清單裡標 `kind: platform`），不在各腳本各寫特例。兩則都要求資安審查必派。
呼叫百家樂的內部端點（私有網路與權杖）依裁決 [D-2026-12-10-B-01](../decisions/2026-12-10-B-01.md) 的丙拆出本項，交件後從新的 main 另開；本項的 GM 不呼叫遊戲，顯示百家樂沒部署。做法見 `deploy/README.md`「平台服務」。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| PS1 | 平台服務宣告在 `deploy/services.json`，每一筆恰好 `id`、`kind: platform`、`caps`、`envs` 四個欄位；能力和目錄樹兩個方向一致，和遊戲不同名；寫錯的每一種（含多了欄位）都擋下並說出哪一筆 | `deploy/ci/ci.test.sh`（服務清單） |
| PS2 | 映像、部署包、L6 問同一支 `deploy/ci/services.sh`：映像收宣告了 `server` 的遊戲與平台服務（`/app/<id>/`），部署包收這個環境的遊戲與 `envs` 列了這個環境的平台服務，L6 只打遊戲；新的平台服務不用改 Dockerfile、workflow 或部署包腳本 | `ci.test.sh`；`deploy/bundle/check.test.sh`；`make -C deploy print` |
| PS3 | 平台服務只進 `envs` 列了的環境：宣告沒列 `prod` 的，正式環境的部署包不收（GM 2026-12-11 起放正式環境，2026-12-16 起只有示範身分，裁決 [D-2026-12-11-B-01](../decisions/2026-12-11-B-01.md)） | `check.test.sh`（換一份 GM 只放預備的宣告：`build.sh arcade … gm` 擋下；`check.sh` 不讀換宣告的環境變數，比的是 repo 裡的宣告） |
| PS4 | `/gm/` 照遊戲轉送（剝前綴、覆寫 `X-Real-IP`、擋管理路徑），大廳的 GM 後台那一格是「開啟」連到 `/gm/`；沒放 GM 時大廳不列它、`/gm/` 是 404 | `site.test.sh`（另起一份放了 GM 的站台設定）；`web-lobby/render.test.sh`；`check.test.sh` |
| PS5 | 平台服務不呼叫遊戲：任何部署包的任何單元都不拿平台服務的權杖（秘密名稱不分大小寫）、不寫 `MR_<服務>_…` 變數（自己的單元也不寫）、不開內部端點（範本檢查 `lint.sh` 照 `deploy/services.json` 的服務清單擋）；平台服務自己的單元只放進 `envs` 列了的環境、只加入 edge、不收秘密、卷、相依與 `Exec=`、環境變數只收範本的鍵而且不帶網址、映像和搶記憶體的一樣、進入點照服務名稱；`quadlet/` 裡沒有資料夾（drop-in 一律不收），專案的網路只有 `<專案>.network` | `check.test.sh`（放了 GM 的兩份部署包的內容、正式包放了 GM）；`lint.test.sh`（平台服務的權杖與變數、內部端點、網段、GM 的網路、卷、相依、`Exec`、網址、進入點、環境）；部署包裡的檔只來自選法表，沒有 drop-in |
| PS6 | 部署包的單元只有 `.container`、`.network`、`.volume`，每一段只收白名單裡的鍵（`PodmanArgs=`、`GlobalArgs=`、`ExecStartPre=`、`AddHost=` 這類都不收）；`Network=` 不用 `host`／`container:`／`ns:`／部署包以外的網路；`Volume=` 只掛部署包裡的具名卷；`NetworkName=`、`VolumeName=` 等於檔名；`Environment=` 一行一個不加引號；鍵名前後的空白照 systemd 去掉再比對 | `lint.test.sh`（逐行白名單、鍵白名單與值的格式的案例） |
| PS7 | edge 在根目錄與每款前綴底下擋 `/internal`（遊戲現在不開給平台服務的端點，這是第二層） | `site-check.sh`；`site-check.test.sh`；`site.test.sh` 實際打 |
