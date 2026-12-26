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
換一款跑用 `UP_GAME=<id>`（要是宣告了 `server` 的遊戲）；`make -C deploy print` 印出映像收哪些服務、本機各用哪個埠。

不用 make 的等價指令（收哪些服務要自己給原始碼目錄，值就是 `deploy/ci/services.sh dirs server` 與 `dirs server web` 的輸出）：

```bash
podman build --build-arg SERVER_DIRS=games/memory-rush --build-arg WEB_DIRS=games/memory-rush -t realtime-arcade . && podman run --rm -p 127.0.0.1:8080:8080 -e MR_JWT_SECRET="$(openssl rand -hex 32)" realtime-arcade
```

## 映像

`Dockerfile`（repo 根目錄）是多階段建置：前端與 Go 都在建置機的架構上跑，Go 交叉編譯，最後一層只複製檔案，
所以建 `linux/arm64` 不需要模擬器。執行層是 distroless static，以 65532 執行（非 root），沒有 shell。

收哪些服務讀宣告，不走訪目錄猜：遊戲是 `games/<id>/game.mk` 的 `CAPS_<id>`，平台服務（GM 後台這類不是遊戲的服務）是 `deploy/services.json`（「平台服務」一節）。
`deploy/ci/services.sh dirs <能力…>` 印出同時宣告了每一項能力的服務的原始碼目錄（`games/<id>`、`platform/<id>`），`deploy/Makefile` 把它當建置參數傳進 Dockerfile。
新遊戲在 `game.mk` 宣告 `server`、新的平台服務在 `services.json` 宣告，都不用改 Dockerfile。兩個服務同名（`/app/<id>` 會互相蓋掉）時建置失敗，`services.sh` 也擋平台服務和遊戲同名。

| 路徑 | 收哪些服務 | 內容 |
|---|---|---|
| `/app/<id>/server` | 宣告了 `server`（建置參數 `SERVER_DIRS`） | 該服務的伺服器（`<目錄>/cmd/server`） |
| `/app/<id>/web/` | 同時宣告 `server` 與 `web`（`WEB_DIRS`） | 該服務的前端（`MR_WEB_DIR`，`<目錄>/web` 的建置結果）；前端由該服務的伺服器提供，沒有伺服器的前端進映像也沒有人送 |
| `/app/<id>/migrations/` | 有伺服器、且有 `<目錄>/db/migrations` | goose 遷移檔；遷移檔是資料不是能力，有就帶 |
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
| 不對外的路徑 | `/metrics`、`/debug`、`/debug/`、`/debug/pprof/`、`/debug/hash` 回 404（驗收 E3；三款伺服器的表格測試與 L6 都打 `/debug` 本身，#44） |
| bot 一局 | `games/<id>/cmd/bot` 先建成執行檔，再 `play --base <網址> --count 3`；限時 `L6_BOT_TIMEOUT` 秒（預設 300） |
| Playwright 手機一局 | 手機橫向尺寸的單頁照真人操作，最後按「我要驗牌」要全部吻合；錄整局影片與四張截圖 |
| 正式版前端 | 首頁就緒後頁面上沒有測試鉤子（`window.__MR_TEST__`） |
| 純積分聲明 | 頁面上要有 `data-testid="points-only-notice"`；該款在 `scripts/conformance-pending.tsv` 還有 `points-only-notice` 時記「待補」 |
| 內容安全政策 | 只在走 edge（給了 `L6_LOBBY`）時查：頁面恰好帶一個 `Content-Security-Policy` 或 `-Report-Only`，有 `default-src 'self'`、`object-src`／`base-uri`／`frame-ancestors` 是 `'none'`、沒放行 `'unsafe-…`；Playwright 那局收到的違規（`deploy/smoke/csp.mjs`，強制與只回報都算）是 0 則 |

bot 與 Playwright 同時起跑、各自配對打完一局，不保證進同一個房間（交接 05 的 B 段只要求每款各一局）。

新遊戲在 `game.mk` 宣告 `server` 之後，L6 就會打它；網址由 `deploy/ci/services.sh <環境> urls` 產生，不用改 workflow（平台服務沒有 bot，不打；它們由大廳那一段查：每一格「開啟」的頁面與 `/<後台>/healthz` 都要 200）。要補齊的東西見「新遊戲的伺服器要配合什麼」。
環境裡故意不放的遊戲用 `L6_SKIP="<遊戲> …"` 列出（workflow 填 `services.sh <環境> skipped`），報告記「略過」、不算失敗；列了沒宣告 `server` 的、或又給了網址的，記未通過。

### 多款遊戲的網址怎麼分

已定（擁有者 2026-12-08）：每款掛在 `/<遊戲>/` 底下，網站根目錄是大廳（下一節），各款的網址不因大廳改變。站台設定由 `build.sh` 組成：`templates/site.caddy` 是整站的骨架，每款接一段 `game/site.caddy`，所以各款的規矩相同。下面以搶記憶體（`https://<網域>/memory-rush/`）為例：

- `handle_path /memory-rush/*` 剝掉前綴再轉給伺服器，伺服器照舊只看到 `/v1/…`、`/healthz`、`/readyz` 與前端檔案。
- `/memory-rush`（少了結尾斜線）308 轉到 `/memory-rush/`：頁面網址要以 `/` 結尾，前端才會以它為服務根解析 `v1/…`（`games/memory-rush/docs/spec/protocol.md` §4「網址的基準」）。這個網址之後不變，所以用永久轉址；查詢字串照樣帶過去（`/memory-rush?room=1` 轉到 `/memory-rush/?room=1`）。
- 網站根目錄 `/` 是大廳，只收 GET、HEAD（下一節）。根目錄其餘路徑與方法一律 404，不落到任何一款。
- `/metrics`、`/debug` 在根目錄與每款的前綴底下都擋：同一條正則同時涵蓋 `/metrics` 與 `/memory-rush/metrics`，在剝掉前綴之前比對。用不分大小寫的正則（`path_regexp`）而不是字面路徑：
  名稱後面接任何非名稱字元都算（`/metrics/x`、`/metrics;x`、`/metrics.`、`/metrics%20`、`/metrics%00`），前綴後多的斜線、`./`、`../`、編碼過的字母也擋；`/debugger.js` 這種只是開頭像的名稱不擋。
  代價：服務根底下以 `debug.`、`metrics.` 開頭的檔名（例如 `/memory-rush/metrics.js`、`/memory-rush/debug.html`）也會 404；`assets/` 底下的不受影響（`/memory-rush/assets/metrics.js` 照常轉）。前端打包出來只有 `index.html` 與 `assets/`，目前沒有檔被擋到；要在服務根放這種檔名時改放進 `assets/`。
  伺服器的公開埠本來就不掛這兩個路徑，這層是縱深防禦。
- 兩個位子在換版時的分工：WebSocket 那段健康看 `/healthz`，排空中的舊位子（`/readyz` 已回 503）仍收得到帶它 cookie 的重連，進行中的局打得完；其餘請求那段看 `/readyz`，新配對與登入只進就緒的位子。兩段都覆寫 `X-Real-IP`。
- Host 原樣轉給伺服器：reverse_proxy 預設就不改，伺服器的 WebSocket 同源檢查靠它；不加改寫 Host 的 `header_up`。
- 位子的 cookie 每款一個名稱（`memory_rush_slot`），多款同網域時不會互相蓋掉。
- 用戶端（前端、Go 與 Python bot）的請求與配對回的 `v1/ws` 都是相對參照，對服務根解析（protocol.md §4）。
- 內容安全政策（#114 P-06）：每款那段的第一層帶一行強制的 `Content-Security-Policy`，這個前綴底下的每個回應都有（大廳另有自己的）。只放行自己網域；
  例外只有 `img-src data:`（老虎機的網站小圖示，以及 Vite 預設把 4 KB 以下的圖片內嵌成 `data:` 網址）和明寫的 `wss://<網域>`。
  例外與理由的唯一出處是產出端檢查 `site-check.sh` 的例外表 `csp_allow`，表外的指令與來源它都擋（eval、內嵌腳本與樣式、外部字型網站都不放行）；
  那一行以外動到這個標頭的寫法（區塊寫法、帶比對器、`header_down`、名稱帶萬用字元或變數、站台最外層）與 `import` 也擋。
  只回報（`-Report-Only`）只准在預備環境用來試新政策，L6 照樣收違規；正式環境只收強制的（沒有 `report-uri`，只回報在正式等於沒有政策）。
  搶記憶體的 PixiJS 預設用 eval 產生著色器的同步程式，強制時遊戲起不來，所以前端改載入官方的 `pixi.js/unsafe-eval`。
  `site.test.sh` 驗每個回應恰好帶一個、值和站台設定裡的相同；不同遊戲的政策要分開時，先把例外表改成每款一欄。

