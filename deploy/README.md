# 部署（B 線）

全部遊戲共用一份容器映像，每款一個伺服器執行檔，前端由該款伺服器提供。流程定義見 `docs/handoff/05`「B 部署」：
`main` 每次更新部署到預備環境（專案 `arcade-next`），正式環境（專案 `arcade`）只在上架時部署。

## 本機一行啟動（驗收 E6）

需要 podman（或 Docker）、make、openssl。從 repo 根目錄：

```bash
make -C deploy up
```

建映像並在前景跑搶記憶體，開 <http://127.0.0.1:8080>，Ctrl-C 結束。用記憶體儲存（不需要資料庫），JWT 密鑰每次隨機產生，不開測試模式。
沒有 podman 時加 `PODMAN=docker`。要讓同一個區網的手機連進來，加 `BIND=0.0.0.0` 後用電腦的區網位址開。
不建映像、直接跑倉庫上已發佈的那一份，見下方「本機跑已發佈的映像」。
換一款跑用 `UP_GAME=<id>`（要是宣告了 `server` 的遊戲）；`make -C deploy print` 印出會收哪些遊戲、本機各用哪個埠。

不用 make 的等價指令（收哪些遊戲要自己給，值就是 `make -s print-games CAPS=server` 與 `CAPS="server web"` 的輸出）：

```bash
podman build --build-arg SERVER_GAMES=memory-rush --build-arg WEB_GAMES=memory-rush -t realtime-arcade . && podman run --rm -p 127.0.0.1:8080:8080 -e MR_JWT_SECRET="$(openssl rand -hex 32)" realtime-arcade
```

## 映像

`Dockerfile`（repo 根目錄）是多階段建置：前端與 Go 都在建置機的架構上跑，Go 交叉編譯，最後一層只複製檔案，
所以建 `linux/arm64` 不需要模擬器。執行層是 distroless static，以 65532 執行（非 root），沒有 shell。

收哪些遊戲讀能力宣告（`games/<id>/game.mk` 的 `CAPS_<id>`），不走訪目錄猜：`make -s print-games CAPS=…` 印出同時宣告了每一項能力的遊戲，
`deploy/Makefile` 與 `image.yml` 把結果當建置參數傳進 Dockerfile，L6 也讀同一個目標。新遊戲在 `game.mk` 宣告 `server`，不用改 Dockerfile。

| 路徑 | 收哪些遊戲 | 內容 |
|---|---|---|
| `/app/<id>/server` | 宣告了 `server`（建置參數 `SERVER_GAMES`） | 該款伺服器（`games/<id>/cmd/server`） |
| `/app/<id>/web/` | 同時宣告 `server` 與 `web`（`WEB_GAMES`） | 該款前端（`MR_WEB_DIR`）；前端由該款伺服器提供，沒有伺服器的前端進映像也沒有人送 |
| `/app/<id>/migrations/` | 有伺服器、且有 `games/<id>/db/migrations` | goose 遷移檔；遷移檔是資料不是能力，有就帶 |
| `/app/bin/healthcheck` | 容器健康檢查：`GET /readyz`，200 才算健康（`deploy/cmd/healthcheck`） |
| `/app/bin/goose` | 資料庫遷移，只留 postgres 驅動 |

`server` 的意思是「有可部署的伺服器」，不是「要上架」：進映像、跑 L6 的遊戲不會因此出現在玩家面前，上不上架看上架清單 `release/manifest.json`（還沒建立）。
bot 不進映像：L6 在跑冒煙的機器上從原始碼建。

預設環境變數：`MR_ADDR=0.0.0.0:8080`、`MR_ADMIN_ADDR=127.0.0.1:9090`（`/metrics`、`/debug/pprof` 只在容器內）、`MR_WEB_DIR=/app/memory-rush/web`。
必須自己給 `MR_JWT_SECRET`（至少 32 位元組）；`MR_DATABASE_URL` 空的時候用記憶體儲存。

## L6 部署後冒煙

