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

不用 make 的等價指令：

```bash
podman build -t realtime-arcade . && podman run --rm -p 127.0.0.1:8080:8080 -e MR_JWT_SECRET="$(openssl rand -hex 32)" realtime-arcade
```

## 映像

`Dockerfile`（repo 根目錄）是多階段建置：前端與 Go 都在建置機的架構上跑，Go 交叉編譯，最後一層只複製檔案，
所以建 `linux/arm64` 不需要模擬器。執行層是 distroless static，以 65532 執行（非 root），沒有 shell。

| 路徑 | 內容 |
|---|---|
| `/app/<id>/server` | 每款遊戲的伺服器（`games/<id>/cmd/server`；新遊戲不用改 Dockerfile） |
| `/app/<id>/web/` | 該款前端（`MR_WEB_DIR`） |
| `/app/<id>/migrations/` | goose 遷移檔（有 `db/migrations` 的遊戲） |
| `/app/bin/healthcheck` | 容器健康檢查：`GET /readyz`，200 才算健康（`deploy/cmd/healthcheck`） |
| `/app/bin/goose` | 資料庫遷移，只留 postgres 驅動 |

預設環境變數：`MR_ADDR=0.0.0.0:8080`、`MR_ADMIN_ADDR=127.0.0.1:9090`（`/metrics`、`/debug/pprof` 只在容器內）、`MR_WEB_DIR=/app/memory-rush/web`。
必須自己給 `MR_JWT_SECRET`（至少 32 位元組）；`MR_DATABASE_URL` 空的時候用記憶體儲存。

## L6 部署後冒煙

```bash
deploy/smoke/l6.sh <網址> [產物目錄]   # 對任何跑起來的站
make -C deploy smoke-local                # 建映像、背景起容器、跑 L6、停容器
```

逐項記結果，一項紅不遮住其他項；結果表寫到產物目錄的 `l6-report.md`：

| 項目 | 內容 |
|---|---|
| 健康 | `/healthz`、`/readyz` 回 200 |
| 不對外的路徑 | `/metrics`、`/debug/pprof/`、`/debug/hash` 回 404（驗收 E3） |
| 每款一局 | 3 個 Go bot（`games/<id>/cmd/bot play --base <網址>`）與手機橫向尺寸的 Playwright 單頁同時配對、同一房打完；Playwright 照真人操作（正式版沒有測試鉤子），最後按「我要驗牌」要全部吻合；錄整局影片與四張截圖 |
| 純積分聲明 | 頁面上要有 `data-testid="points-only-notice"`；該款在 `scripts/conformance-pending.tsv` 還有 `points-only-notice` 時記「待補」 |

新遊戲要補 `deploy/smoke/games/<id>.mjs`（沒有就算失敗），bot 指令吃同樣的參數。

## 部署包（deploy/bundle）

```bash
deploy/bundle/build.sh <專案> <映像:不可覆寫的標籤> <網域> <新的輸出目錄>   # 產生、檢查、打包成 bundle.tar.gz
deploy/bundle/check.sh <部署包目錄> <專案>                                 # 只檢查
deploy/bundle/check.test.sh                                                 # 檢查腳本的回歸測試
```

`templates/` 的檔名與內容把 `__PROJECT__`、`__IMAGE__`、`__DOMAIN__` 換成實際值（檔名一律以專案名稱開頭）：

| 檔 | 內容 |
|---|---|
| `<專案>-memory-rush@.container` | 對外服務的範本單元，實例 `a`、`b` 是兩個位子；掛 `edge.network` 與專案網路，`NetworkAlias=<專案>-memory-rush-%i`；健康檢查 `/readyz`、`Notify=healthy`；停止等待 150 秒（大於關機總期限 120 秒）；256 MB、1 顆 CPU |
| `<專案>-migrate.container` | goose 遷移（oneshot），伺服器位子啟動前跑；映像與伺服器同標籤 |
| `<專案>-db.container`、`<專案>-db.volume` | PostgreSQL 18.7，只在專案網路；384 MB、1 顆 CPU |
| `<專案>.network` | 專案的內部網路（`Internal=true`） |
| `<專案>-site.caddy` | edge-caddy 的站台設定：擋 `/metrics`、`/debug`；`X-Real-IP` 一律覆寫；WebSocket 跟著 cookie 回原本的位子、健康看 `/healthz`（排空中的舊位子仍收得到重連）；其餘只送 `/readyz` 就緒的位子 |
| `<專案>-backup.sh` | `pg_dump` 自訂格式，寫到標準輸出或指定檔 |

`check.sh` 逐條檢查上面的約定（資源上限、不寫 `PublishPort`、映像帶標籤不用 latest、對外服務是範本單元且有健康檢查與 `Notify=healthy`、停止等待夠長、本專案映像的健康檢查用 JSON 陣列、站台設定帶 `X-Real-IP` 並擋管理路徑、上游名稱對得上單元別名、有備份腳本），`build.sh` 不合就不打包。

主機上要有的 podman secret（正式值放在 SSM 的 `/<專案>/` 底下，由平台建成 secret）：

| secret | 內容 |
|---|---|
| `<專案>-jwt-secret` | 至少 32 位元組的亂數 |
| `<專案>-db-password` | 資料庫密碼 |
| `<專案>-database-url` | `postgres://arcade:<密碼>@<專案>-db:5432/arcade?sslmode=disable`（密碼同上） |

### 待對照平台說明的假設

這些照交接 02 的「平台約定」與 Quadlet 的慣例寫，平台說明（aws-iac-platform）的細節還沒逐條對過：