產出端檢查 `site-check.sh`（`build.sh` 產生之後跑）釘住代入之後的字面（保留查詢字串的 308、`handle_path`、兩段的健康檢查路徑、每個 `reverse_proxy` 含一行寫法都帶 `header_up X-Real-IP {client_ip}`、根目錄是大廳、不改寫 Host；`@internal` 的正則拿一組該擋與不該擋的路徑實際比對），
`site.test.sh` 實際跑 Caddy 驗行為（含一個 `/readyz` 回 503 的排空位子，以及 edge-caddy 全域 `trusted_proxies` 的三種設法）。

沒選的做法：每款一個子網域，每款要多一筆 DNS 與憑證。

### 大廳

網站根目錄是大廳（`web-lobby/`，協調線 2026-12-09 開工），排法是遊戲選單（擁有者 2026-12-10 選 B）：清單列出這個環境放的每一款，選中那款的大展示有主視覺、名稱、一句話介紹、「開始」（連到 `/<遊戲>/`，遊戲網址不變）；遊戲後面列這個環境部署了的後台（營運後台、GM 後台），每格一顆「開啟」；沒部署的不列。
沒列在 `release/manifest.json` 的標「預覽版」（說明寫「還沒正式推出，可以先玩」，用字是擁有者 2026-12-09 定的）：預備環境看得出哪些還沒正式推出；正式環境只放上架的，不會出現這個標記。
以試營運上架的（上架清單寫 `{"id": "<遊戲>", "stage": "trial"}`，修憲 2026-12-10：第 14 條待補清單上的遊戲只能以試營運上架）標「試營運」（`data-testid="lobby-trial-<款式>"`，說明對玩家講影響：「已開放遊玩，正式營運前可能還會調整」，每一款都試營運時改成全站一句），預備與正式環境都標；試營運也是上架，所以同一款不會兩個都標。

- 怎麼送出：`build.sh` 呼叫 `web-lobby/render.sh <上架的> <試營運的> <這個環境的服務…>` 產生整頁（前兩段來自 `services.sh released`、`services.sh trial`），寫進站台設定的 `respond <<LOBBY_HTML … LOBBY_HTML 200`，由 edge-caddy 直接回。
  不多一個常駐容器（主機記憶體），也不用改平台：edge-caddy 讀不到部署包以外的檔，站台設定是唯一放得進去的地方。
  代價是整頁只能是一個檔：不用腳本；各款的主視覺與道具小圖是 `web-lobby/img/` 的 WebP，由 `render.sh` 內嵌成 `data:` 網址（每張 ≤ 40,000 B、合計 ≤ 420,000 B，三款遊戲都放、老虎機五款各一筆時整頁約 580 KB，頁面不快取所以每次進大廳都整頁下載）；頁面裡不能有 Caddy 會換掉的字樣（「`{` 後面緊接非空白」：佔位、讀主機檔案的 `{file.…}`、環境變數；反斜線加大括號），目錄文字的大括號由 `render.sh` 跳脫，`render.sh` 與 `site-check.sh` 都擋，`site.test.sh` 逐字比對 Caddy 送出的內容。
- 標頭：`Content-Type: text/html; charset=utf-8`、`Cache-Control: no-cache`（列哪幾款跟著部署變）、CSP `default-src 'none'; img-src data:; style-src 'unsafe-inline'`（不准腳本、不准任何網址的資源；圖只收頁面裡內嵌的）、`X-Content-Type-Options: nosniff`。
  圖為什麼是 `img-src data:` 而不是另外送圖檔再放行 `'self'`（2026-12-10，平台美術線）：edge-caddy 讀不到部署包以外的檔，另外送圖要改平台；`data:` 只放行頁面自己帶的圖，不會向任何網址發請求，比放行同源（會連帶放行各款遊戲底下的檔）範圍小。
  `script-src` 沒有放行（落到 `default-src 'none'`）。`site-check.sh` 釘住整條 CSP、擋頁面裡內嵌 WebP 以外的 `url(`；`site.test.sh` 從 Caddy 實際送出的標頭逐條拆開驗。
- 什麼時候更新：預備環境每次 `main` 部署（`web-lobby/**` 與 `release/manifest.json` 都在 `image.yml` 的觸發路徑裡，上架後「預覽版」會跟著拿掉）；正式環境只在上架時（`release.yml`）。
- 加一款：`web-lobby/catalog.json` 的 `games` 加一筆，連同寬、直兩張主視覺（`web-lobby/README.md`）。新遊戲宣告了 `server` 卻沒有那一筆，產生部署包就失敗。
- 後台（協調線 2026-12-09 加，擁有者要「大廳串接他們、還有營運後台、GM」）：`catalog.json` 的 `backoffice` 每筆一格，列在遊戲清單後面；**只列這個環境部署了的**（平台服務，「平台服務」一節；協調線 2026-12-09 拍板）。
  那一格是「開啟」連到 `/<後台>/`，站台設定照遊戲接一段 `game/site.caddy`（剝前綴、覆寫 `X-Real-IP`、前綴加進 `@internal`）。沒部署的不列、網址落到最後的 404；一格都沒有時整個後台區不出現。
  `site-check.sh` 核對大廳的每一格都是這次放了的服務、「開啟」只連到自己；`site.test.sh` 驗沒部署時 `/backoffice/`、`/gm/`、`/gm-demo/` 是 404，另外起一份放了 GM 的兩份與營運後台的站台設定驗轉送與連結。
- L6：給 `L6_LOBBY=https://<網域>/` 時多查大廳（根目錄 200 且是大廳頁、每款都有「開始」、頁面上每個「開始」都連得到、這個環境沒放的不列；後台每一格的「開啟」頁面與 `/<後台>/healthz` 都 200）；`image.yml` 與 `release.yml` 都給了。本機一款一個埠的冒煙沒有大廳，不查。
- 已知限制（#113 資安快審，低）：大廳的回應沒帶 `Strict-Transport-Security` 與 `Referrer-Policy`。頁面不用腳本、不載入外部資源、只連到同網域的 `/<id>/`，影響小；要加時在 `handle @lobby` 加 `header`，HSTS 也可以在網域層設，兩者現在都沒設。

### 每個環境放哪些服務

`deploy/ci/services.sh <next|prod> list` 決定，部署包與 L6 都問它（遊戲在前、平台服務在後；L6 只拿遊戲）：

- 預備環境：宣告了 `server` 的全部，扣掉 `deploy/next-skip-games.txt` 裡暫時不放的。新遊戲宣告 `server` 並合併，下一次 `main` 部署就有它的網址、容器與部署後檢查。
- 正式環境：宣告了 `server`、而且列在上架清單 `release/manifest.json` 的 `games`。沒上架的不會出現；列了卻沒有伺服器，`release.yml` 的 `check` 就失敗，不會走到擁有者核准。
  `games` 每一項是遊戲名稱，或 `{"id": "<遊戲>", "stage": "trial"}`（試營運，照樣進正式環境；大廳標「試營運」）。`stage` 只認 `trial`，寫錯（含 `null`）時 `services.sh` 失敗、不部署。

- 平台服務：宣告了 `server`、而且 `deploy/services.json` 的 `envs` 列了這個環境的（不看上架清單，平台服務不上架）。`build.sh` 也照專案名稱擋：`envs` 沒列的環境，部署包產生就失敗。

兩邊都一定要有搶記憶體：資料庫、遷移、備份是它的。

### 新遊戲的伺服器要配合什麼

容器設定是 `bundle/game/quadlet/` 那份範本，每款相同，所以伺服器照這裡寫就能上：

| 項目 | 內容 |
|---|---|
| 設定 | 讀和搶記憶體同名的變數：`MR_ADDR`（`0.0.0.0:8080`）、`MR_ADMIN_ADDR`（`127.0.0.1:9090`）、`MR_WEB_DIR`（`/app/<id>/web`）、`MR_SHUTDOWN_TIMEOUT_MS`（`30000`）、`MR_TRUSTED_PROXIES`（`172.30.0.2`）、`MR_JWT_SECRET`、`MR_BUILD_VERSION`（映像的標籤，預備環境是 `sha-` 加 7 位十六進位；統計的部署版本回報它，營運後台的允許版本是同一個值；範本寫成 `__BUILD__`，`build.sh` 照映像的標籤代入，範本檢查 `lint.sh` 擋其他寫法）。沒有 `MR_DATABASE_URL`，也連不到資料庫 |
| 健康 | 公開埠有 `/healthz`、`/readyz`；起來後一分鐘內 `/readyz` 要回 200，否則這次部署失敗 |
| 關機 | 收到 SIGTERM 後 `/readyz` 改回 503，30 秒內結束；45 秒還沒結束會被強制停掉 |
| 限制 | 128 MB 記憶體、半顆 CPU；唯讀檔案系統、非 root、沒有 shell |
| 憑證 | 登入密鑰和搶記憶體同一把，所以憑證要標明是哪一款、別款的一律不收，否則拿一款的憑證就能進另一款 |
| 資料 | 放在記憶體，每次 `main` 部署都會清空，玩家手上的憑證卻還有效：伺服器不認得這個玩家時，前端要自動重新登入 |
| 前端 | 在 `/<id>/` 底下，網址一律用相對路徑（`games/memory-rush/docs/spec/protocol.md` §4「網址的基準」） |
| L6 | `deploy/smoke/games/<id>.mjs`（首頁就緒後要印出 `testhook absent`）、吃同樣參數的 `games/<id>/cmd/bot`。缺了 L6 會紅，但它在部署之後、也不是合併的必要檢查，所以不擋第一次上預備環境 |

