# B 線：GM 後台上預備與正式環境（正式站只有示範身分、預備站接正式帳號與遊戲）

擁有者 2026-12-10：「全部服務都要有喔 後台 營運那些」「展示用的 所以可以給對方進去」。GM 後台的部署路徑（單元範本、`/gm/` 路由、大廳格子）在 [PS1–PS7](b-platform-services.md) 已經做好，缺的是伺服器。
伺服器由 GM 線做（`platform/gm/cmd/server`：當時是給訪客看的唯讀示範頁；2026-12-16 起兩個環境都是 GM 服務，正式站只有示範身分，見 [g-gm-demo-entry](g-gm-demo-entry.md)；讀 `MR_ADDR`、根路徑 `/readyz`、`/healthz`、補回 edge 剝掉的 `/gm` 前綴，和營運後台同一個形狀）；這一項把 GM 的宣告改成有伺服器，再放進正式環境（裁決 [D-2026-12-11-B-01](../decisions/2026-12-11-B-01.md)）。
GD5–GD9 是 GM 線接著做的預備站（協調線 2026-12-14、12-15 分派，擁有者：預備站上 GM 後台要能真的登入、查玩家、調整積分）：伺服器依單元的 `MR_STAGE` 選跑法，預備站是 GM 服務、掛部署注入的正式帳號，經 svclink 呼叫百家樂的 GM 監聽；誰在哪個環境拿哪些秘密與變數做成通用的查表。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| GD1 | `deploy/services.json` 的 `gm` 宣告 `caps: ["server"]`、`envs: ["next", "prod"]`：映像收 `/app/gm/server`，預備環境照真正的宣告放 GM 後台與營運後台 | `deploy/bundle/check.test.sh`（預備環境照宣告放兩個後台）；`deploy/ci/services.sh next platform`、`dirs server` |
| GD2 | 預備環境的部署包有 GM 自己的單元（只帶伺服器讀的變數、關機總期限 15 秒、秘密只掛 GD6 的表給它的、只掛 edge），大廳的「開啟」連到 `/gm/` | `check.test.sh`（GM 的部署包、GM 單元的變數） |
| GD3 | 部署後 L6 走大廳點 GM 那一格：`/gm/` 與 `/gm/healthz` 都 200 | `deploy/smoke/l6.sh`（大廳每一格後台的「開啟」）；`image.yml` 的 `l6-next` |
| GD4 | 正式環境放 GM（`envs` 有 `prod`）：正式包有 GM 自己的單元、`check.sh` 放行，不拿秘密與 GM 的權杖、變數，帶 edge 的固定位址，正式大廳的「開啟」連到 `/gm/`；伺服器只收讀取（GR5）；宣告沒列 `prod` 時 `build.sh`、`check.sh` 照舊擋 | `check.test.sh`（正式環境放 GM、只放預備的宣告）；GM 線的 `TestOnlyGetAndHead` |
| GD5 | GM 的單元帶 `MR_STAGE`，等於這個專案的環境（和營運後台同一個變數）：預備包是 `next`（GM 服務），正式包是 `prod`（只有示範身分）；範本寫成 `__STAGE__`、由專案推出環境代入，範本寫錯或漏寫 `lint.sh` 擋 | `check.test.sh`（預備與正式包的 GM 環境、正式包的 GM 跑預備的寫入模式）；`lint.test.sh`（GM 少了環境、GM 的環境寫死） |
| GD6 | 依環境的設定是兩張通用的表（秘密 `deploy/bundle/secrets.tsv`、變數 `deploy/bundle/vars.tsv`，遊戲與平台服務都能列）：預備包的 GM 掛正式帳號的設定檔（`type=mount`）並帶它的路徑 `MR_GM_ACCOUNTS`，正式包的 GM 什麼都不加；搶記憶體、老虎機與營運後台的單元和沒有這兩張表時一個位元組都不差。表寫錯 `build.sh` 不產生；`check.sh` 比的是用這兩張表重新產生的結果（表上給的行少了、重複或混進別的環境的，整包就不同），範本不收 `_PORT` 變數、掛成檔案的秘密與表上沒有的秘密（`lint.sh`） | `check.test.sh`（GM 單元的秘密、表上列的遊戲、空表產生的單元和真表一樣、秘密表與變數表擋下的各種寫錯、依環境的設定那幾個案例） |
| GD7 | 專案不是預備也不是正式時 `check.sh` 擋下：不知道環境，依環境的檢查（平台服務、部署版本的格式、`MR_STAGE`、依環境的設定）無從核對，不能當成空字串略過（B 顆快審） | `check.test.sh`（不認得的專案） |
| GD8 | 預備包接上 GM 到百家樂的連線（ADR-0006）：GM 掛 `svc_gm`、帶專案名、edge 網段與 `MR_GM_BACCARAT_PORT`；百家樂掛 `svc_baccarat`、帶 `MR_STAGE=next`、同一個埠的 `MR_GM_PORT`、專案名、edge 網段與 `MR_SLOT=%i`。正式包的 GM 沒有任何內部連線憑據、埠、edge 網段與位子，遊戲沒有 GM 監聽的埠與 `MR_STAGE`（ADR-0006 決策 5 的機器檢查）：表收正式環境的列只照允許清單（統計連線與演練憑證，不看名稱規則），GM 的每一列都擋，正式包和用表重新產生的不同就不上傳（`check.sh`）。兩邊的埠不成對、有埠沒憑據、掛別人的憑據，表都不收 | `check.test.sh`（預備包的 GM 與百家樂那幾行、正式包的 GM 沒有連線設定、秘密表與變數表擋下的內部連線寫錯、GM 與百家樂連線的案例、正式包的 GM 與百家樂案例、允許清單以外的正式環境的列逐一加進表都擋下） |
| GD9 | 預備包接上 GM 到老虎機的連線（協調線 2026-12-16 分派；GM 那邊的遊戲清單見 [g-gm-slots-link.md](g-gm-slots-link.md)）：GM 多帶 `MR_GM_SLOTS_PORT`；老虎機掛 `svc_slots`、帶同一個埠的 `MR_GM_PORT`、專案名、edge 網段與 `MR_SLOT=%i`（`MR_STAGE=next` 原本就有）。老虎機三款共用一個監聽，款式在路徑裡。調整的上限照 ADR-0006 決策 6 用遊戲伺服器的預設，部署不放大。正式包照 GD8 什麼都沒有。兩邊的埠不成對、有埠沒憑據，表都不收；新的秘密 `svc_slots` 要等擁有者重跑整組內部連線憑據、放進 Parameter Store 再合併 | `check.test.sh`（預備包的 GM 與老虎機那幾行、遊戲單元不改上限、老虎機少了憑據卻開 GM 監聽、GM 連老虎機的埠不成對或沒連、老虎機少了 GM 監聽或憑據、GM 連老虎機的埠換了）；合併前 Parameter Store 已有 `svc_slots`，而且內部連線憑據四份是同一次產生的（同一把 CA） |