```bash
make verify-l6 URLS="<遊戲>=<網址> …"                  # 從 repo 根目錄；底下是 deploy/smoke/l6.sh，產物目錄是 L6_OUT（預設 deploy/smoke/out）
make verify-l6 URLS="memory-rush=https://<網域>/memory-rush/"   # 部署後的網址寫法（見「多款遊戲的網址怎麼分」）
make -C deploy smoke-local                            # 建映像、每款各起一個容器（arcade-local-<id>，埠從 8080 往上排）、跑 L6、停容器
deploy/smoke/l6.test.sh                               # 腳本本身的測試（替身，不連網、不起伺服器）
```

每款遊戲是自己的伺服器、有自己的網址，清單由呼叫端明確給，不拿一個網址套到別款。
網址可以帶路徑前綴，結尾斜線可有可無：腳本先去掉結尾斜線，各項檢查接在後面（`https://<網域>/memory-rush/healthz`）、bot 的 `--base` 用去掉斜線的網址，
Playwright 開頁時補回斜線，不靠站台的 308。本機的 `smoke-local` 直接打容器、沒有 Caddy，網址是 `http://127.0.0.1:<埠>`。
清單要剛好涵蓋宣告了 `server` 的遊戲（腳本自己跑 `make -s print-games CAPS=server` 對照）：
一個網址都沒給、項目格式不對、給了沒宣告 `server` 的遊戲、同一款給兩次、或宣告了 `server` 的遊戲沒給網址，都記未通過。
讀不到能力宣告（make 失敗或清單是空的）也記未通過，不當成「沒有遊戲要測」。
逐項記結果，一項紅不遮住其他項；結果表寫到產物目錄的 `l6-report.md`：

| 項目 | 內容 |
|---|---|
| 健康 | `/healthz`、`/readyz` 回 200 |
| 不對外的路徑 | `/metrics`、`/debug/pprof/`、`/debug/hash` 回 404（驗收 E3，解讀成 `/debug/*`；不帶斜線的 `/debug` 目前照前端路由回首頁，伺服器那邊由 #44 追蹤） |
| bot 一局 | `games/<id>/cmd/bot` 先建成執行檔，再 `play --base <網址> --count 3`；限時 `L6_BOT_TIMEOUT` 秒（預設 300） |
| Playwright 手機一局 | 手機橫向尺寸的單頁照真人操作，最後按「我要驗牌」要全部吻合；錄整局影片與四張截圖 |
| 正式版前端 | 首頁就緒後頁面上沒有測試鉤子（`window.__MR_TEST__`） |
| 純積分聲明 | 頁面上要有 `data-testid="points-only-notice"`；該款在 `scripts/conformance-pending.tsv` 還有 `points-only-notice` 時記「待補」 |

bot 與 Playwright 同時起跑、各自配對打完一局，不保證進同一個房間（交接 05 的 B 段只要求每款各一局）。

新遊戲在 `game.mk` 宣告 `server` 之後，L6 就會要它的網址；同時要補齊：`deploy/smoke/games/<id>.mjs`（沒有就算失敗；首頁就緒後要印出 `testhook absent`）、
吃同樣參數的 bot 指令、伺服器聽映像預設的 8080，部署端再在呼叫端的清單加一項 `<id>=<網址>`。

### 多款遊戲的網址怎麼分

已定（擁有者 2026-12-08）：每款掛在 `/<遊戲>/` 底下，之後加大廳時各款的網址不用改。目前只有搶記憶體：`https://<網域>/memory-rush/`。站台設定 `<專案>-site.caddy` 的實際分法：