要接資料庫的遊戲，在 `bundle/templates/quadlet/` 放自己的單元檔（`__PROJECT__-x-<id>@.container`），就不會用共用的範本。

### 一款起不來

請求層互不影響：每款自己的容器、自己的轉送，一款倒了只有它自己回 502。部署時平台照單元檔名順序一款一款換，有一款起不來就停在那裡、部署失敗：

- 起不來的那一款：舊版照常；第一次上的話還沒有網址（404）。
- 排在它前面的：已經換成新版。
- 排在它後面的：舊版照常。

搶記憶體不被別款拖累，靠的是別款的單元檔名多一段 `x-`、排在它後面。做不到的是別款之間也不拖累：平台一次部署一整包，部署角色讀不到上一包，沒辦法「這款留舊版、其他照更新」。
另外，失敗時平台會把單元檔整包換回上一版，所以已經換成新版的搶記憶體若在修好之前重啟（例如主機重開），會回到上一版。
設定值不合也是起不來：百家樂讀單元給的 `MR_BUILD_VERSION`（映像標籤），不合 `[A-Za-z0-9._-]{1,64}` 時整個服務不啟動、不只統計監聽，所以單元照映像標籤代入（預備站是 `sha-` 加 7 位十六進位），不要手寫。

怎麼退，挑一個開 PR 合併，等下一次部署：

- 在 `deploy/next-skip-games.txt` 加一行那款的名字：它下線（網址 404），其他款照常更新。不要用拿掉 `server` 宣告的方式，有 `cmd/server` 卻沒宣告會讓每個 `make` 指令失敗。
- 還原讓它壞掉的那個 PR：它回到能跑的版本。

壞掉的那款通常在 PR 就看得到：`image.yml` 的冒煙用同一組限制把每一款起起來。

### 平台服務（GM 後台、營運後台）

不是遊戲、但跟遊戲一起部署的服務（GM 後台 `platform/gm`、營運後台 `platform/backoffice`），宣告在 `deploy/services.json`；`deploy/ci/services.sh` 讀它，各腳本不另寫特例：

| 欄位 | 意思 |
|---|---|
| `id` | 服務名稱，也是網址 `/<id>/` 與映像裡的 `/app/<id>/`；不能和遊戲同名 |
| `kind` | `platform`（遊戲的宣告在 `game.mk`，不寫在這裡） |
| `caps` | 和遊戲同一組能力：`server`（有 `platform/<id>/cmd/server/main.go`）、`web`（有 `platform/<id>/web/package.json`，要先有 `server`）。兩個方向都核對目錄樹：有伺服器卻沒宣告也擋 |
| `envs` | 放哪些環境（`next`、`prod`）。平台服務不上架，不看上架清單 |

GM 後台分成兩個服務（ADR-0007 第 4 題乙、B5；驗收 [b-gm-demo-service](../docs/acceptance/b-gm-demo-service.md)），都是 `caps: ["server"]`、`envs: ["next", "prod"]`，預備與正式環境都放（裁決 [D-2026-12-11-B-01](../docs/decisions/2026-12-11-B-01.md)）。程式是同一份（`platform/gm/server`），兩個進入點只選跑法；都是根路徑 `/readyz`、`/healthz`，補回 edge 剝掉的前綴：

- `gm`（網址 `/gm/`，大廳的「GM 正式後台」）：只收正式帳號。單元的 `MR_STAGE` 決定收不收真的東西：預備站（`next`）收部署注入的正式帳號並接三款的帳；正式站（`prod`）還沒有帳號、不接遊戲，登入頁收起來（正式帳號登入與接三款等 ADR-0007 的四題）。
- `gm-demo`（網址 `/gm-demo/`，大廳的「GM 後台」，免登入）：只跑示範身分，帳只記在後台自己的記憶體帳本；手上不放任何鑰匙（沒有秘密、卷與依環境的設定，`lint.sh` 的 `no_per_env` 擋），給了正式帳號、狀態資料夾、憑據或遊戲的埠就起不來。
營運後台是 `caps: ["server"]`、`envs: ["next", "prod"]`，網址 `/backoffice/`：模式看單元的 `MR_STAGE`（`platform/backoffice/README.md`）。兩個環境都跑正式模式、讀各款的真實統計（`next` 讀內嵌的 `sites/next.yaml`，`prod` 讀 `sites/prod.yaml`）；示範資料只剩沒設 `MR_STAGE` 時，給本機看畫面。
上正式站的條件是限流照來源算（資安審查 2026-12-11）：伺服器拿 `MR_TRUSTED_PROXIES` 認出 edge-caddy 轉來的訪客來源。

每個平台服務在 `deploy/bundle/services/<id>/quadlet/` 放自己的單元範本。GM 的是 `__PROJECT__-x-gm@.container`：同樣兩個位子、健康檢查與 128 MB；不連資料庫；正式帳號的稽核紀錄放自己的卷 `__PROJECT__-x-gm.volume`（掛在 `/var/lib/gm`，`MR_STATE_DIR` 指過去；兩個位子共用，程式以檔案鎖輪流寫），重新部署還在。範本兩個環境共用：正式站還沒有正式帳號，卷裡只有一個空檔（驗收 b-gm-audit-volume）；模式沒設就是只正式，單元不寫模式（`MR_GM_…` 變數範本一律不收）；秘密只掛「依環境的設定」列給它的（預備站是正式帳號的設定檔與內部連線憑據，正式站什麼都不掛）；
環境變數放 `MR_ADDR`、`MR_SHUTDOWN_TIMEOUT_MS`（15 秒）、`MR_TRUSTED_PROXIES`、`GOMEMLIMIT`、`MR_STAGE` 與 `MR_STATE_DIR`，名單是範本檢查 `lint.sh` 的 `plat_env` 裡它自己那一列；預備站另有表上給的帳號檔路徑 `MR_GM_ACCOUNTS` 與接百家樂的三個變數（下面「接遊戲」）。
示範那一份的是 `__PROJECT__-x-gm-demo@.container`：形狀和 GM 的一樣（兩個位子、健康檢查、128 MB、停止等待 20 秒），進入點 `/app/gm-demo/server`；環境變數只有 `MR_ADDR`、`MR_SHUTDOWN_TIMEOUT_MS`、`MR_TRUSTED_PROXIES`、`GOMEMLIMIT` 與 `MR_STAGE`，沒有卷、秘密與 `__PER_ENV__`。
營運後台的是 `__PROJECT__-x-backoffice@.container`：同樣兩個位子、健康檢查與 128 MB；不連資料庫；秘密只掛「依環境的設定」列給它的（兩個環境都是自己的內部連線憑據與每款接上統計的遊戲的營運金鑰，下面「接遊戲」）；狀態檔放自己的卷 `__PROJECT__-x-backoffice.volume`（掛在 `/var/lib/backoffice`，`MR_STATE_DIR` 指過去；兩個位子共用，程式以檔案鎖讀寫），界線倒退的標記重啟、換位子都還在，人工清除用 `podman exec <專案>-backoffice-a /app/backoffice/server clear-regressed <遊戲>`。平台服務只有列在 `lint.sh` 的 `plat_volume` 的能掛卷（營運後台與 GM），而且只掛自己的（驗收 d-backoffice-real BR12、b-gm-audit-volume AV1）；
環境變數照遊戲的慣例（`MR_ADDR`、`MR_SHUTDOWN_TIMEOUT_MS` 照程式實際的 10 秒、`MR_TRUSTED_PROXIES`），另有 `MR_STAGE`（這個專案的環境，`build.sh` 的 `__STAGE__`）與 `MR_BUILD_VERSION`（映像的標籤，`__BUILD__`；營運後台把它當成唯一允許的版本，裁決 [D-2026-12-11-D-01](../docs/decisions/2026-12-11-D-01.md)、[D-2026-12-18-D-01](../docs/decisions/2026-12-18-D-01.md)），名單是範本檢查 `lint.sh` 的 `plat_env` 裡它自己那一列。
環境與部署版本只從參數來：`build.sh` 不收不認得的專案（不知道環境，依環境的設定與檢查無從核對），不收沒有標籤的映像，兩個環境的標籤都要是 `sha-` 加 7 位十六進位（營運後台照這個格式核對，不合就不啟動；也就不會帶進範本的佔位符）。
範本檢查 `lint.sh` 釘住營運後台與 GM 的範本寫 `MR_STAGE=__STAGE__`（寫錯時，營運後台會讀另一個環境的站台設定、憑據的身分對不上而不啟動；GM 在正式環境收得下正式帳號與接遊戲的設定）、遊戲與營運後台的範本寫 `MR_BUILD_VERSION=__BUILD__`，其他單元的範本不帶這兩個變數。站台設定與大廳照遊戲接：`/<id>/` 剝前綴轉送，大廳那一格是「開啟」。

