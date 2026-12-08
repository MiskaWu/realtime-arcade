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
deploy/smoke/l6.sh <遊戲>=<網址> [<遊戲>=<網址> …]   # 每款給自己的網址；產物目錄是 L6_OUT（預設 deploy/smoke/out）
make -C deploy smoke-local                            # 建映像、背景起容器、對搶記憶體跑 L6、停容器
deploy/smoke/l6.test.sh                               # 腳本本身的測試（替身，不連網、不起伺服器）
```

每款遊戲是自己的伺服器、有自己的網址，清單由呼叫端明確給，不拿一個網址套到別款。
清單是空的、項目格式不對、或那款沒有 `games/<id>/cmd/server`，都記未通過。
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

新遊戲上線前：補 `deploy/smoke/games/<id>.mjs`（沒有就算失敗；首頁就緒後要印出 `testhook absent`），
bot 指令吃同樣的參數，伺服器聽映像預設的 8080，再在呼叫端的清單加一項 `<id>=<網址>`。

## 已知限制

- 本機一行啟動用記憶體儲存：重啟後排行榜與重播都會清空。要接資料庫用部署包（另一個 PR）。
- 伺服器的版本字串來自 Go 的 VCS 資訊，映像建置時沒有 `.git`，所以 `Welcome.server_build` 是 `dev`；版本看映像的
  `org.opencontainers.image.revision` 標籤。要讓遊戲內也看得到，需要伺服器改讀建置參數（屬 FA 線）。