- `handle_path /memory-rush/*` 剝掉前綴再轉給伺服器，伺服器照舊只看到 `/v1/…`、`/healthz`、`/readyz` 與前端檔案。
- `/memory-rush`（少了結尾斜線）308 轉到 `/memory-rush/`：頁面網址要以 `/` 結尾，前端才會以它為服務根解析 `v1/…`（`games/memory-rush/docs/spec/protocol.md` §4「網址的基準」）。這個網址之後不變，所以用永久轉址；查詢字串照樣帶過去（`/memory-rush?room=1` 轉到 `/memory-rush/?room=1`）。
- 網站根目錄 `/` 302 轉到 `/memory-rush/`：用暫時性的轉址，因為大廳之後要接手根目錄，301、308 會被瀏覽器永久記住。根目錄其餘路徑一律 404，不落到任何一款。
- `/metrics`、`/debug` 在根目錄與每款的前綴底下都擋：同一條正則同時涵蓋 `/metrics` 與 `/memory-rush/metrics`，在剝掉前綴之前比對。用不分大小寫的正則（`path_regexp`）而不是字面路徑：
  名稱後面接任何非名稱字元都算（`/metrics/x`、`/metrics;x`、`/metrics.`、`/metrics%20`、`/metrics%00`），前綴後多的斜線、`./`、`../`、編碼過的字母也擋；`/debugger.js` 這種只是開頭像的名稱不擋。
  代價：服務根底下以 `debug.`、`metrics.` 開頭的檔名（例如 `/memory-rush/metrics.js`、`/memory-rush/debug.html`）也會 404；`assets/` 底下的不受影響（`/memory-rush/assets/metrics.js` 照常轉）。前端打包出來只有 `index.html` 與 `assets/`，目前沒有檔被擋到；要在服務根放這種檔名時改放進 `assets/`。
  伺服器的公開埠本來就不掛這兩個路徑，這層是縱深防禦。
- 兩個位子在換版時的分工：WebSocket 那段健康看 `/healthz`，排空中的舊位子（`/readyz` 已回 503）仍收得到帶它 cookie 的重連，進行中的局打得完；其餘請求那段看 `/readyz`，新配對與登入只進就緒的位子。兩段都覆寫 `X-Real-IP`。
- Host 原樣轉給伺服器：reverse_proxy 預設就不改，伺服器的 WebSocket 同源檢查靠它；不加改寫 Host 的 `header_up`。
- 位子的 cookie 每款一個名稱（`memory_rush_slot`），多款同網域時不會互相蓋掉。
- 用戶端（前端、Go 與 Python bot）的請求與配對回的 `v1/ws` 都是相對參照，對服務根解析（protocol.md §4）。

`check.sh` 釘住字面（保留查詢字串的 308、`handle_path`、兩段的健康檢查路徑、每個 `reverse_proxy` 含一行寫法都帶 `header_up X-Real-IP {client_ip}`、根目錄是暫時性轉址、不改寫 Host；`@internal` 的正則拿一組該擋與不該擋的路徑實際比對），
`site.test.sh` 實際跑 Caddy 驗行為（含一個 `/readyz` 回 503 的排空位子，以及 edge-caddy 全域 `trusted_proxies` 的三種設法）。
第二款宣告 `server` 時：站台設定加它的 308 與 `handle_path` 區塊、`@internal` 的正則加它的前綴（`check.sh` 會照對外範本單元要這些）、兩個 workflow 的 L6 清單（`image.yml` 的 `l6-next`、`release.yml` 的 `l6-prod`）加它的網址、`site.test.sh` 加它的案例。

沒選的做法：每款一個子網域，每款要多一筆 DNS 與憑證。

## 部署包（deploy/bundle）

```bash
deploy/bundle/build.sh <專案> <映像:不可覆寫的標籤> <網域> <新的輸出目錄>   # 產生、檢查、打包成 bundle.tar.gz
deploy/bundle/check.sh <部署包目錄> <專案>                                 # 只檢查
deploy/bundle/check.test.sh                                                 # 檢查腳本的回歸測試
DOCKER=podman deploy/bundle/site.test.sh                                    # 站台設定的行為：釘版 Caddy 實際載入，接假的上游逐條打路徑
```

`templates/` 的檔名與內容把 `__PROJECT__`、`__IMAGE__`、`__DOMAIN__` 換成實際值（檔名一律以專案名稱開頭）：