**接遊戲**：預備站的 GM 經 svclink 呼叫百家樂與老虎機的 GM 監聽改它們的帳本、查搶記憶體的局紀錄（ADR-0006；搶記憶體只有唯讀的查詢，`games/memory-rush/docs/spec/protocol.md` §9），全部照「依環境的設定」、只在預備站：
GM 掛 `svc_gm`、帶 `MR_PROJECT`、`MR_EDGE_NET`（edge 網段，只連解析到網段裡的位址）、`MR_GM_BACCARAT_PORT`、`MR_GM_SLOTS_PORT` 與 `MR_GM_MEMORY_RUSH_PORT`；百家樂、老虎機與搶記憶體各掛自己的 `svc_baccarat`、`svc_slots`、`svc_memory_rush`，帶 `MR_STAGE=next`、`MR_GM_PORT`（和 GM 連它的同一個埠，三款都是 9200）、`MR_PROJECT`、`MR_EDGE_NET` 與 `MR_SLOT=%i`。正式包三款都不帶 `MR_STAGE`，也就不開 GM 監聽。老虎機三款共用一個監聽，款式在路徑裡；調整的上限用遊戲伺服器的預設（ADR-0006 決策 6，每個位子各算一份），部署不放大。
每一邊的憑據由 `scripts/svc-certs.sh` 產生、同一把 CA（每次重跑整組換）。百家樂和老虎機的帳本在記憶體，每次部署清空（ADR-0006「後果」）。
營運後台問遊戲的統計（ADR-0006；裁決 D-2026-12-15-D-01）也照依環境的設定，預備站與正式站都有（正式站的前提與秘密見「正式環境的統計連線」）：接上的遊戲多帶 `MR_STATS_PORT`（9100）、掛自己的營運金鑰 `ops_key_<遊戲>`（`MR_OPS_KEY`），監聽用的 `MR_PROJECT`、`MR_EDGE_NET`、`MR_SLOT` 和 GM 監聽共用；營運後台掛 `svc_backoffice` 與每款的 `ops_key_<遊戲>`（`MR_OPS_KEY_<遊戲>`）。
老虎機的款式也照依環境的設定：預備站的老虎機帶 `MR_STAGE=next`，伺服器才載入只開預備環境的款式（`games/slots/docs/spec/engine.md` §3.2 的 `stages`）；正式包不帶，沒設就是正式環境、只載入正式站開放的款式（`check.test.sh` 兩邊都核對產出的單元）。
表上接上統計的遊戲就是營運後台那個環境的站台設定（`platform/backoffice/sites/next.yaml`、`prod.yaml`）打開的遊戲，`TestSiteStatsLinkMatchesDeploy` 綁住；兩個環境目前接上的都是百家樂、老虎機與搶記憶體。部署後從外面打 `/backoffice/readyz`（預備站在 deploy-next，正式站在 drill-prod）：讀不到憑據、金鑰或狀態卷寫不進去時後台不啟動，這一步紅。

演練流量（驗收 d-backoffice-real BR14、BR19）：表上給了演練憑證的遊戲（`drill_key_<遊戲>`，放進 `MR_DRILL_KEY`，只給那款自己）才開演練登入與演練桌。每次部署後，預備站由 `image.yml` 的 `drill-next`、正式站由 `release.yml` 的 `drill-prod`，對那個環境給了憑證的幾款跑 `deploy/smoke/drill.sh`：每款幾輪演練 bot、族群 a、b 輪流，演練編號是 `ci-<run>-<重跑次數>`，營運後台才有這一版的數字。
演練不影響真人：伺服器只讓演練憑證登入的 bot 進演練桌、演練房，真人與演練永遠不同桌不同房；老虎機是單人，沒有共用的桌（三款 `RULES.md`「演練與真人不同房」指到的測試）。每個 bot 用自己的新帳戶，不上排行榜。
同一把憑證要放兩處，值相同：Parameter Store 的 `/<專案>/drill_key_<遊戲>`（伺服器）與 repo secret（演練 bot）`ARCADE_NEXT_DRILL_KEY_<遊戲>`（預備）或 `ARCADE_DRILL_KEY_<遊戲>`（正式）；兩個環境的值不同。表上多給一款，那個環境的 workflow 也要多接一個 `DRILL_KEY_<遊戲>`（`drill.test.sh` 對照兩邊；漏接時 `drill.sh` 一輪都不跑就失敗）；`scripts/check-workflow-secrets.sh` 的 `drill` 清單也要加那個名稱，每一把只准在它那個環境的 workflow 引用。`drill.sh` 照網域選環境，只收 `NEXT_DOMAIN` 與 `PROD_DOMAIN`；一開始就把憑證從環境拿掉，只有呼叫 bot 那一步經 `MR_DRILL_KEY` 拿到。

- 正式環境：GM 只有示範身分，所有遊戲記在後台自己的記憶體帳本（ADR-0005 決策 5，2026-12-15 改）。「正式站碰不到真的帳」有三道，各自擋：單元的 `MR_STAGE` 是 `prod`（範本寫成 `__STAGE__`、由專案推出環境代入，`lint.sh` 擋其他寫法）；正式包的 GM 單元沒有任何依環境的設定，帳號檔、內部連線憑據、連遊戲的埠都沒有（正式環境的列 `per-env.sh` 只收營運後台的統計連線與演練憑證，GM 的每一列都擋，ADR-0006 決策 5）；伺服器在正式環境給了帳號檔或遊戲的埠就不啟動。百家樂在正式環境（`MR_STAGE=prod` 或沒設）也不開 GM 監聽。伺服器端這兩道寫在 GM 讀 `MR_STAGE` 與百家樂 GM 監聽的那兩顆裡，合進 main 之後才成立。`envs` 沒列 `prod` 的平台服務，正式環境的部署包不收（`build.sh` 擋）。
- 部署包的檢查只宣稱兩件事（ADR-0006 決策 4，驗收 [b-bundle-whole-tree](../docs/acceptance/b-bundle-whole-tree.md)），其他保證都在範本與測試裡：
  - **部署包等於用這組參數從審過的範本產生的結果**：`check.sh` 用同一組參數（專案、映像、網域、服務清單）從 repo 裡的範本與選法表重新產生、打包，和要上傳的封裝檔逐位元組比，不同就不上傳（下一節「部署包」）。
  - **範本只用測試收的寫法**：範本檢查 `lint.sh` 對選法表的每份單元範本逐行核對白名單（每一段的鍵、值的格式、只能寫一次的鍵）與不變量（加固三項、資源上限、名稱照檔名、只指到同一個服務的單元與卷、秘密只有角色本來就有的、平台服務只收 `plat_env` 的變數與 `plat_volume` 的卷、不拿平台服務的權杖、不開 `MR_ADDR`、`MR_ADMIN_ADDR` 以外的內部端點、管理埠只綁 `127.0.0.1`）；
    規則與理由寫在 `lint.sh` 的表，每條在 `lint.test.sh` 有會紅的案例。要用新的寫法就加進那張表，PR 說明為什麼安全。代入之後才看得到的（站台設定、大廳）由產出端檢查 `site-check.sh` 擋，`site-check.test.sh` 對每一種服務組合各產生一次。
- 兩個宣稱的範圍：防的是本 repo 的部署包寫錯，以及部署包和審過的範本不一致；同主機的其他專案能做的事不在範圍內。那一類由主機平台的部署檢查擋：單元、站台檔、名稱已由主機檢查擋下（2026-12-18 切到「擋下」），剩一條主機平台的通道沒擋，細節在私人筆記 #114 P-26。

已知限制：

- 逐網路的別名只在本機 podman 6.2 試過。主機是 5.7，推論相同，要等第一次部署確認。
- 搶記憶體連資料庫另開分支改用固定位址（#114 的緩解）。
- Helm（EKS 平行驗證，`deploy/helm/`）只部署遊戲，還沒有 GM。

### 內部連線憑據的到期提醒

內部連線憑據 90 天到期，過期之後統計與 GM 的內部連線都連不上（遊戲照常收玩家）。排程 `.github/workflows/svc-cert-expiry.yml` 每天台灣 09:23 跑 `scripts/svc-cert-expiry.sh`（ADR-0006 決策 10，驗收 [d-cert-expiry](../docs/acceptance/d-cert-expiry.md)）：

- 讀什麼：營運後台正式在用的那份憑據的到期日，從 `https://<網域>/backoffice/healthz` 回應的 `Svclink-Not-After` 標頭讀（葉憑證與 CA 較早的那個，UTC 的日期）。同一次 `svc-certs.sh` 產的整組到期日相同，這一個日期就代表整組。示範模式不讀憑據，也就沒有這個標頭。
- 查哪幾站：`secrets.tsv` 上掛了 `svc_backoffice` 的環境；網域與專案讀 `image.yml` 的 `NEXT_*`、`release.yml` 的 `PROD_*`。換發名單是那個環境每一個 `svc_` 的服務。
- 什麼時候開 issue：剩 14 天以內（含今天到期、已過期），標題是「內部連線憑證到期提醒：<環境> <到期日> 到期」；讀不到（連不上、不是 200、沒有標頭、不是日期）也開一張「…讀不到到期日」，內文寫原因。同一個標題開著就不再開；列或開 issue 失敗時排程紅。
- 收到之後：照 issue 內文跑 `scripts/svc-certs.sh <專案> <名單>`（整組換，名單要列齊），再部署那個環境一次；隔天排程讀到新的日期，就關掉那張 issue。
- 手動跑：GitHub Actions 的 `svc-cert-expiry` 按「Run workflow」。本機 `scripts/svc-cert-expiry.sh --plan` 只列出會查哪幾站、名單是誰，不連網。