1. 部署包是壓縮檔根目錄直接放單元與站台設定；`TenantDeploy` 把 `*.container`、`*.network`、`*.volume` 放進 Quadlet 目錄、`*-site.caddy` 交給 edge-caddy。
2. 換版由平台啟動閒置的位子、等它健康（`Notify=healthy`）再停舊位子；站台設定同時列出兩個位子，沒在跑的位子由健康檢查排除。
3. secret 的名稱是 `<專案>-<SSM 參數名>`；edge-caddy 在 `edge.network` 上的名稱是 `edge-caddy`。
4. 主機的 podman 支援 `NetworkAlias=`、`StopTimeout=`、`HealthCmd=` 的 JSON 陣列寫法。
5. `TenantDeploy` 的參數是 `project=<專案>`（`deploy/ci/tenant-deploy.sh`）。
6. `TenantDeploy` 的主機端輸出含 `/proc/meminfo` 格式的 `MemAvailable:` 一行。部署角色只能執行這份文件，沒有別的管道讀主機記憶體；
   沒有這一行時部署後檢查判未通過（驗收 E7）。平台沒有輸出的話，要請 aws-infra 在文件結尾加印。

## 推映像與部署預備環境（.github/workflows/image.yml）

`main` 每次更新（只看會影響映像或部署包的路徑；也可在 `main` 上手動觸發）：

1. `publish-next`：在 arm64 機器上原生建 `linux/arm64` 映像，檢查非 root 與架構，推到 arcade-next 的倉庫，標籤是 commit。
2. `deploy-next`：用「標籤＋摘要」產生部署包（產生時跑 `check.sh`），上傳到 `<儲存桶>/arcade-next/bundle.tar.gz`，
   執行 `TenantDeploy` 並等結果（`deploy/ci/tenant-deploy.sh`，最多 15 分鐘），
   接著檢查其他租戶健康與主機可用記憶體（`deploy/ci/after-deploy.sh`，安全線暫定 300 MB），最後對預備環境跑 L6。

兩個 job 都只在 `main` 上、而且設了角色變數才跑；`id-token: write` 只給這兩個 job。部署 job 不掛 environment：
OIDC 的 `sub` 會從 `ref:refs/heads/main` 變成 `environment:…`，對不上 aws-infra 的信任條件。

要先有的 repo 變數（值不寫進檔案；job 開頭把它們遮蔽，不出現在公開的執行紀錄）：

| 變數 | 內容 |
|---|---|
| `AWS_REGION` | 區域 |
| `ARCADE_NEXT_PUSH_ROLE` | 推映像角色（`github-ecr-push-arcade-next`）的 ARN；沒設時兩個 job 都略過 |
| `ARCADE_NEXT_DEPLOY_ROLE` | 部署角色（`github-deploy-arcade-next`）的 ARN |
| `ARCADE_NEXT_REGISTRY` | 倉庫網址（`<登錄位址>/arcade-next`） |
| `DEPLOY_BUCKET` | 部署包儲存桶 |
| `DEPLOY_HOST_ID` | 共用主機的執行個體 ID |
| `TENANT_HEALTH_URLS` | 其他租戶的網址，以空白分隔（部署後逐一 GET，2xx／3xx 算健康） |

### 換身分的步驟（D-2026-12-08-B-01）

用 AWS 官方的兩個 action，釘完整 SHA 並登記在 `docs/references.md` 之後，取代 workflow 裡標著「待補」的步驟；在那之前 job 走到那裡就失敗，不會無聲通過。
輸入名稱是憑記憶寫的，要用該 SHA 的 `action.yml` 核對：

```yaml
      # publish-next：取代「取得推映像的短效身分」與「登入倉庫」
      - uses: aws-actions/configure-aws-credentials@<完整 SHA> # v<版本>
        with:
          role-to-assume: ${{ vars.ARCADE_NEXT_PUSH_ROLE }}
          aws-region: ${{ vars.AWS_REGION }}
          mask-aws-account-id: true
      - uses: aws-actions/amazon-ecr-login@<完整 SHA> # v<版本>
        with:
          mask-password: true
      # deploy-next：取代「取得部署的短效身分」
      - uses: aws-actions/configure-aws-credentials@<完整 SHA> # v<版本>
        with:
          role-to-assume: ${{ vars.ARCADE_NEXT_DEPLOY_ROLE }}
          aws-region: ${{ vars.AWS_REGION }}
          mask-aws-account-id: true
```

退場條件寫在裁決紀錄：aws-infra 的角色建好時或 2026-12-09 12:00（台北），SHA 還沒登記，就改用執行環境內建的 AWS CLI 自己換身分。

正式環境（`arcade`，`v*` tag）還沒寫：aws-infra 規格讓 `arcade` 的角色信任 `image.yml` 的 tag，憲法第 6 條要正式部署經 `release.yml` 等擁有者在 `prod` 環境核准，兩者對不上，等協調線與擁有者決定。

## 已知限制

- 本機一行啟動用記憶體儲存：重啟後排行榜與重播都會清空。要接資料庫用部署包。
- 換版期間，排空中的舊位子上的玩家若重新整理頁面（不是單純斷線重連），頁面請求會把 cookie 改指到新位子，
  之後的重連就回不到舊位子上的房間。單純斷線重連沿用原本的 cookie，回得去。
- Quadlet 單元與站台設定沒在真的 podman 與 edge-caddy 上跑過：站台設定由 image.yml 用 Caddy 官方映像驗語法；
  單元要等本機 podman 虛擬機恢復或平台的主機演練（aws-infra 的 `tests/host-sim/run.sh`）。
- 伺服器的版本字串來自 Go 的 VCS 資訊，映像建置時沒有 `.git`，所以 `Welcome.server_build` 是 `dev`；版本看映像的
  `org.opencontainers.image.revision` 標籤。要讓遊戲內也看得到，需要伺服器改讀建置參數（屬 FA 線）。