| 檔 | 內容 |
|---|---|
| `<專案>-memory-rush@.container` | 對外服務的範本單元，實例 `a`、`b` 是兩個位子；掛 `edge.network` 與專案網路，`NetworkAlias=<專案>-memory-rush-%i`；健康檢查 `/readyz`、`Notify=healthy`；停止等待 150 秒（大於關機總期限 120 秒）；256 MB、1 顆 CPU |
| `<專案>-migrate.container` | goose 遷移（oneshot），伺服器位子啟動前跑；映像與伺服器同標籤 |
| `<專案>-db.container`、`<專案>-db.volume` | PostgreSQL 18.7，只在專案網路；384 MB、1 顆 CPU |
| `<專案>.network` | 專案的內部網路（`Internal=true`） |
| `<專案>-site.caddy` | edge-caddy 的站台設定：搶記憶體在 `/memory-rush/` 底下、剝掉前綴再轉，根目錄暫時轉址、其餘 404（見「多款遊戲的網址怎麼分」）；根目錄與前綴底下都擋 `/metrics`、`/debug`；兩段都覆寫 `X-Real-IP`、Host 原樣；WebSocket 跟著 cookie 回原本的位子、健康看 `/healthz`（排空中的舊位子仍收得到重連）；其餘只送 `/readyz` 就緒的位子。字面由 `check.sh` 檢查，行為由 `site.test.sh` 驗 |
| `<專案>-backup.sh` | `pg_dump` 自訂格式，寫到標準輸出或指定檔 |

`check.sh` 逐條檢查上面的約定（資源上限、不寫 `PublishPort`、映像帶標籤不用 latest、對外服務是範本單元且有健康檢查與 `Notify=healthy`、停止等待夠長、本專案映像的健康檢查用 JSON 陣列、站台設定每個 `reverse_proxy`（含一行寫法）都帶 `header_up X-Real-IP {client_ip}`、不改寫 Host、每款的 308 與 `handle_path`、WebSocket 那段健康看 `/healthz` 其餘看 `/readyz`、根目錄暫時轉址、根目錄與每款前綴底下都擋管理路徑、對外服務的 `MR_TRUSTED_PROXIES` 只寫 edge-caddy 的固定位址（寫名稱會被同網路的別的專案用別名冒用）、上游名稱對得上單元別名、有備份腳本），`build.sh` 不合就不打包。

主機上要有的 podman secret（正式值放在 SSM 的 `/<專案>/` 底下，由平台建成 secret）：

| secret | 內容 |
|---|---|
| `<專案>-jwt-secret` | 至少 32 位元組的亂數 |
| `<專案>-db-password` | 資料庫密碼 |
| `<專案>-database-url` | `postgres://arcade:<密碼>@<專案>-db:5432/arcade?sslmode=disable`（密碼同上） |

### 待對照平台說明的假設

這些照交接 02 的「平台約定」與 Quadlet 的慣例寫，平台說明（aws-iac-platform）的細節還沒逐條對過：

1. 部署包是壓縮檔根目錄直接放單元與站台設定；部署文件（「部署文件」一節）把 `*.container`、`*.network`、`*.volume` 放進 Quadlet 目錄、`*-site.caddy` 交給 edge-caddy。
2. 換版由平台啟動閒置的位子、等它健康（`Notify=healthy`）再停舊位子；站台設定同時列出兩個位子，沒在跑的位子由健康檢查排除。
3. secret 的名稱是 `<專案>-<SSM 參數名>`；edge-caddy 在 `edge.network` 上的名稱是 `edge-caddy`、位址固定是 `172.30.0.2`（平台的 edge 單元寫死這個位址，動態分配只用 `.128/25`；伺服器只信任這一個位址送來的 `X-Real-IP`）。
4. 主機的 podman 支援 `NetworkAlias=`、`StopTimeout=`、`HealthCmd=` 的 JSON 陣列寫法。
5. edge-caddy 的全域設定不設 `trusted_proxies`：這時站台設定的 `header_up X-Real-IP {client_ip}` 等於 TCP 對端，用戶端帶的 `X-Forwarded-For` 不影響。
   edge-caddy 前面還有代理、必須設時，要同時設 `trusted_proxies_strict`，或確認前面的代理覆寫而不是附加 `X-Forwarded-For`。
   只設 `trusted_proxies`、不開 strict 時，即使只信任前一跳，`{client_ip}` 也取 `X-Forwarded-For` 最左的值，那是用戶端自己填得進去的；伺服器又信任 edge-caddy 給的值，來源位址就能偽造（驗收 E4）。
   `site.test.sh` 實跑三種設法：不設、只信任前一跳（伺服器收到偽造值，負面對照）、再加 strict（收到前面代理附加的真實位址）。