## 部署包（deploy/bundle）

```bash
deploy/bundle/build.sh <專案> <映像:不可覆寫的標籤> <網域> <新的輸出目錄> <服務…>   # 驗表與範本、產生、檢查站台設定、打包成 bundle.tar.gz
deploy/bundle/check.sh <封裝檔> <專案> <映像> <網域> <服務…>                       # 用同一組參數重新產生，和封裝檔逐位元組比（上傳前跑）
deploy/bundle/lint.sh                                                                # 範本檢查：選法表的每份範本逐行白名單與不變量
deploy/bundle/check.test.sh                                                          # 產生、可重現、整棵比對、選法表與參數的回歸測試
deploy/bundle/lint.test.sh                                                           # 範本檢查的每條規則各紅一次
deploy/bundle/site-check.test.sh                                                     # 每一種服務組合各產生一次，站台設定的每條規則各紅一次
go test ./deploy/bundle/pack/...                                                     # 封裝工具：可重現、來源與封裝檔的每種差異各紅一次
DOCKER=podman deploy/bundle/site.test.sh                                             # 站台設定的行為：釘版 Caddy 實際載入，接假的上游逐條打路徑
```

**選法表**（ADR-0006 決策 4）：部署包裡的每個檔由（環境、服務、檔名）對到一份完整的範本，列在 `files.tsv`（讀表與驗表是 `files.sh`）；只在某個環境多幾行的列在「依環境的設定」（`secrets.tsv`、`vars.tsv`，下面），換進範本裡單獨一行的 `__PER_ENV__`。
環境從專案參數推（`deploy/ci/services.sh env-of`），不從部署包內容推；表上沒有清單裡某個服務在這個環境的列，就不產生。範本與表合起來的規則（一個服務恰好一個 `__PER_ENV__`、表上的變數與秘密不和範本重複）也在 `lint.sh`。
`templates/` 的版面就是部署包的版面（下一節「和平台的約定」）：`quadlet/` 放單元檔，根目錄放 `site.caddy`、`backup.sh`。
`build.sh` 把檔名與內容的 `__PROJECT__`、`__IMAGE__`、`__DOMAIN__`、`__STAGE__`（這個專案的環境）、`__BUILD__`（映像的標籤）換成實際值（`quadlet/` 底下的檔名一律以專案名稱開頭）；`game/` 底下的範本每款產生一份，`__GAME__` 換成遊戲名稱；
平台服務放 `services/<id>/` 自己的檔案（「平台服務」一節）。
參數每個一條錨定的白名單（專案、網域、映像、服務名稱），含換行、`%`、空白都不收。
打包用 repo 裡的 `deploy/bundle/pack`（Go 標準庫的 tar 與 gzip，版本跟 `go.mod`），同一組參數在哪台機器產生都逐位元組相同：成員照路徑排序、時間與擁有者是 0、權限只有 644 與 755（照範本的執行位元）、gzip 標頭不寫時間與檔名；
來源只收一般檔與資料夾，符號連結、硬連結、隱藏檔（例如 macOS 的 `._<檔名>`）都不收。CI 因此在產生部署包的 job 裝 Go（`actions/setup-go`）。

| 檔 | 內容 |
|---|---|
| `quadlet/<專案>-memory-rush@.container` | 對外服務的範本單元，實例 `a`、`b` 是兩個位子；掛 `edge.network`（別名 `<專案>-memory-rush-%i` 只掛在這條網路上）與專案網路；健康檢查 `/readyz`、`Notify=healthy`；停止等待 150 秒（大於關機總期限 120 秒）；256 MB、1 顆 CPU |
| `quadlet/<專案>-x-<遊戲>@.container` | 別款的範本單元，每款一份（「新遊戲的伺服器要配合什麼」）；只掛 `edge.network`，不進資料庫所在的專案網路；停止等待 45 秒；128 MB、半顆 CPU |
| `quadlet/<專案>-x-gm@.container` | GM 後台正式的那一份（平台服務，預備與正式環境；只收正式帳號，正式站還沒有帳號）；只掛 `edge.network`；停止等待 20 秒（大於停止寬限 15 秒）；128 MB、半顆 CPU |
| `quadlet/<專案>-x-gm-demo@.container` | GM 後台示範的那一份（平台服務，預備與正式環境；只有示範身分，沒有秘密與卷）；其餘同 GM |
| `quadlet/<專案>-x-backoffice@.container` | 營運後台（平台服務，預備與正式環境）；只掛 `edge.network`；停止等待 20 秒（大於關機期限 10 秒）；128 MB、半顆 CPU |
| `quadlet/<專案>-migrate.container` | goose 遷移（oneshot），伺服器位子啟動前跑；映像與伺服器同標籤 |
| `quadlet/<專案>-db.container`、`quadlet/<專案>-db.volume` | PostgreSQL 18.7，只在專案網路；384 MB、1 顆 CPU |
| `quadlet/<專案>.network` | 專案的內部網路（`Internal=true`） |
| `site.caddy` | edge-caddy 的站台設定：每款在 `/<遊戲>/` 底下、剝掉前綴再轉，根目錄是大廳、部署了的後台照遊戲轉送、其餘 404（見「多款遊戲的網址怎麼分」「大廳」）；根目錄與前綴底下都擋 `/metrics`、`/debug`；兩段都覆寫 `X-Real-IP`、Host 原樣；WebSocket 跟著 cookie 回原本的位子、健康看 `/healthz`（排空中的舊位子仍收得到重連）；其餘只送 `/readyz` 就緒的位子。字面由 `site-check.sh` 檢查，行為由 `site.test.sh` 驗 |
| `backup.sh` | `pg_dump` 自訂格式；沒給參數就寫到標準輸出（平台每天這樣呼叫、把輸出上傳），給檔名就寫到那個檔 |

上面的約定由三處守，`build.sh` 任何一處不過就不產生（「平台服務」最後一段的兩個宣稱）：
版面（根目錄只有 `site.caddy`、`backup.sh` 與 `quadlet/`，`quadlet/` 底下以專案名稱開頭）由選法表 `files.sh` 只收平台的版面、封裝工具不收隱藏檔與符號連結；
單元的每一行（`Secret=` 的名稱是 `<專案>_<名稱>`、資源上限、不寫 `PublishPort`、對外服務是範本單元且有健康檢查與 `Notify=healthy`、停止等待夠長、本專案映像的健康檢查寫成 `CMD /app/…`：podman 只有這個寫法直接執行，映像沒有 shell；`MR_TRUSTED_PROXIES` 只寫 edge-caddy 的固定位址；只有 `backup.sh` 可執行）由範本檢查 `lint.sh`；
站台設定代入之後的樣子（每個 `reverse_proxy` 都帶 `header_up X-Real-IP {client_ip}`、不改寫 Host、每款的 308 與 `handle_path`、WebSocket 那段健康看 `/healthz` 其餘看 `/readyz`、根目錄是大廳、根目錄與每款前綴底下都擋管理路徑與 `/internal`、上游名稱對得上單元在 edge 上的別名）由產出端檢查 `site-check.sh`。映像帶標籤、不用 latest 由 `build.sh` 的參數檢查擋。

主機上要有的 podman secret：平台每次部署把 Parameter Store 的 `/<專案>/<名稱>` 同步成 `<專案>_<名稱>`（名稱只能有英數與底線，不合就整次部署失敗），值由擁有者放進 Parameter Store。

