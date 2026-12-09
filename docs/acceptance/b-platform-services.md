# B 線：平台服務的部署路徑與 GM 後台的私有網路

來源：協調線 2026-12-09 給 B 線的兩則工作說明。第一則要 GM 服務呼叫百家樂管理用的兩個內部端點（`POST /internal/gm/v1/adjust`、`GET /internal/gm/v1/balance`，Bearer 權杖 `MR_GM_TOKEN`，只在預備環境給）。
第二則給 GM 的規格，並要求兩件事：一是非遊戲服務的部署路徑要宣告式（服務清單裡標 `kind: platform`），不在各腳本各寫特例；二是 GM 要有固定指向就緒位子的百家樂名稱，百家樂的這兩個端點公網與 edge 網路都打不到。
兩則都要求資安審查必派。PS10–PS13 來自第一輪資安審查（2026-12-10）與協調線核准的修法：名稱不能單獨信，認人看固定網段。做法與限制見 `deploy/README.md`「平台服務」。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| PS1 | 平台服務宣告在 `deploy/services.json`（`id`、`kind: platform`、`caps`、`envs`、`calls`）；能力和目錄樹兩個方向一致，和遊戲不同名，一款遊戲只給一個平台服務呼叫；寫錯的每一種都擋下並說出哪一筆 | `deploy/ci/ci.test.sh`（服務清單） |
| PS2 | 映像、部署包、L6 問同一支 `deploy/ci/services.sh`：映像收宣告了 `server` 的遊戲與平台服務（`/app/<id>/`），部署包收這個環境的遊戲與 `envs` 列了這個環境的平台服務，L6 只打遊戲；新的平台服務不用改 Dockerfile、workflow 或部署包腳本 | `ci.test.sh`；`deploy/bundle/check.test.sh`；`make -C deploy print` |
| PS3 | 正式環境的部署包不收 GM 後台，也就沒有 `MR_GM_TOKEN`、私有網路與 drop-in；沒放 GM 的預備環境部署包也沒有 | `check.test.sh`（`build.sh arcade … gm` 擋下、正式環境三款的部署包沒有權杖、宣告只放正式環境時 `check.sh` 自己擋下） |
| PS4 | GM 與百家樂之間有一條只給它們的私有網路（`Internal=true`）：加入的單元恰好是拿權杖的單元 | `check.sh`；`check.test.sh` 三個案例（權杖給了網路外的單元、網路上的單元沒權杖、沒權杖的單元加入網路） |
| PS5 | 百家樂的內部端點只綁自己位子在私有網路上的名稱（`<專案>-baccarat-gm-%i:9091`），不綁 `0.0.0.0`、兩個位子共用的名稱或 edge 上的名稱；管理埠只綁 `127.0.0.1`；只在 edge 網路上的容器連不到也解析不到 | `check.sh`；`check.test.sh` 四個案例；本機 podman 隔離實測（PR 說明） |
| PS6 | GM 用兩個位子共用的名稱（`http://<專案>-baccarat-gm:9091`）找百家樂：平常只有一個位子；換版時舊位子關掉內部端點後，請求改到新位子 | 本機 podman 實測（PR 說明）；百家樂收到 SIGTERM 就關掉內部端點的要求寫在 `deploy/README.md`「平台服務」 |
| PS7 | 產生的單元經 quadlet 轉換後，百家樂同時掛 edge 與私有網路、兩條網路各有自己的別名，兩邊都拿到權杖；百家樂與別款的單元檔本身不因 GM 改變 | 本機 podman 6.2 的 quadlet 試轉（PR 說明）；`check.test.sh`（放了 GM 前後的單元檔逐檔比對） |
| PS8 | `/gm/` 照遊戲轉送（剝前綴、覆寫 `X-Real-IP`、擋管理路徑），大廳的 GM 後台那一格是「開啟」連到 `/gm/`；沒放 GM 時大廳不列它、`/gm/` 是 404 | `site.test.sh`（另起一份放了 GM 的站台設定）；`web-lobby/render.test.sh`；`check.test.sh` |
| PS9 | 擁有者要建的參數寫成一步一個動作的清單，只寫名稱不寫值 | PR 說明 |
| PS10 | 私有網路是固定網段（`deploy/services.json` 的 `peer_subnets`，`10.250.0.0/16` 裡的 `/24`，各環境不重複），GM 與百家樂都拿 `MR_GM_PEER_NET=<網段>`；GM 的網址整串是 `http://<私有網路上共用的名稱>:<埠>`；私有網路上的別名不出現在別的網路上（不分大小寫、不計尾端的點、`%i` 展開再比）；這個環境不在服務的 `envs` 時 `check.sh` 照宣告自己擋 | `ci.test.sh`（宣告寫錯九種）；`check.test.sh`（網段、網段變數、網址、別名、環境共十三案）；本機 podman 實測：同網段的第二條網路建不起來（PR 說明） |
| PS11 | 百家樂沒放時 GM 照放，但沒有私有網路、網址與權杖；沒有私有網路的部署包（正式環境、百家樂沒放），`check.sh` 照 `deploy/services.json` 的服務清單擋任何單元帶平台服務的權杖、網址、網段與內部端點；私有網路上只有呼叫方自己也擋 | `check.test.sh`（gmsolo 的檔案清單與內容；放行的五案） |
| PS12 | 部署包的單元只有 `.container`、`.network`、`.volume`，每一段只收白名單裡的鍵（`PodmanArgs=`、`GlobalArgs=`、`ExecStartPre=`、`AddHost=` 這類都不收）；`Network=` 不用 `host`／`container:`／`ns:`／部署包以外的網路；`Volume=` 只掛部署包裡的具名卷；`NetworkName=`、`VolumeName=` 等於檔名；`Environment=` 一行一個不加引號；鍵名前後的空白照 systemd 去掉再比對 | `check.test.sh`（二十二案） |
| PS13 | edge 在根目錄與每款前綴底下擋 `/internal`（遊戲給平台服務的端點只開在私有網路的埠上，這是第二層） | `check.sh`；`check.test.sh`；`site.test.sh` 實際打 |