6. 用同一個映像摘要再執行一次部署文件（重跑時）不會出錯：平台照常換版或判定沒有變動。

## 推映像與部署（預備：image.yml；正式：release.yml）

預備環境 `arcade-next`：`main` 每次更新（只看會影響映像或部署包的路徑）依序跑四個 job，前一個成功才跑下一個。

| job | 拿 id-token | 做什麼 |
|---|---|---|
| `build-next` | 否 | arm64 機器上原生建 `linux/arm64` 映像（`make -C deploy image`），`deploy/ci/check-image.sh` 查非 root、平台、revision 標籤，存成產物 |
| `push-next` | 是（推映像角色） | 印 OIDC 權杖的 `sub`、`ref`、`job_workflow_ref`（`deploy/ci/oidc-claims.sh`）；登入倉庫；`deploy/ci/push-image.sh` 推 `sha-<7>`，輸出標籤與摘要 |
| `deploy-next` | 是（部署角色） | 用「倉庫:標籤@摘要」產生部署包（產生時跑 `check.sh`），上傳到 `<儲存桶>/arcade-next/bundle.tar.gz`，執行 `TenantDeploy-arcade-next` 等結果（最多 15 分鐘），再查其他租戶健康與主機可用記憶體（安全線暫定 300 MB，驗收 E7） |
| `l6-next` | 否 | `make verify-l6 URLS="memory-rush=https://arcade-next.miskawu.com/memory-rush/"`（驗收 E3） |

正式環境 `arcade`：`release/manifest.json` 的變更合併進 `main` 後由 `release.yml` 跑 `check`、`build-prod`（同 `build-next`，等核准時先建好，產物留 30 天）、
`deploy-prod`（掛 `prod` 環境，擁有者核准後才開始；推映像角色推 `sha-<7>` 與 `vX.Y.Z`，換部署角色後產生部署包、上傳、`TenantDeploy-arcade`、E7）、`l6-prod`；
`deploy-prod` 成功後 `tag` 打 `vX.Y.Z`（L6 紅了不撤回：tag 記的是「這一版部署上去了」）。

拿 id-token 的 job 只做要角色的事：跑第三方套件的建置（pnpm、Go 模組）與 Playwright 都在不拿權杖的 job。
角色的信任條件（交接 02）綁 workflow 檔名與 `refs/heads/main`：預備的 `sub` 是 `ref:refs/heads/main`（job 不掛環境），正式的 `sub` 是 `environment:prod` 再加 `ref` 條件。
兩個檔的觸發都不得加 `workflow_call`、`pull_request_target`、`workflow_run`，`release.yml` 也不得加 `workflow_dispatch`。

### 部署文件

依據是 aws-infra PR 1（照 #41 資安 S1 改；還沒合併，擁有者挑離峰時段套用）：

- 每個專案一份 SSM 文件 `TenantDeploy-<專案>`，專案名稱寫死在文件裡：預備是 `TenantDeploy-arcade-next`，正式是 `TenantDeploy-arcade`。
  部署角色只能執行自己專案那一份，拿不到別的專案名稱去部署；`deploy/ci/tenant-deploy.sh` 照專案組出文件名，不帶 `--parameters`。
- 文件在部署後印出主機 `/proc/meminfo` 的 `MemAvailable:` 那一行，部署後檢查從這裡讀（部署角色沒有別的管道讀主機記憶體）；
  沒有這一行時部署後檢查判未通過（驗收 E7）。部署失敗時文件照樣回報失敗，`tenant-deploy.sh` 以結束狀態判斷。

### 重跑

在 GitHub 上對同一個 run 按 Re-run（全部或只重跑失敗的 job）；正式環境重跑要再核准一次。倉庫的標籤不可覆寫，`push-image.sh` 這樣處理：

- 倉庫已有 `sha-<7>`：拉下來確認 revision 標籤等於這次的 commit，是就沿用它的摘要、不重推；不是（短 SHA 撞號）就失敗，請人工處理。
- `vX.Y.Z` 已存在：摘要要和 `sha-<7>` 相同，否則失敗；不存在就補推。
- 查不出標籤在不在（權限、網路）：失敗，不當成「沒有」去推。