| podman secret | Parameter Store | 內容 |
|---|---|---|
| `<專案>_jwt_secret` | `/<專案>/jwt_secret` | 至少 32 位元組的亂數 |
| `<專案>_db_password` | `/<專案>/db_password` | 資料庫密碼，只用英數或十六進位的亂數：它要原樣放進下一列的連線字串，特殊字元得另外做網址跳脫 |
| `<專案>_database_url` | `/<專案>/database_url` | `postgres://arcade:<密碼>@<專案>-db:5432/arcade?sslmode=disable`（密碼同上） |
| `arcade-next_gm_accounts`（只有預備） | `/arcade-next/gm_accounts` | GM 後台的正式帳號：YAML，只有金鑰的雜湊（格式與產生金鑰的指令見 `platform/gm/README.md`「正式帳號」）。寫成一行（流式 `{accounts: [{…}, …]}`）：多行的值同步成 podman secret 時換行保不保留還沒驗過（ADR-0006） |
| `<專案>_svc_<服務>`（預備：`baccarat`、`slots`、`memory-rush`、`gm`、`backoffice`；正式：同一份名單、沒有 `gm`） | `/<專案>/svc_<服務>` | 內部連線憑據（ADR-0006 決策 10）：預備是 `scripts/svc-certs.sh arcade-next baccarat slots memory-rush gm backoffice`，正式是 `scripts/svc-certs.sh arcade baccarat slots memory-rush backoffice`，產生並直接寫進 Parameter Store，90 天到期。每次跑都換一把新的 CA，所以名單要列齊 `secrets.tsv` 上那個環境的每一個 `svc_` 的服務、整組一起換：少列一個，它和別人的憑據就不同 CA、連不上 |
| `<專案>_ops_key_<遊戲>`（兩個環境：`baccarat`、`slots`、`memory-rush`） | `/<專案>/ops_key_<遊戲>` | 營運金鑰（ADR-0006、裁決 D-2026-12-15-D-01）：每款接上統計的遊戲一把，遊戲掛成 `MR_OPS_KEY`、營運後台掛成 `MR_OPS_KEY_<遊戲>`，同一個值；兩個環境的值不同。32 位元組以上的亂數，產生時直接寫進 Parameter Store、不印出來也不落地（`openssl rand -hex 32` 接 `aws ssm put-parameter --type SecureString --value file:///dev/stdin`） |
| `<專案>_drill_key_<遊戲>`（兩個環境：`baccarat`、`slots`、`memory-rush`） | `/<專案>/drill_key_<遊戲>` | 演練憑證：遊戲開演練登入用，值和 GitHub 的 repo secret 相同（上面「演練流量」）；兩個環境的值不同 |

**依環境的設定**（讀表與驗表是 `deploy/bundle/per-env.sh`）：上表最後幾列這種只在某個環境、只給某個服務的秘密，以及只給某個環境的環境變數，誰在哪個環境拿哪些，遊戲與平台服務都列在兩張表，不在範本或腳本裡各寫分支。
`deploy/bundle/secrets.tsv` 一列一個秘密（環境、服務、秘密名稱、掛法、目標、路徑變數）：`env` 把值放進目標那個變數，`mount` 把值放成容器裡的 `/run/secrets/<目標>`（ADR-0006 決策 10），有路徑變數時單元多一行 `Environment=<路徑變數>=/run/secrets/<目標>`。
`deploy/bundle/vars.tsv` 一列一個變數（環境、服務、變數、值）；值只收英數、`. / -`、`%i` 與 `__PROJECT__`。兩個環境都要、只差在值的變數不放表上，直接寫在範本（例如 `MR_STAGE=__STAGE__`）。
表本身的規則由 `per-env.sh` 擋：正式環境的列只收營運後台的統計連線與演練憑證那幾種，除了遊戲代號逐字相同才收（`prod_rows`，ADR-0006 決策 5；要給正式站別的秘密或變數，先另開決策）；內部連線憑據每個服務只掛自己那一份；開監聽或連別人監聽的服務要掛自己的憑據；GM 連一款遊戲的埠和那款的 GM 監聽成對、值相同；營運金鑰只放進環境變數、變數名和遊戲對得上，別款的只給營運後台，統計監聽和兩邊的營運金鑰成對。營運金鑰與演練憑證也不寫成明文的 `Environment=`（表上由 `per-env.sh` 擋，範本由 `lint.sh` 擋）。
`build.sh` 先驗兩張表（寫錯就不產生），再把服務範本單元裡單獨一行的 `__PER_ENV__` 換成這個服務在這個環境的幾行（沒有就整行拿掉，單元一個位元組都不變）。範本檢查 `lint.sh` 核對兩邊合起來：每個有列的服務的範本恰好一行 `__PER_ENV__`、表上的變數與秘密的目標不和範本已經寫的重複、`_PORT` 結尾的變數只來自 `vars.tsv`，表上也不收測試模式、`MR_<X>_ADDR` 與名稱含 `internal` 的變數與秘密。
秘密是允許清單：每個單元的 `Secret=` 只能是表給它的，或範本本來就有的那五行（遊戲的 `jwt_secret`、搶記憶體的 `database_url`、遷移的 `database_url`、資料庫的 `db_password`；列在 `lint.sh` 的 `tmpl_secrets`，範本只能剛好是這幾行），名字、大小寫、選項順序怎麼換都擋（L-1301）。範本要多一個秘密，就改那張表並在 PR 說明為什麼安全。
新的秘密要等擁有者把值放進 Parameter Store 再合併：單元引用的秘密不存在，整次部署失敗。

伺服器與遷移的日誌會進公開的執行紀錄：部署失敗時，平台把失敗單元最後 30～40 行日誌寫進錯誤輸出（tenant-deploy 的 `journalctl -n`），`deploy/ci/tenant-deploy.sh` 印出來。印之前先經 `deploy/ci/redact.sh` 遮蔽：網址裡的帳號密碼（`postgres://***@…`）、`password=` 這類鍵值、已知的權杖樣式與 ARN 的帳號編號（#114 P-15；規則與回歸測試見該檔與 `ci.test.sh`「遮蔽」）。遮蔽是第二道防線、照樣式比對，擋不了任意格式的秘密（例如值寫在下一行的 YAML 區塊寫法，不涵蓋的寫法列在該檔檔頭），所以伺服器與遷移仍不可記錄連線字串、密碼或任何秘密的值。

### 正式環境的統計連線

正式站的營運後台讀真的統計（擁有者 2026-12-18；ADR-0006 決策 5、裁決 [D-2026-12-18-D-01](../docs/decisions/2026-12-18-D-01.md)、驗收 d-backoffice-real BR17 到 BR19）。順序不能換：

1. ADR-0006「主機平台」第 1、2、3、5 步做完：平台檢查切到「擋下」、主機上現有的單元掃過（兩項 2026-12-18 完成）、資安確認做過。確認時主機平台還有一條通道沒擋（細節在私人筆記 #114 P-26），擁有者 2026-12-18 回「先放」承擔它；預備環境的秘密整組換新（第 4 步）延到那條修好後一次做。在這之前不先建正式環境的秘密。
2. 擁有者放秘密。值都另外產生，不沿用預備站的；不印出來、不落地，產生方式見上表：
   1. 內部連線憑據四份，同一次產生：`/arcade/svc_baccarat`、`/arcade/svc_slots`、`/arcade/svc_memory_rush`、`/arcade/svc_backoffice`。GM 之後在正式環境也要憑據時，五個名稱一起重跑。
   2. 營運金鑰三把：`/arcade/ops_key_baccarat`、`/arcade/ops_key_slots`、`/arcade/ops_key_memory_rush`。
   3. 演練憑證三把：`/arcade/drill_key_baccarat`、`/arcade/drill_key_slots`、`/arcade/drill_key_memory_rush`。
   4. GitHub 的 repo secret 三個，值和上一項對應的那把相同：`ARCADE_DRILL_KEY_BACCARAT`、`ARCADE_DRILL_KEY_SLOTS`、`ARCADE_DRILL_KEY_MEMORY_RUSH`。
3. 十份 Parameter Store 的值都在了才合併。合併後的下一次發布就會帶上；少任何一份，那次部署整次失敗。少了 GitHub 那三個的任何一個時網站照常，只有 `drill-prod` 紅、營運後台沒有數字，補上後重跑那個 job。
4. 發布後：`drill-prod` 綠，營運後台的頁首沒有示範標示，三款都有這一版的演練。RTP 判定是「樣本不足」屬於預期：演練量不到容許帶要的 10,000 筆有效樣本（SPEC §6.1.1），不為了它加量。

**憑據 90 天到期，到期前一定要整組換發**：重跑第 2 步的第 1 項，再部署一次讓新的憑據生效：30 天內發布過就重跑那次的 `deploy-prod`（秘密變了，平台會換位子），超過 30 天 GitHub 不給重跑，要發一版。過期之後執行中的遊戲不受影響、營運後台顯示「暫停顯示」；之後重啟的遊戲照常收玩家，只有內部監聽不開（D-2026-12-18-Z-01；三款各一個 PR，還沒合併的那款，過期後重啟會起不來）。剩 14 天以內時，排程會在 GitHub 開一張 issue 提醒換發（下面「內部連線憑據的到期提醒」）。

撤回：還原加上這條連線的 PR（兩張表的正式環境那一段、`platform/backoffice/sites/prod.yaml`、進入點與 `drill-prod` 一起），下一次發布回到示範頁。只撤一款時，那款的表列與 `prod.yaml` 的開關同一個 PR 改：`TestSiteStatsLinkMatchesDeploy` 要兩邊一致，只改一邊會紅。

### 和平台的約定

依據是 aws-infra `main` 的 `infra/host/platform/tenant-deploy`（平台的部署腳本）與 `docs/host-platform.md`（「專案的約定」「範本單元」「Cloudflare 代理」）。
#60 時這些只照交接 02 寫成我方假設，測試也只驗我方假設，版面整個對不上平台（`docs/lessons/L-301.md`）；現在每一條都對過平台的程式與文件，能用機器擋的寫進檢查與測試。

| 約定 | 平台的依據 | 我們這邊怎麼守 |
|---|---|---|
| 版面：`quadlet/` 放單元檔；根目錄放 `site.caddy`、`backup.sh`（平台另收 `hourly.sh`，我們沒有）；整包不能有符號連結；`quadlet/` 裡不能有隱藏檔、檔名以 `<專案>-` 或 `<專案>.` 開頭 | tenant-deploy 解包後的檢查；host-platform 「部署包」「命名」兩列 | 選法表 `files.sh` 只收這個版面，封裝工具不收符號連結與隱藏檔；`check.test.sh` 解開 `build.sh` 實際打出的壓縮檔比對版面（測試先替範本副本加上延伸屬性、換 umask 與檔案時間，產生的封裝檔照樣逐位元組相同） |
| 秘密：`Secret=<專案>_<名稱>,type=env,target=<變數>`，或掛成檔案的 `Secret=<專案>_<名稱>,type=mount,uid=65532,gid=65532,mode=0400,target=<檔名>`（ADR-0006 決策 10；只給映像的 USER 讀，podman 預設 0444 是容器裡任何程序都讀得到，#206；平台的單元檢查 `tenant-unit-check` 收 `uid=`、`gid=`、`mode=`；平台照樣同步，推論，第一次部署預備站時驗） | tenant-deploy 第 2 段；host-platform 「秘密」那列 | `lint.sh` 擋其他寫法；掛成檔案的只來自「依環境的設定」 |
| 換版：範本單元 `<專案>-<服務>@.container`，`ContainerName` 與 edge 上的別名（`Network=edge.network:alias=…`）帶 `-%i`，要有 `HealthCmd` 與 `Notify=healthy`；新位子健康才停舊位子；站台檔兩個位子都列 | host-platform 「範本單元：換版不斷線」；tenant-deploy 第 4 段 | `lint.sh`；`site-check.sh`；`site.test.sh` |
| edge-caddy 在 `edge` 網路固定是 `172.30.0.2`，其他容器從 `.128` 起分配 | host-platform 開頭的主機配置 | `MR_TRUSTED_PROXIES` 只寫這個位址，`lint.sh` 擋其他寫法 |
| edge-caddy 的全域設定：`trusted_proxies static <Cloudflare 的網段>`、`client_ip_headers CF-Connecting-IP`，沒開 strict | host-platform 「Cloudflare 代理」 | `site.test.sh` 用同樣形狀的全域設定實跑：前一跳是可信代理（橘色雲）時伺服器收到 `CF-Connecting-IP` 的值；用戶端直連（灰色雲）時偽造的 `CF-Connecting-IP`、`X-Forwarded-For`、`X-Real-IP` 都影響不了伺服器採用的來源位址。另有負面對照：只信任前一跳、不設 `client_ip_headers` 也不開 strict，伺服器收到偽造的 `X-Forwarded-For` 最左值 |
| drop-in：`quadlet/<單元檔>.d/`，資料夾名以專案名稱開頭（範本單元的也收）；drop-in 變了，那個範本單元就換位子 | tenant-deploy 解包後的檢查與第 4 段（比對單元檔「含它的 drop-in 資料夾」） | 範本不產生 drop-in；部署包裡的檔只來自選法表，`files.sh` 不收 `quadlet/` 底下的資料夾 |
| 同一版重新部署什麼都不重啟；單元檔、drop-in 或秘密變了才重啟或換位子 | host-platform 「只重啟需要的」；tenant-deploy 第 4 段 | 重跑時直接再執行一次部署文件（「重跑」一節） |
| 一般單元部署後要是 active | tenant-deploy 第 5 段 | 遷移單元是 oneshot，帶 `RemainAfterExit=yes` |
| 部署時拉每個單元的 `Image=`（主機上已有的不重拉） | tenant-deploy 第 3 段 | 本專案映像寫成「倉庫:標籤@摘要」，資料庫用 Docker Hub 的 `postgres:18.7` |
| 備份：每天 04:17（台北）以 root 執行 `/srv/<專案>/backup.sh`、不帶參數，標準輸出整份上傳 | host-platform 「備份」那列 | `backup.sh` 沒給參數就寫到標準輸出；範本有執行位元，`lint.sh` 只准它有 |
| 主機是 Ubuntu 26.04、podman 5.7：`Notify=healthy`、`StopTimeout=` 照常；逐網路的別名（`Network=x.network:alias=…`）在本機 podman 6.2 的 quadlet 試轉過，5.7 推論相同；`HealthCmd=` 只有「`CMD <程式>`」直接執行，一個元素的 JSON 陣列會交給 `/bin/sh` | host-platform 「為什麼這樣做」；主機模擬器實測（`docs/references.md`） | 範本寫 `HealthCmd=CMD /app/bin/healthcheck`，`lint.sh` 擋其他寫法；整包在主機模擬器部署過（「已知限制」） |

## 推映像與部署（預備：image.yml；正式：release.yml）

預備環境 `arcade-next`：`main` 每次更新（只看會影響映像或部署包的路徑）依序跑四個 job，前一個成功才跑下一個。

| job | 拿 id-token | 做什麼 |
|---|---|---|
| `build-next` | 否 | arm64 機器上原生建 `linux/arm64` 映像（`make -C deploy image`），`deploy/ci/check-image.sh` 查非 root、平台、revision 標籤，存成產物 |
| `push-next` | 是（推映像角色） | 印 OIDC 權杖的 `sub`、`ref`、`job_workflow_ref`（`deploy/ci/oidc-claims.sh`）；登入倉庫；`deploy/ci/push-image.sh` 推 `sha-<7>`，輸出標籤與摘要 |
| `deploy-next` | 是（部署角色） | 用「倉庫:標籤@摘要」產生部署包、用同一組參數重新產生比對（`check.sh`，不同就不上傳），上傳到 `<儲存桶>/arcade-next/bundle.tar.gz`，執行 `TenantDeploy-arcade-next` 等結果（最多 17 分鐘），再查其他租戶健康、主機可用記憶體（安全線暫定 300 MB）與資料碟 /srv 的剩餘空間（安全線 3072 MB），驗收 E7 |
| `l6-next` | 否 | 對預備環境放的每一款跑 `make verify-l6`（網址由 `deploy/ci/services.sh next urls` 產生；驗收 E3） |

正式環境 `arcade`：`release/manifest.json` 的變更合併進 `main` 後由 `release.yml` 跑 `check`、`build-prod`（同 `build-next`，等核准時先建好，產物留 30 天）、
`deploy-prod`（掛 `prod` 環境，擁有者核准後才開始；推映像角色推 `sha-<7>` 與 `vX.Y.Z`，換部署角色後產生部署包、上傳、`TenantDeploy-arcade`、E7）、`l6-prod` 與 `drill-prod`（部署後的演練，驗收 d-backoffice-real BR19）；
`deploy-prod` 成功後 `tag` 打 `vX.Y.Z`（L6 或演練紅了不撤回：tag 記的是「這一版部署上去了」）。
每一版的內容記在根目錄的 `CHANGELOG.md`：上架 PR 同時加一節，日期先寫「未上架」，部署成功後補上。

拿 id-token 的 job 只做要角色的事：跑第三方套件的建置（pnpm、Go 模組）與 Playwright 都在不拿權杖的 job。
角色的信任條件（交接 02）綁 workflow 檔名與 `refs/heads/main`：預備的 `sub` 是 `ref:refs/heads/main`（job 不掛環境），正式的 `sub` 是 `environment:prod` 再加 `ref` 條件。
兩個檔的觸發都不得加 `workflow_call`、`pull_request_target`、`workflow_run`，`release.yml` 也不得加 `workflow_dispatch`。

### 部署文件

依據是 aws-infra `main` 的 `infra/ci-deploy.tf`（照 #41 資安 S1 改）：

- 每個專案一份 SSM 文件 `TenantDeploy-<專案>`，專案名稱寫死在文件裡：預備是 `TenantDeploy-arcade-next`，正式是 `TenantDeploy-arcade`。
  部署角色只能執行自己專案那一份，拿不到別的專案名稱去部署；`deploy/ci/tenant-deploy.sh` 照專案組出文件名，不帶 `--parameters`。
- 文件在部署後印出主機 `/proc/meminfo` 的 `MemAvailable:` 那一行，部署後檢查從這裡讀（部署角色沒有別的管道讀主機記憶體）；
  沒有這一行時部署後檢查判未通過（驗收 E7）。
  資料碟 `/srv` 的剩餘空間也從這裡讀：平台在主機端輸出多印一行 `SrvAvailableMB: <數字>`（aws-infra 的修法，2026-12-24 正式部署時 `/srv` 被舊映像塞滿、所有租戶的資料庫一起掛之後加的），
  低於安全線（workflow 傳入，3072 MB）或值不是整數就判未通過。平台還沒推上這一行、或 workflow 還沒傳安全線時，表上印「未檢查」但不算失敗；
  兩邊都上去之後要拆掉這條退路（`deploy/ci/after-deploy.sh` 檔頭）。部署失敗時文件照樣回報失敗（結束碼照平台的 tenant-deploy），`tenant-deploy.sh` 以結束狀態判斷；
  不是成功時也印主機端的錯誤輸出，平台把失敗原因（例如部署包版面不合）寫在那裡。