部署包每次重新產生、重新上傳。部署文件拿同一個摘要再跑一次會怎樣（重啟或不動）由平台決定，見「待對照平台說明的假設」第 6 點。

### 要先有的 repo 變數

值不寫進檔案；job 開頭把它們遮蔽，不出現在公開的執行紀錄。值從 aws-infra 套用後的 output 抄（右欄是 output 名稱）。

| 變數 | 內容 | aws-infra 的 output |
|---|---|---|
| `AWS_REGION` | 區域 | `region` |
| `ARCADE_NEXT_PUSH_ROLE` | 預備環境推映像角色的 ARN；沒設時 `main` 上的四個 job 都略過 | `ecr_push_role_arns["arcade-next"]` |
| `ARCADE_NEXT_DEPLOY_ROLE` | 預備環境部署角色的 ARN；沒設時部署與 L6 略過 | `deploy_role_arns["arcade-next"]` |
| `ARCADE_NEXT_REPOSITORY` | 預備環境的倉庫，`<登錄位址>/<名稱>`、不帶標籤；只填名稱時 `push-image.sh` 推之前就擋下 | `ecr_repositories["arcade-next"]` |
| `ARCADE_PUSH_ROLE`、`ARCADE_DEPLOY_ROLE`、`ARCADE_REPOSITORY` | 正式環境的同三項；沒設時 `deploy-prod` 在換身分那步失敗，不打 tag | 同上三個 output 的 `["arcade"]` |
| `DEPLOY_BUCKET` | 部署包儲存桶 | `deploy_bucket` |
| `DEPLOY_HOST_ID` | 共用主機的執行個體 ID | `host_instance_id` |
| `TENANT_HEALTH_URLS` | 其他租戶的網址，以空白分隔（部署後逐一 GET，2xx、3xx 算健康） | 不是 output，擁有者自己填 |

### 換身分（D-2026-12-08-B-01）

用 AWS 官方的 `aws-actions/configure-aws-credentials`（v6.3.2）與 `aws-actions/amazon-ecr-login`（v2.2.0），完整 SHA 與輸入名稱已用該 commit 的 `action.yml` 核對（`docs/references.md` §4）。
一律 `mask-aws-account-id: true`；同一個 job 換第二個角色（`deploy-prod` 從推映像換到部署）時加 `unset-current-credentials: true`。

### 本機跑已發佈的映像（驗收 E6）

```bash
aws ecr get-login-password --region <區域> | podman login --username AWS --password-stdin <登錄位址>
make -C deploy run IMAGE=<登錄位址>/<倉庫>:sha-<7>
```

要有能拉這個倉庫的 AWS 身分（擁有者操作）。發佈的映像只有 `linux/arm64`（共用主機是 arm64），Apple Silicon 的 Mac 可以直接跑。

## 已知限制

- 本機一行啟動用記憶體儲存：重啟後排行榜與重播都會清空。要接資料庫用部署包。
- 換版期間，排空中的舊位子上的玩家若重新整理頁面（不是單純斷線重連），頁面請求會把 cookie 改指到新位子，
  之後的重連就回不到舊位子上的房間。單純斷線重連沿用原本的 cookie，回得去。
- Quadlet 單元與站台設定沒在真的 systemd、podman 與 edge-caddy 上跑過：站台設定由 image.yml 用釘版的 Caddy 映像驗語法與行為（`site.test.sh`），但不是平台上那台 edge-caddy 的版本與全域設定；
  單元要等平台的主機演練（aws-infra 的 `tests/host-sim/run.sh`）或第一次部署預備環境。
- 推映像與部署的 job 只能在 `main` 上驗（角色只信任 `main`）：PR 上只跑得到替身測試（`deploy/ci/ci.test.sh`），第一次真正執行是合併之後。
- 伺服器的版本字串來自 Go 的 VCS 資訊，映像建置時沒有 `.git`，所以 `Welcome.server_build` 是 `dev`；版本看映像的
  `org.opencontainers.image.revision` 標籤。要讓遊戲內也看得到，需要伺服器改讀建置參數（屬 FA 線）。