- 文件的主機端逾時是 900 秒（`timeoutSeconds`）。`tenant-deploy.sh` 最多等 1020 秒（`DEPLOY_WAIT_SECONDS`）：主機端逾時後狀態才變成 `TimedOut`，等一樣久會把接近逾時的部署誤報成「仍未結束」。

### 重跑

在 GitHub 上對同一個 run 按 Re-run（全部或只重跑失敗的 job）；正式環境重跑要再核准一次。倉庫的標籤不可覆寫，`push-image.sh` 這樣處理：

- 倉庫已有 `sha-<7>`：拉下來確認 revision 標籤等於這次的 commit，是就沿用它的摘要、不重推；不是（短 SHA 撞號）就失敗，請人工處理。
- `vX.Y.Z` 已存在：摘要要和 `sha-<7>` 相同，否則失敗；不存在就補推。
- 查不出標籤在不在（權限、網路）：失敗，不當成「沒有」去推。

部署包每次重新產生、重新上傳。部署文件拿同一個摘要再跑一次，平台判定單元檔與秘密都沒變，什麼都不重啟（「和平台的約定」）。

### 要先有的 repo secrets 與 repo 變數（D-2026-12-08-B-02）

值不寫進檔案，從 aws-infra 套用後的 output 抄（右欄是 output 名稱）。部署識別碼放 repo secrets：步驟標頭把 `env:` 與 `with:` 的值原樣印出、而且印在 `::add-mask::` 生效之前，放 repo 變數就會把含帳號編號的值留在公開的執行紀錄（lessons L-302）；secrets 在標頭與日誌都顯示 `***`。
不用 environment secrets：預備環境的 job 掛上 environment，OIDC 的 sub 會變，aws-infra 的信任條件就不收。
GitHub 只遮蔽秘密的完整值，所以每個部署 job 的第一步 `deploy/ci/deploy-ids.sh` 確認要用的 secrets 都設了（少了就列出名稱、失敗；`TENANT_HEALTH_URLS` 有換行也失敗，部署後檢查只讀第一行），並另外遮蔽倉庫網址裡的登錄位址與 `TENANT_HEALTH_URLS` 裡的單一網址；換身分的 action 另外遮蔽帳號識別碼。
`scripts/check-workflow-secrets.sh` 擋下用 `vars.` 讀這些名稱，以及結尾是 `_ROLE`、`_REPOSITORY`、`_BUCKET`、`_HOST_ID`、`_HEALTH_URLS` 的新名稱。名稱、`secrets`、`vars` 與長效金鑰的寫法都不分大小寫比對：運算式不分大小寫。workflow 裡寫出名單上的長效金鑰名稱就擋，借允許的秘密名稱傳值也一樣（例如小寫的 `aws configure set aws_access_key_id`）；這是比對 workflow 文字的檢查，有寫入權限的人刻意繞開還是擋不住，已知的寫法列在 lessons L-303 的缺口。

repo secrets（Settings → Secrets and variables → Actions → Repository secrets）：

| secret | 內容 | aws-infra 的 output |
|---|---|---|
| `ARCADE_NEXT_PUSH_ROLE` | 預備環境推映像角色的 ARN | `ecr_push_role_arns["arcade-next"]` |
| `ARCADE_NEXT_DEPLOY_ROLE` | 預備環境部署角色的 ARN | `deploy_role_arns["arcade-next"]` |
| `ARCADE_NEXT_REPOSITORY` | 預備環境的倉庫，`<登錄位址>/<名稱>`、不帶標籤；只填名稱時 `push-image.sh` 推之前就擋下 | `ecr_repositories["arcade-next"]` |
| `ARCADE_PUSH_ROLE`、`ARCADE_DEPLOY_ROLE`、`ARCADE_REPOSITORY` | 正式環境的同三項 | 同上三個 output 的 `["arcade"]` |
| `DEPLOY_BUCKET` | 部署包儲存桶 | `deploy_bucket` |
| `DEPLOY_HOST_ID` | 共用主機的執行個體 ID | `host_instance_id` |
| `TENANT_HEALTH_URLS` | 其他租戶的網址，以空白分隔、寫在同一行（部署後逐一 GET，2xx、3xx 算健康）。日誌與摘要只印序號：第 1 個網址是「租戶 1」，照這裡的順序往下數；網址、主機名與 curl 的錯誤訊息都不印 | 不是 output，擁有者自己填 |

repo 變數（同一頁的 Variables）：

| 變數 | 內容 | 來源 |
|---|---|---|
| `AWS_REGION` | 區域（不遮蔽） | aws-infra 的 `region` |
| `ARCADE_NEXT_DEPLOY_ENABLED` | `true` 時 `main` 上的四個 job（建映像、推映像、部署、L6）才跑；其他值或沒設都略過。job 層級的 `if` 讀不到 secrets，所以開關要另用變數 | 擁有者填完預備環境的 secrets 後設 |
| `CI_ENABLED` | `true` 時 PR 上的映像冒煙與部署包檢查才跑（和 ci.yml 共用） | 擁有者 |

正式環境沒有開關變數：上架不該靜默略過。少了 secrets 時 `deploy-prod` 第一步就失敗並列出缺的名稱，不打 tag。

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

- **部署正式環境會停掉預備環境的遊戲伺服器**：平台清掉「部署包裡不再有的單元」時，用 `arcade-*` 找正式環境的單元，連 `arcade-next-*` 一起比對到（aws-infra 的 tenant-deploy 第 7 段，主機模擬器重現過）。
  資料庫不受影響；再部署一次預備環境就回來。反過來不會。要根治得改 aws-infra，或替專案改名。
- 多款遊戲的部署包在同一個主機模擬器部署過（2026-12-09；百家樂、老虎機用搶記憶體的執行檔頂替）：只有搶記憶體 → 三款 → 百家樂故意起不來 → 用略過清單退掉 → 修好再上，
  結果如「一款起不來」那一節。兩款真正的伺服器還沒有，要等遊戲線合併後的第一次部署。
- 本機一行啟動用記憶體儲存：重啟後排行榜與重播都會清空。要接資料庫用部署包。
- 遊戲的內容安全政策只在經過 edge 時才有（#114 P-06），本機一行啟動與 `smoke-local` 直連伺服器沒有。
  L6 只看得到它那一局走過的畫面；沒走到的畫面若有違規，玩家的瀏覽器照樣擋下，但我們收不到回報（沒有 `report-uri`）。
- 換版期間，排空中的舊位子上的玩家若重新整理頁面（不是單純斷線重連），頁面請求會把 cookie 改指到新位子，
  之後的重連就回不到舊位子上的房間。單純斷線重連沿用原本的 cookie，回得去。
- 部署包在 aws-infra 的主機模擬器（`tests/host-sim/run.sh`，aws-infra `main` 的 f8c9980：Ubuntu 26.04、podman 5.7.0、同一份平台腳本與 edge-caddy 映像）實際部署過（2026-12-08，映像是這個分支的 00e1183）：
  第一次部署起資料庫、跑遷移、位子 a 健康後站台設定通過 Caddy 驗證並載入；經 edge-caddy 打 `/memory-rush/healthz`、`readyz`、首頁 200，`/memory-rush` 308，管理路徑與其他路徑 404，根目錄 302；
  同一包再部署，伺服器與資料庫都是原本的容器；只換映像參照時遷移重跑、位子 a 換到 b，期間每 0.1 秒打一次 `/memory-rush/readyz`，93 次全部 200；每日備份上傳 8343 位元組、開頭 `PGDMP` 的檔。
  模擬器抓到一個這裡的檢查沒擋到的錯：podman 把一個元素的 JSON 陣列 `HealthCmd=["/app/bin/healthcheck"]` 當成交給 shell 執行，沒有 shell 的映像永遠不健康、第一次部署就失敗；已改成 `CMD /app/bin/healthcheck` 並由範本檢查 `lint.sh` 擋（`docs/references.md`「podman 5.7 的 `--health-cmd`」）。
  模擬器和正式主機的差別：沒有 ECR（映像先載入再標成假的倉庫位址）、沒有 Cloudflare 與正式憑證（網域用 `arcade-next.localhost`、Caddy 自簽）、秘密是假值；WebSocket 與一整局沒有經 edge-caddy 跑過，要等第一次部署預備環境後的 L6。
- 推映像與部署的 job 只能在 `main` 上驗（角色只信任 `main`）：PR 上只跑得到替身測試（`deploy/ci/ci.test.sh`），第一次真正執行是合併之後。
- 伺服器的版本字串來自 Go 的 VCS 資訊，映像建置時沒有 `.git`，所以 `Welcome.server_build` 是 `dev`；版本看映像的
  `org.opencontainers.image.revision` 標籤。要讓遊戲內也看得到，需要伺服器改讀建置參數（屬 FA 線）。
