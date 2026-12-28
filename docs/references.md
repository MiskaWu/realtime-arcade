# 版本與來源總表

> 查證日：2026-12-05 起，個別列另標日期（台灣）；§4、§5 標「2026-12-08」的列為 G0 治理線補查。本檔是全專案「版本號與外部事實」的唯一來源；其他文件只連到這裡，不重抄版本號。
> 升級任何工具時先改本檔，再改設定檔（見 [CONSTITUTION.md](../CONSTITUTION.md) 第 9 條）。

查證方式代號：

- **R** = 直接查套件登錄（npm registry / PyPI 的 `latest` 與發佈時間）
- **D** = 讀官方文件或官方發佈頁（含網頁擷取摘要；其中已另標「未抽驗」者，只看過摘要）
- **P** = 只在 pkg.go.dev 版本頁看到，頁面同時顯示「非此模組最新版」警示，視為**部分查證**，D1 以 `go list -m -versions` 再確認
- **X** = 未查證（見 §6）

## 1. 後端（Go）

| 項目 | 採用版本 | 發佈日 | 查證 | 來源 |
|---|---|---|---|---|
| Go | 1.27.5 | 2026-12-04 | D | <https://go.dev/doc/devel/release> |
| golangci-lint | v2.15.0 | 2026-10-16 | D | <https://golangci-lint.run/docs/product/changelog/>（v2.13.0 起支援 go1.27） |
| github.com/coder/websocket | v1.8.15 | 06-15（頁面未標年，pkg.go.dev 標 2026） | D | <https://github.com/coder/websocket/releases> |
| github.com/jackc/pgx/v5 | v5.13.0 | 2026-11-11 | R | <https://pkg.go.dev/github.com/jackc/pgx/v5>（README：支援 Go 1.25+、PostgreSQL 14+）；2026-12-05 以 `go list -m -json` 確認發佈時間 |
| github.com/prometheus/client_golang | v1.25.0 | 2026-10-08 | R | `go list -m -json github.com/prometheus/client_golang@latest`（proxy.golang.org）；管理埠 `/metrics` 用官方用戶端 |
| go.yaml.in/yaml/v3 | v3.0.6 | 2026-10-13 | R | `go list -m -json go.yaml.in/yaml/v3@v3.0.6`（proxy.golang.org）；老虎機的款式資料檔（games/slots/docs/spec/engine.md §3）。模組圖原本就經 prometheus/common 帶著 v3.0.5；v4.0.0 在 2026-11-04 才發佈，先用 v3 |
| google.golang.org/protobuf | v1.36.12 | 2026-08-10 | R | `go list -m -json google.golang.org/protobuf@v1.36.12`（proxy.golang.org）；Go 產生碼的執行期與 `protoc-gen-go`，版本隨 `make proto` 的產生器 |
| sqlc | v1.31.1 | 2026-04-22 | D | <https://github.com/sqlc-dev/sqlc/releases> |
| goose（遷移） | v3.29.0 | 10-11 | D | <https://github.com/pressly/goose/releases>（v3.28.0 起最低 Go 1.26） |
| gofumpt | v0.12.0 | 2026-09-07 | P | <https://pkg.go.dev/mvdan.cc/gofumpt> |
| staticcheck（honnef.co/go/tools） | v0.8.2 | 2026-10-12 | P | <https://pkg.go.dev/honnef.co/go/tools/cmd/staticcheck> |
| govulncheck（golang.org/x/vuln） | v1.10.0 | 2026-11-17 | P | <https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck> |
| PostgreSQL | 18.x（18.7） | — | D | <https://www.postgresql.org/support/versioning/>（19.0 於 2026-11-19 才發佈，本專案先用 18） |

### PostgreSQL 18 中本專案直接依賴的事實（2026-12-08 查，D；`docs/adr/0004-bet-lifecycle-and-completeness.md` 草稿的落庫水位機制引用，該 ADR 未採納前不是現況）

- `SELECT … FOR SHARE` 取的共享列鎖會擋住其他交易對同一列的 `UPDATE`，`UPDATE` 等到持有者的交易結束（列鎖衝突表：`FOR SHARE` 與 `FOR NO KEY UPDATE`、`FOR UPDATE` 互斥）。<https://www.postgresql.org/docs/18/explicit-locking.html> 13.3.2
- REPEATABLE READ 的快照在交易的第一個非交易控制陳述式開始時取得；對快照之後被並行交易**更新或刪除**並提交的列做 `UPDATE` 或 `SELECT … FOR UPDATE/SHARE`，交易以「could not serialize access due to concurrent update」回滾，對方只鎖不改則不報錯。<https://www.postgresql.org/docs/18/transaction-iso.html> 13.2.2
- READ COMMITTED 下，`SELECT … FOR SHARE` 遇到正被更新的列會等對方結束，對方提交時用更新後的版本**重新評估 `WHERE`**：仍符合才鎖住並回傳更新後的版本，不符合就跳過、不回傳（同頁 13.2.1 的原文與 `DELETE` 例子）。所以守門要把「查不到自己的登記列」當成拒絕。同頁 13.2.1
- `lock_timeout`：任何陳述式等鎖超過設定值就中止，明寫涵蓋列鎖與隱含取得的鎖，每次取鎖分開計時，只在等鎖時觸發。<https://www.postgresql.org/docs/18/runtime-config-client.html>。`SET LOCAL` 對執行期設定只在目前交易內生效，<https://www.postgresql.org/docs/18/sql-set.html>；兩頁都沒有點名「`SET LOCAL lock_timeout`」，這個組合是從通則推的【推論】。逾時報哪個錯誤碼，官方文件沒有寫；錯誤碼表有 `55P03 lock_not_available`，但沒寫和 `lock_timeout` 的關係，實作時以實測為準。
- `idle_in_transaction_session_timeout`：連線在開著的交易裡閒置（等用戶端送查詢）超過設定值，資料庫就結束那條連線；文件說用途是不讓閒置的連線佔著鎖太久（runtime-config-client，同頁）。結束連線時交易回滾、鎖放掉，文件沒有逐字寫出，是從「結束連線」推的【推論】；能不能用 `SET` 逐連線設定，文件沒有點名這個參數（`SET` 頁只寫多數執行期設定可以），實作時實測。
- 搶記憶體的完整界線（`games/memory-rush/RULES.md`「營運統計」，2026-12-11）照本節的事實實作，是 ADR-0004 草稿機制在單一遊戲裡的版本；`idle_in_transaction_session_timeout` 用連線參數逐連線設定（L3 的 `TestPoolSetsIdleInTransactionTimeout` 實測連線讀得到 30s），L3 的 `TestCompleteUntilWriteStalledInsideGuard` 實測了守門的共享鎖擋住標成下線、等鎖逾時只讓界線停住。
- 等鎖的公平性：官方文件只寫「沒有死結就會一直等」（13.3），沒有寫等待者的順序。持續有新的 `FOR SHARE` 時，排隊中的 `UPDATE` 可能一直拿不到鎖【推論】；規格靠 `lock_timeout` 接住，只讓界線停住。13.3.4 建議交易對同一個物件第一次就取最嚴的鎖，否則可能死結，所以規格不在持有共享鎖的交易裡更新同一列。<https://www.postgresql.org/docs/18/explicit-locking.html>


### pgx v5.13.0 限制資料庫驗證方式（2026-12-10 查，D：讀模組原始碼與 CHANGELOG；搶記憶體連資料庫只走 SCRAM 的依據）

- `require_auth`（`pgconn.Config.RequireAuth`）限制伺服器可以用哪些驗證方式，對應 libpq 的同名參數，v5.10.0 加入。值是逗號分隔的方式名稱（`password`、`md5`、`gss`、`sspi`、`scram-sha-256`、`oauth`、`none`），每項開頭加 `!` 表示禁止清單；空字串是全收。來源可以是連線字串的 `require_auth` 或環境變數 `PGREQUIREAUTH`。`pgconn/config.go`；<https://pkg.go.dev/github.com/jackc/pgx/v5/pgconn>
- 擋在哪一步：送出啟動訊息之後的驗證迴圈裡，收到 AuthenticationCleartextPassword 或 AuthenticationMD5Password 時先檢查 `require_auth`，不符就關線、回「require_auth check failed」，密碼訊息還沒送出。收到 AuthenticationOk 而用戶端沒完成要求的驗證時也拒絕。每次連線都重新解析 `Config.RequireAuth`，所以 `ParseConfig` 之後直接改欄位也生效。`pgconn/pgconn.go` 的 `connectOne`（同處註解）。2026-12-10 用假的 PostgreSQL 實測：明文、MD5、不驗證直接放行三種都在送出任何位元組前中止（`games/memory-rush/internal/store/postgres_auth_test.go`）。
- v5.9.0 到 v5.11.0 有繞過：冒名的伺服器跳過驗證直接回 AuthenticationOk 時照收（[GHSA-95fj-3fxw-g62g](https://github.com/jackc/pgx/security/advisories/GHSA-95fj-3fxw-g62g)，高風險），v5.12.0 修正。<https://github.com/jackc/pgx/blob/master/CHANGELOG.md> 5.12.0、5.10.0 兩節。主模組與 `tools/go.mod`（映像裡的遷移工具 goose 用它建）都用 v5.13.0，`scripts/check-versions.sh` 兩份都對這一列。
- 遷移工具也要限制（2026-12-11 查，D：本機用假的 PostgreSQL 實測）：goose v3.29.0 的 postgres 驅動是 pgx 的 `stdlib`，連線字串沒寫 `require_auth` 時讀 `PGREQUIREAUTH`。沒設時，對方要求明文密碼就照送原文、要求 MD5 就送雜湊、不驗證直接放行就送出查詢；設成 `scram-sha-256` 後三種都在送出任何位元組之前中止。pgx v5.11.0 與 v5.13.0 這三種結果相同；上一條公告的繞過這次沒重現，推論是要別的回應順序，所以兩邊照樣升版。所以部署包裡拿資料庫連線字串的容器都設這個變數（`deploy/bundle/check.sh` 擋沒設或放寬的）。
- 官方文件把 `sslmode=verify-full`、`channel_binding=require`、`require_auth=scram-sha-256` 並列為走不信任網路時要設的三個參數（`pgconn/doc.go` 的 Security 段）。部署包的資料庫沒有設 TLS，所以目前只用得上第三個。
- 確認一條連線用了哪種驗證：PostgreSQL 16 起的 `SYSTEM_USER` 回「驗證方式:身分」，沒經過驗證（例如 trust）時是 NULL。<https://www.postgresql.org/docs/18/functions-info.html>；2026-12-10 對 `make db-up` 的 postgres:18.7 實測回 `scram-sha-256:` 開頭（`postgres_auth_integration_test.go`）。

### Go 1.27 中本專案直接依賴的事實（來源：<https://go.dev/doc/go1.27>）

- `goroutineleak` profile 已正式可用（1.26 為實驗），端點 `/debug/pprof/goroutineleak`；`goroutineleakprofile` 實驗旗標已刪除。偵測以可達性為基礎，經由全域變數可達的阻塞可能漏報。
- `testing/synctest` 新增 `Sleep`（= `time.Sleep` + `synctest.Wait`）。
- `net/http/httptest.NewTestServer(t, handler)`：預設使用記憶體內網路，官方文件註明適用於 `testing/synctest`。
- `asynctimerchan` 已移除：`time` 建立的 channel 一律無緩衝。
- `encoding/json` 改由 v2 實作支撐，預設拒絕無效 UTF-8 與重複鍵。
- `go vet` 的 printf 檢查會抓「以 `%w` 包裝指向 error 型別的指標」。
- 語言：支援泛型方法。

### `testing/synctest` 的限制（來源：<https://pkg.go.dev/testing/synctest>）

- 互斥鎖、真實網路 I/O、系統呼叫**不算**「持久阻塞」，會讓 bubble 無法前進假時鐘。
- bubble 內不可呼叫 `T.Run`、`T.Parallel`、`T.Deadline`。
- 假時鐘從 2000-01-01 00:00 UTC 起算。
- 2026-12-05 實測：`coder/websocket` 在 `httptest.NewTestServer` 的記憶體網路＋bubble 內能握手與收發（`games/memory-rush/internal/app/round_integration_test.go`，四個用戶端打完 1800 tick，`-race` 下約 1.3 秒）。記憶體網路的連線緩衝預設無上限，要模擬對端不讀，得對底層連線呼叫 `SetReadBufferSize`。

## 2. 前端（H5）

| 項目 | 採用版本 | 發佈日 | 查證 | 來源／備註 |
|---|---|---|---|---|
| Node.js | 24 LTS（v24.23.0 “Krypton”） | — | D | <https://nodejs.org/en/about/previous-releases>（最新 LTS 為 v26.14.0 “Lithium”；取 24 求穩） |
| pnpm | 12.26.0 | — | R | npm registry |
| TypeScript（原生版，`tsc`） | 7.0.2 | 2026-07-08 | R + D | <https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/> |
| TypeScript（JS 版，供 lint 用 API） | 6.0.x（`@typescript/typescript6` 6.0.2，指令 `tsc6`） | — | R + D | 同上；7.0 不含編譯器 API |
| typescript-eslint | 8.74.0 | 2026-11-23 | R + D | 支援 TypeScript `>=4.8.4 <6.1.0`、ESLint `^8.57 \|\| ^9 \|\| ^10`：<https://typescript-eslint.io/users/dependency-versions> |
| ESLint | 10.16.0 | 2026-11-27 | R | npm registry |
| @eslint/js | 10.0.1 | 2026-02-06 | R | npm registry（ESLint 官方的 `recommended` 規則集） |
| @eslint-community/eslint-plugin-eslint-comments | 4.8.1 | 2026-09-12 | R | npm registry（豁免註解必須寫理由，見 [static-analysis.md](static-analysis.md)） |
| Prettier | 3.10.2 | 2026-12-03 | R | npm registry（替代：Biome 2.6.10） |
| Vite | 8.4.1 | 2026-12-02 | R | npm registry；Vite 8 改用 Rolldown：<https://vite.dev/blog/announcing-vite8> |
| PixiJS | 8.23.0 | 2026-11-11 | R | npm registry（GitHub 發佈頁查到 8.22.0，2026-10-01） |
| @bufbuild/protobuf、protoc-gen-es | 2.17.0 | 2026-11-05 | R | npm registry |
| Vitest | 5.1.2 | 2026-11-25 | R | 需 Node `^22.12 \|\| ^24 \|\| >=26` |
| @playwright/test | 1.65.2 | 2026-12-01 | R | npm registry |
| dependency-cruiser | 18.9.0 | 2026-11-22 | R | npm registry |
| fast-check | 4.11.0 | — | R | npm registry |
| knip | 6.51.1 | — | R | npm registry |
| @noble/hashes | 2.4.0 | — | R | npm registry（驗牌用同步 SHA-256） |
| @assetpack/core | 1.7.0 | — | R | npm registry（圖集打包） |

### PixiJS v8 效能事實（來源：<https://pixijs.com/8.x/guides/concepts/performance-tips>）

- 精靈可跨最多 16 張貼圖合批（依硬體）；不同 blend mode 或物件類型交錯會打斷批次。
- 以 spritesheet 減少貼圖總數；`@0.5x` 後綴的半解析度圖集會被自動放大。
- `Graphics` 不頻繁改動時最快；約 100 點以下會合批；數百個複雜 `Graphics` 應改成貼圖精靈。
- 文字每次變更都會重畫並重新上傳 GPU；頻繁變動的文字用 `BitmapText`。
- 遮罩成本：軸對齊矩形（scissor）< `Graphics`（stencil）< 精靈遮罩（濾鏡）。
- 濾鏡昂貴；無互動子物件的容器設 `interactiveChildren = false`；culling 預設關閉，CPU 受限時反而變慢。
- `ParticleContainer`／`Particle`：無子物件、無事件、無濾鏡；官方標示 API「穩定但實驗性」（<https://pixijs.com/8.x/guides/components/scene-objects/particle-container>）。
- `Ticker`：`deltaTime` 受 `speed` 影響、`deltaMS` 為真實毫秒；`minFPS` 限制單幀最大時間步（<https://pixijs.com/8.x/guides/components/ticker>）。

### 前端實作時以本機套件確認的事實（2026-12-05，讀 `games/memory-rush/web/node_modules` 的型別定義或實跑）

- Vite 8.4.1：分塊用 `build.rolldownOptions.output.codeSplitting.groups`（`{ name, test }`，`test` 為比對模組路徑的正規式）；pixi 分塊未壓縮約 582 KB，超過預設 500 KB 警告門檻，`chunkSizeWarningLimit` 設 650（正式預算仍由 gzip 量）。
- @noble/hashes 2.4.0：同步 SHA-256 由 `@noble/hashes/sha2.js` 匯出 `sha256`（2.x 的子路徑要帶 `.js`）。
- @bufbuild/protobuf 2.17.0：`toBinary` 回傳 `Uint8Array<ArrayBuffer>`；TypeScript 7 的 DOM lib 中 `WebSocket.send` 不接受 `Uint8Array<ArrayBufferLike>`，上行編碼函式因此宣告回傳 `Uint8Array<ArrayBuffer>`。
- PixiJS 8.23.0：`Application.init({ resizeTo })` 接受 `HTMLElement`；`renderer.resolution` 有 setter（低階裝置降解析度）；`Ticker.minFPS` 可設。
- PixiJS 8.23.0 與內容安全政策（2026-12-10 X 線，#114 P-06）：預設用 `Function(…)` 產生著色器與統一變數的同步程式，`AbstractRenderer._unsafeEvalCheck`、`UboSystem._systemCheck` 先試一次 eval；
  政策不放行 eval 時啟動丟「Current environment does not allow unsafe-eval」（實跑：強制的 `default-src 'self'` 下搶記憶體顯示啟動失敗，瀏覽器回報 `script-src` 擋了 eval）。
  載入 `pixi.js/unsafe-eval`（套件 exports 的子路徑，`sideEffects` 有列 `./lib/unsafe-eval/init.*`，不會被打包丟掉）把這兩個檢查換成空的、同步程式換成不用 eval 的實作；
  打包後的檔案看得到 `_unsafeEvalCheck(){}`、`_systemCheck(){}`（改之前沒有）。
- 內容安全政策的 `'self'` 與 WebSocket：CSP Level 3 規定 `'self'` 也涵蓋同主機的 `ws:`／`wss:`；較舊的瀏覽器不認，所以遊戲的 `connect-src` 另外明寫 `wss://<網域>`（推論，依規格的「`'self'` 比對」一節；沒逐一實測舊瀏覽器）。
- @playwright/test 1.65.2：裝置描述檔有 `iPhone 15 landscape`、`Pixel 7 landscape`（iPhone 預設 WebKit，本專案以 `browserName: 'chromium'` 覆寫）；`playwright install chromium` 下載 `chromium_headless_shell-1255`（Chrome Headless Shell 159.0.8154.6）到 `~/.cache/ms-playwright`。
- @playwright/test 1.65.2 + Chromium：`context.setOffline(true)` 會中斷既有 WebSocket 的收送（實跑：3 秒內 tick 停住、看門狗觸發重連，恢復後重連成功）。
- @playwright/test 1.65.2：`--update-snapshots` 不帶值時只重寫差異超過門檻的基準圖；改動小於 `maxDiffPixelRatio` 時要用 `--update-snapshots=all`（實跑觀察）。

## 3. 協定

| 項目 | 採用版本 | 查證 | 來源／備註 |
|---|---|---|---|
| buf CLI | 1.76.0 | R | npm `@bufbuild/buf`；本 repo 的 proto 草案已用此版本實跑 `buf lint`、`buf build`、`buf format -d` 通過 |
| buf.yaml / buf.gen.yaml | v2 格式 | D | <https://buf.build/docs/configuration/v2/buf-yaml/>、<https://buf.build/docs/configuration/v2/buf-gen-yaml/>（lint 預設類別 `STANDARD`、breaking 預設 `FILE`） |
| protoc-gen-es 選項 | `target=ts`、`import_extension`（預設 `none`）、`json_types` 等 | D | <https://github.com/bufbuild/protobuf-es/blob/main/packages/protoc-gen-es/README.md> |
| buf 遠端 Python 外掛 | `buf.build/protocolbuffers/python:v33.2`、`pyi:v33.2`（產生碼標 `Protobuf Python Version: 6.33.2`） | R | `make proto` 實跑可用；產生碼在 protobuf 執行期 7.36.2 下可載入並序列化（2026-12-05 實測：`uv run --with protobuf==7.36.2` 匯入四個 `_pb2` 模組；`python -m memoryrush_bot --count 2 --assert-commit` 對本機伺服器打完一局，種子承諾相符、零拒絕） |

## 4. 工具鏈與 CI

| 項目 | 採用版本 | 查證 | 來源 |
|---|---|---|---|
| lefthook | 2.2.4 | R + D | npm registry；`jobs` 語法：<https://lefthook.dev/configuration/jobs.html> |
| pre-commit（未採用，僅比較） | 4.7.0 | R | PyPI |
| actions/checkout | v7.0.1（`3d3c42e5aac5ba805825da76410c181273ba90b1`） | D | <https://github.com/actions/checkout/releases> |
| actions/setup-go | v7.1.0（`d8cbb8045d7f43706b9177cceb36c1f91a6644d5`） | D | <https://github.com/actions/setup-go/releases> |
| actions/setup-node | v7.2.0（`8fccf151e3ba8038c300f83b40c8fd1e94f9c5ce`） | D | <https://github.com/actions/setup-node/releases> |
| actions/upload-artifact | v7.0.2（`cf430e030ddbb5b0abf93d22962f4752f3646cd9`） | D | <https://github.com/actions/upload-artifact/releases> |
| pnpm/action-setup | v6.1.1（`73e46992e05b19abd31f2f3c20e0e7370d762115`）；`package_json_file` 指向根目錄的 `package.json`（`packageManager` 在那裡） | D | <https://github.com/pnpm/action-setup/releases> |
| astral-sh/setup-uv | v10.4.2（`36300bab3f61b84e19f32b6bd26b7897f3c7e951`）；`working-directory` 讀 `games/memory-rush/bots/python` 的 `.python-version` | D | <https://github.com/astral-sh/setup-uv/releases> |
| actions/download-artifact | v8.0.2（`9000827ccba6bdab643e8b6fd33ac0654aef8333`，lightweight tag）；`path` 底下每個產物一個子目錄 | D（2026-12-08） | <https://github.com/actions/download-artifact/releases> |
| anthropics/claude-code-action | v1.0.296（`d305b0f28abc435c6c13fb5a49abec683fbfc74f`；annotated tag 物件 `74da8f1782ddf3949a4eb4625ff24645878bae2d` 解到這個 commit；移動 tag `v1` 當時指向同一個 commit）；只用官方 action，不用任何分支或包裝 | D（2026-12-08，`gh api repos/anthropics/claude-code-action/git/ref/tags/v1.0.296` 與 `git/tags/<物件>`） | <https://github.com/anthropics/claude-code-action/releases> |
| gitleaks | 8.30.1（tag commit `83d9cd684c87d95d656c1458ef04895a7f1cbd8e`）；模組 `github.com/zricethezav/gitleaks/v8`，獨立模組 `tools/gitleaks/go.mod`（`go tool` 實跑 2026-12-08）；專案說明已功能完備，之後只做安全修補 | D + R（2026-12-08） | <https://github.com/gitleaks/gitleaks/releases>；設定 `[extend] useDefault = true` 與 `[[allowlists]]`：<https://github.com/gitleaks/gitleaks#configuration> |
| buf breaking 的基準 | `--against '.git#ref=refs/remotes/origin/main'`：2026-12-08 實測，暫改一個欄位編號後結束碼 100 並指出被刪的欄位；舊寫法 `branch=main` 在 CI 的 checkout 找不到本地 main 而整段略過 | R（實跑） | <https://buf.build/docs/reference/inputs/#git> |
| actionlint | 1.7.12 | D + R | <https://github.com/rhysd/actionlint/releases>；獨立模組 `tools/actionlint/go.mod`（放進 `tools/go.mod` 會因 YAML 依賴衝突編不過，2026-12-05 實測） |
| shellcheck | 0.11.0（PyPI 套件 `shellcheck-py==0.11.0.1`，第四段是打包版次） | R（2026-12-08 實跑 `--version`） | <https://pypi.org/project/shellcheck-py/>；actionlint 以 `-shellcheck=scripts/shellcheck.sh` 呼叫，經 `uv tool run` 取用、不落地安裝。PATH 上沒有 shellcheck 時 actionlint 會安靜略過這項（lessons L-021） |
| yq | 4.54.3（mikefarah/yq，模組 `github.com/mikefarah/yq/v4`） | R（2026-12-08 實跑 `go tool yq --version`） | <https://github.com/mikefarah/yq/releases>；獨立模組 `tools/yq/go.mod`，經 `scripts/lib/yq-json.sh` 以 `go -C tools/yq tool yq` 呼叫，只拿 stdout 當 JSON：乾淨機器第一次執行會在 stderr 印下載訊息（lessons L-024），`make setup-ci` 先下載模組。實測會解碼雙引號字串的 `\x61` 跳脫、`explode(.)` 展開錨點、`on` 鍵維持字串；重複的鍵會照原樣輸出兩次（所以檢查比對 JSON 文字，不只看 jq 的結果）。審查 workflow 一律用基準分支的這份解析 PR 的 workflow（lessons L-022） |
| openssl | 本機 4.1.0（`/opt/homebrew/bin/openssl`）；CI 的 ubuntu-24.04 映像內建 3.0.x，不另外安裝 | R（2026-12-10 本機實跑；3.0.13 在 `docker.io/library/ubuntu:24.04` 容器實跑 `scripts/svc-certs.test.sh`，18 項全過） | `scripts/svc-certs.sh` 產內部連線憑證（ADR-0006 決策 10），`scripts/svc-certs.test.sh` 與 `platform/svclink` 的 `TestLoadScriptBundles` 用它。只讀腳本自己寫的 `-config`，系統的 openssl.cnf 不影響產出；macOS 內建的 `/usr/bin/openssl` 是 LibreSSL，沒有實測 |
| GitHub Actions 的預設 shell | 沒寫 `shell` 時 Linux 跑 `bash -e {0}`（不帶 pipefail）；寫 `shell: bash` 時跑 `bash --noprofile --norc -eo pipefail {0}`。workflow 頂層 `defaults.run.shell` 套到所有 job，job 層的 `defaults` 會覆寫它；`defaults` 不能用運算式。本機實測 `bash -e` 下 `false \| tee` 結束碼 0、加 `-o pipefail` 後為 1（lessons L-023） | D + R（2026-12-08） | <https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax> |
| GitHub Actions：略過的工作 | 略過的工作回報「Success」，就算是必要檢查也不擋合併（官方原文）。依賴的工作失敗時，後面的工作預設被略過；那頁沒有直接寫「因為依賴失敗而略過」也回報 Success，這裡當成同一條規則（推論）。所以 `ci.yml` 的 `l0-static`（必要檢查）帶 `!cancelled()`，最後一步讀 `needs.gate.result`（#114 P-21） | D（2026-12-24） | <https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-jobs-with-conditions> |
| GitHub Actions：`pull_request` 的 `edited`、`push` 的 `before` | 沒寫 `types` 時 `pull_request` 只在 `opened`、`synchronize`、`reopened` 觸發；`edited` 是改標題、說明或基準分支（webhook 頁，只看過摘要、未抽驗）；`push` 的 payload 一定有 `before`（推送前 ref 指向的 commit） | D（2026-12-24） | <https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows>；<https://docs.github.com/en/webhooks/webhook-events-and-payloads> |
| golangci-lint 設定 | `.golangci.yml` 通過 `golangci-lint config verify`（v2.15.0，2026-12-05 實跑） | R | 取代原本的 golangci-lint-action：CI 改跑 `make lint-go`，版本只鎖在 `tools/go.mod` |
| Python bot：protobuf / websockets | 7.36.2 / 17.4 | R | PyPI（需 Python ≥ 3.11） |
| ruff / pytest | 0.17.6 / 9.2.0 | R | PyPI |
| 閃光量測（`tools/flash`）：numpy / pillow | 2.3.5 / 12.0.0（和 `art/tools` 同版；需 Python ≥ 3.13） | R（2026-12-24 `uv lock` 從 PyPI 解出） | PyPI；ruff、pytest 同上一列 |
| Chrome 的畫面串流（閃光錄影） | `Page.startScreencast` 每畫一幀送一次 `Page.screencastFrame`，要回 `Page.screencastFrameAck` 才送下一幀；`metadata.timestamp` 是秒，和頁面裡的 `(performance.timeOrigin + performance.now()) / 1000` 同一個時鐘 | R（2026-12-24 本機實錄：三種尺寸各約每秒 45 幀；第一幀和頁面記下的按旋轉時刻相差不到 0.05 秒，換成別的時鐘會差到以年計） | <https://chromedevtools.github.io/devtools-protocol/tot/Page/#method-startScreencast>；`games/slots/web/e2e/staging/flash-record.spec.ts` |
| anthropics/claude-code-action（GitHub Actions 整合） | 訂閱權杖的輸入名稱是 `claude_code_oauth_token`（對應 secret `CLAUDE_CODE_OAUTH_TOKEN`，用 `claude setup-token` 產生）；範例 job 帶 `id-token: write`；`claude_args` 可傳 `--max-turns`。2026-12-08 查證。另讀一次抽驗的只有「權杖輸入名稱」與「`id-token: write`」兩點；`claude_args` 傳 `--max-turns` 與 secret 產生方式未抽驗 | D | <https://code.claude.com/docs/en/github-actions> |
| GitHub rulesets | 有「合併前必須通過 status checks」的規則，可限定只接受特定 GitHub App 的檢查。只查證 rulesets，沒查舊制分支保護。2026-12-08（網頁擷取摘要，未抽驗） | D | <https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets> |
| GitHub auto-merge | 需先在 repo 啟用；PR 要處於尚不能立即合併的狀態才會出現選項；操作者需 write 權限；可選 squash。2026-12-08（網頁擷取摘要，未抽驗） | D | <https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/automatically-merging-a-pull-request> |
| GitHub deployment environments | 必要審核者最多 6 位人員或團隊，一位核准即可；核准前 job 不會執行；另有可選的禁止自己核准自己的 run。2026-12-08，並另讀一次抽驗 | D | <https://docs.github.com/en/actions/managing-workflow-runs-and-deployments/managing-deployments/managing-environments-for-deployment> |
| buf breaking | 將目前 schema 與較早版本比對；基準以 `--against` 指定，可指到 git 分支，例如 `--against '.git#branch=main'`（shell 中要加引號）。2026-12-08，並另讀一次抽驗 | D | <https://buf.build/docs/breaking/> |
| Playwright 影片與 trace | 設定項 `use.video`、`use.trace`，可選 `on`、`off`、`retain-on-failure` 等。2026-12-08（網頁擷取摘要，未抽驗） | D | <https://playwright.dev/docs/test-use-options> |
| Playwright 無障礙測試 | 官方頁面的範例依賴 `@axe-core/playwright` 的 `AxeBuilder`。2026-12-08（網頁擷取摘要，未抽驗） | D | <https://playwright.dev/docs/accessibility-testing> |
| GitHub OIDC 與 AWS | OIDC 讓 workflow 存取 AWS 時不必把 AWS 憑證存成長效的 GitHub secrets；頁面點名 `aws-actions/configure-aws-credentials`。2026-12-08（網頁擷取摘要，未抽驗） | D | <https://docs.github.com/en/actions/security-for-github-actions/security-hardening-your-deployments/configuring-openid-connect-in-amazon-web-services> |
| `GITHUB_TOKEN` 觸發的事件不建立新的 run（原 §6 第 12 項） | 用 `GITHUB_TOKEN` 觸發的事件不會建立新的 workflow run；例外是 `workflow_dispatch`、`repository_dispatch`，以及 `pull_request` 的部分類型會排進待核准；要觸發就改用 GitHub App 安裝權杖或個人存取權杖。文件的例子是推送，沒逐字提到 tag，但 tag 推送也是 `push` 事件【推論】。上架 workflow（`.github/workflows/release.yml`）依此把正式部署放在同一個 workflow 內，tag 只是紀錄。2026-12-08（網頁擷取摘要） | D | <https://docs.github.com/en/actions/concepts/security/github_token>、<https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow> |
| GitHub OIDC 的 `sub` 在掛環境時的格式 | job 引用環境時，`sub` 是 `repo:<owner>/<repo>:environment:<名稱>`，不含 ref；不掛環境時才是 `…:ref:refs/heads/<分支>` 或 `…:ref:refs/tags/<tag>`；`pull_request` 是 `…:pull_request`。2026-07-15 以後建立的 repo 預設改用不可變格式 `repo:<owner>@<owner-id>/<repo>@<repo-id>:…`；掛環境時的不可變寫法是照 ref 範例推的【推論】。2026-12-08（網頁擷取摘要） | D | <https://docs.github.com/en/actions/reference/security/oidc> |
| GitHub OIDC 的 `job_workflow_ref`、`ref`、`environment` claim | `job_workflow_ref` 官方只寫「用可重用 workflow 時，是被呼叫的 workflow 的 ref 路徑」；`ref` 是觸發 run 的 git ref；`environment` 是 job 用的環境名稱。一般（非可重用）workflow 的 `job_workflow_ref` 是自己的檔加觸發的 ref、掛環境時 `@` 後面仍是 ref【推論：官方沒寫，依據是 aws-infra 現行角色拿非可重用 workflow 比對這個 claim；docs/handoff/02 驗收第 5 項要求第一次 run 印出實際值】。2026-12-08（網頁擷取摘要） | D | <https://docs.github.com/en/actions/reference/security/oidc>、<https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-with-reusable-workflows> |
| AWS IAM 的 GitHub OIDC 條件鍵 | `token.actions.githubusercontent.com:` 後可接 `sub`、`aud`，以及 GitHub 專屬的 `actor`、`actor_id`、`job_workflow_ref`、`repository`、`repository_id`、`repository_owner_id`、`workflow`、`ref`、`environment`、`enterprise_id`；沒有 `workflow_ref`。條件裡放了 `environment` 時，workflow 必須設定環境。2026-12-08（網頁擷取摘要） | D | <https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_iam-condition-keys.html>（Available keys for AWS OIDC federation，GitHub 分頁） |
| GitHub 環境的部署分支限制與禁止自己核准 | 「Deployment branches and tags」選「Selected branches and tags」後，只有符合名稱樣式的分支或 tag 能部署到該環境（比對 run 的 `GITHUB_REF`）；開了「Prevent self-reviews」時，發起部署的人不能核准該部署。2026-12-08（網頁擷取摘要） | D | <https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments> |
| 部署映像：Go 建置層 | `docker.io/library/golang:1.27.5`，釘多平台索引的摘要 `sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb`（含 linux/amd64、linux/arm64/v8）（`Dockerfile` 的 `GO_IMAGE`；版本同本檔的 Go，`check-versions` 比對 Dockerfile 與 `image.yml` 的 `GO_VERSION`，並要求摘要登記在本檔） | R（協調線，2026-12-15 查 Docker Hub 登錄的 1.27.5 索引，摘要與自算的 SHA-256 相符；本機未實建，由 CI 的映像工作建） | <https://hub.docker.com/_/golang> |
| 部署映像：前端建置層 | `docker.io/library/node:24.23.0-slim`，摘要 `sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f`（含 linux/amd64、linux/arm64/v8）（`NODE_IMAGE`；版本同本檔的 Node.js，`check-versions` 比對 Dockerfile 與 `image.yml` 的 `NODE_VERSION`）。內附 corepack 0.36.0，pnpm 由 `corepack enable` 照根目錄 `packageManager` 取得並核對 sha512（2026-12-08 實跑）。Node.js v25 起不再隨附 corepack，升到 25 以上要改裝法 | R + D（B 線，2026-12-08；corepack 頁為網頁擷取摘要） | <https://hub.docker.com/_/node>；<https://nodejs.org/docs/latest-v24.x/api/corepack.html> |
| 部署映像：執行層 | `gcr.io/distroless/static-debian13:nonroot`，摘要 `sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5`（含 linux/amd64、linux/arm64/v8）（`RUNTIME_IMAGE`）：沒有 shell，以 65532:65532 執行。2026-12-08 實測建出的映像使用者 `65532:65532`、`linux/arm64`、36.4 MB | R（B 線，實建後 `podman image inspect`） | <https://github.com/GoogleContainerTools/distroless> |
| podman build（buildah）的快取與 `ARG` | 用 `ARG` 值組成的 `LABEL` 這一步會命中快取、沿用上一次的值；`RUN` 會隨 `ARG` 值改變重跑。所以映像的 `org.opencontainers.image.revision` 改由建置指令的 `--label` 給。2026-12-08 實測：換 revision 連建兩次，第二次 25 步命中快取，`--label` 的值照樣更新 | R（B 線，podman 6.2.0 實跑） | 本機實測 |
| podman 5.7 的 `--health-cmd`（Quadlet 的 `HealthCmd=`） | 只有「`CMD <程式> [參數…]`」會直接執行（`Config.Healthcheck.Test` 是 `["CMD","/app/bin/healthcheck"]`）；一個元素的 JSON 陣列 `["/app/bin/healthcheck"]` 與一般字串都變成 `CMD-SHELL`、交給 `/bin/sh -c`，沒有 shell 的映像（distroless）每次都失敗；`["CMD",…]` 整串被當成一個指令，也失敗。部署包範本因此寫 `HealthCmd=CMD /app/bin/healthcheck`，`deploy/bundle/check.sh` 擋其他寫法 | R（B 線，2026-12-08 在 aws-infra 主機模擬器的 Ubuntu 26.04、podman 5.7.0 實跑四種寫法：`podman inspect` 看 `Test`、`podman healthcheck run` 看結束碼，只有 `CMD` 那種是 0） | 本機實測 |
| GitHub 託管執行器 `ubuntu-24.04-arm` | arm64 的標準託管執行器標籤，不必用 larger runners；公開 repo 免費不限量，私有 repo 計入帳號內含的分鐘數、超過按分計費。`image.yml` 用它在 arm64 上原生建映像與跑 L6 | D（B 線，2026-12-08，網頁擷取摘要） | <https://docs.github.com/en/actions/reference/runners/github-hosted-runners> |
| goose 的 `no_*` 建置標籤 | README 的建置標籤清單：`no_azuresql`、`no_clickhouse`、`no_libsql`、`no_mssql`、`no_mysql`、`no_postgres`、`no_sqlite3`、`no_vertica`、`no_ydb`；`no_mssql` 也會拿掉 azuresql。映像裡的 goose 帶 `no_postgres` 以外的七個（不另帶 `no_azuresql`），只留 postgres 驅動 | D（B 線，2026-12-08，網頁擷取摘要） | <https://github.com/pressly/goose>（README「lite version」） |
| 映像摘要的查法 | 摘要一律是多平台索引（OCI image index）的摘要：用臨時容器 `podman run --rm quay.io/skopeo/stable:latest inspect --raw docker://<映像>` 取原始 manifest，`shasum -a 256` 算出摘要、`jq` 列平台（2026-12-08 B 線查四個映像）；`podman build` 以這些摘要拉取並建置成功，即為交叉驗證 | R（B 線，2026-12-08 實跑） | <https://github.com/containers/skopeo> |
| Caddy（驗站台設定的語法與行為，`site.test.sh`；也當行為測試的假上游） | `docker.io/library/caddy:2.11.9`，摘要 `sha256:4851e54a46b206517c574821bb5cc67f170d2156041e9fbc4c9193b45e84a75b`（2026-12-08 時 2.x 最新的正式 tag，`skopeo list-tags` 查得）；`image.yml` 的 `CADDY_IMAGE`。edge-caddy 本身的版本由平台決定，不在這裡 | R（B 線，2026-12-08） | <https://hub.docker.com/_/caddy> |
| aws-actions/configure-aws-credentials | v6.3.2（`dc15517bef6b1d2dbba9c6871a971c61ecfbc08e`，lightweight tag）；`runs.using: node24`。該 commit 的 `action.yml`：`role-to-assume`、`aws-region`、`audience`（預設 `sts.amazonaws.com`）、`mask-aws-account-id`（預設不遮蔽，部署 job 設 `true`）、`unset-current-credentials`（同一個 job 換第二個角色時用） | R（B 線，2026-12-08 `git ls-remote --tags` 與淺層 clone 該 tag 讀 `action.yml`；沒用 GitHub API） | <https://github.com/aws-actions/configure-aws-credentials/releases> |
| aws-actions/amazon-ecr-login | v2.2.0（annotated tag 物件 `333ae0114d9847e582ad37cfaaab7995fef8d9df` 解到 commit `7290e214a610b32bc0eef81748948b6d466a8783`）；`runs.using: node24`；`mask-password` 預設 `true`、`registry-type` 預設 `private` | R（B 線，2026-12-08，同上） | <https://github.com/aws-actions/amazon-ecr-login/releases> |
| 託管執行器預裝的部署工具 | `ubuntu-24.04`（x64，映像 20261129.29.1）：AWS CLI 2.42.5、Docker Client／Server 28.0.4、Docker Buildx 0.39.1。`ubuntu-24.04-arm`：Docker、Docker Buildx、AWS CLI 都在預裝清單（完整清單是較舊的快照：AWS CLI 2.33.10、Docker 28.0.4、Buildx 0.31.1；partner-runner-images 倉庫 2026-06-15 起封存、改由 runner-images 管理，新清單沒查）。部署 job 跑在 x64（用 AWS CLI），arm64 只建映像（用 Docker） | D（B 線，2026-12-08，網頁擷取摘要） | <https://github.com/actions/runner-images/blob/main/images/ubuntu/Ubuntu2404-Readme.md>、<https://github.com/actions/partner-runner-images/blob/main/images/Ubuntu2404-Readme.md> |
| Helm | 4.3.3（模組 `helm.sh/helm/v4`，獨立模組 `tools/k8s/go.mod`，`go -C tools/k8s tool helm`）。用 `go tool` 建的執行檔沒有帶版本的 ldflags，`helm version` 只印 `v4.3`、`KubeClientVersion v1.37`。Helm 4 的 `--wait` 不加值是 `watcher`，沒寫時是 `hookOnly`（只等 hook，不等資源）；`deploy/helm` 一律寫 `--wait`。`values.schema.json` 用 draft-07，錯誤訊息以 JSON 指標標位置（`/overrides/baccarat`） | R（X 線，2026-12-09 `go list -m -versions` 查得最新正式版、實跑 `helm template`／`lint`／`upgrade --help`） | <https://github.com/helm/helm/releases> |
| kind | 0.33.0（模組 `sigs.k8s.io/kind`，同 `tools/k8s/go.mod`）；預設節點映像 `docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5`（kind 原始碼 `pkg/apis/config/defaults/image.go`），`deploy/helm/kind.test.sh` 釘這一份。podman 要設 `KIND_EXPERIMENTAL_PROVIDER=podman`；這台 Mac 的 podman machine（rootless、cgroup v2）實測起得來。`kind load image-archive` 吃 `podman save` 的檔 | R（X 線，2026-12-09 實跑） | <https://github.com/kubernetes-sigs/kind/releases> |
| Kubernetes 的 `preStop.sleep` | 容器停止前的內建等待動作，映像不需要 shell。功能開關 `PodLifecycleSleepAction` 1.29 alpha、1.30 beta 起預設開啟；`deploy/helm` 的下限 1.32 都能用。1.37 上實跑（kind）：停止前等 5 秒，滾動更新期間首頁沒有連不上 | D + R（X 線，2026-12-09；1.32 是否已 GA 只見第三方轉述，未核對官方發行說明） | <https://v1-33.docs.kubernetes.io/docs/reference/command-line-tools-reference/feature-gates/>、<https://www.kubernetes.dev/resources/keps/3960/> |
| Cloudflare Access（未採用；[ADR-0007](adr/0007-gm-prod.md) 第 1 題的選項） | 能只保護一個網域底下的某個路徑；信箱的一次性驗證碼是內建的登入方式，不用接身分提供者，只寄給政策允許的信箱；官方建議原站驗 `Cf-Access-Jwt-Assertion` 標頭的簽章、`iss`、`aud` 與時間，防繞過 Access 直連；Zero Trust 免費方案上限 50 人（2026-12-18 查） | D | <https://developers.cloudflare.com/cloudflare-one/access-controls/policies/app-paths/>、<https://developers.cloudflare.com/cloudflare-one/integrations/identity-providers/one-time-pin/>、<https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/>、<https://www.cloudflare.com/plans/zero-trust-services/> |

Action 的 tag 與 SHA 以 `gh api repos/<owner>/<repo>/releases/latest` 與 `commits/<tag>` 查得（2026-12-05）。`ci.yml` 一律寫 `@<SHA> # <tag>`，`check-versions` 會擋沒釘 SHA 的 `uses:`。
| Fly.io 東京區域代碼 | `nrt` | D | <https://docs.fly.io/reference/regions>（清單中無香港；亞太另有 `sin`、`syd`） |

### EKS 驗證叢集（台北 `ap-east-2`；X 線 2026-12-09 查，用在 `docs/eks-validation.md` 的叢集開關規格）

| 項目 | 事實 | 查證 | 來源 |
|---|---|---|---|
| EKS 在台北 | 端點 `eks.ap-east-2.amazonaws.com`；`CreateCluster`、`CreateNodegroup`、`CreateAddon`、`CreateAccessEntry`、`AssociateAccessPolicy`、`DescribeCluster` 與 CloudFormation 的 `AWS::EKS::Cluster`／`Nodegroup`／`Addon`／`AccessEntry` 在台北都是可用（對照組 App Runner 回「不在台北展開」） | D（AWS 文件 MCP 的區域可用性資料） | <https://docs.aws.amazon.com/general/latest/gr/eks.html> |
| EKS 的 Kubernetes 版本 | 標準支援：1.37、1.36、1.35；延伸支援：1.34、1.33、1.32。1.37 的標準支援到 2027-12-01，所有有 EKS 的區域都能建；延伸支援預設開啟 | D | <https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html>、<https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions-standard.html>（1.37 已在 EKS 提供） |
| EKS 控制平面價格 | 標準支援每叢集每小時 0.10 美元；延伸支援 0.60 美元 | D | <https://aws.amazon.com/eks/pricing/> |
| c7g.large | 台北有 C7g（Compute Optimized）；隨需每小時 0.0819 美元 | D（機型）；價格為 aws-infra 線用 pricing API 查得，第三方 aws-pricing.com 同值，官方價目頁沒直接查到 | <https://docs.aws.amazon.com/ec2/latest/instancetypes/ec2-instance-regions.html>、<https://aws-pricing.com/c7g.large.html> |
| 託管節點群組的節點映像 | `AL2023_ARM_64_STANDARD`；AL2 的 EKS 映像 2025-11-26 結束支援。台北有沒有 1.37 的 arm64 映像沒查 | D | <https://aws.amazon.com/blogs/containers/amazon-eks-optimized-amazon-linux-2023-amis-now-available/> |
| 預設附加元件 | `vpc-cni`、`coredns`、`kube-proxy`；用 API／IaC 建叢集時裝成自管版（`bootstrapSelfManagedAddons` 為 false 則不裝），官方建議用 EKS 託管附加元件 | D | <https://docs.aws.amazon.com/eks/latest/userguide/eks-networking-add-ons.html> |
| `AmazonEKSAdminPolicy` 限定命名空間 | 涵蓋 apps、batch、Service、Secret、刪 Pod、`pods/portforward`、命名空間內的 Role／RoleBinding；命名空間只能讀，不能建 | D | <https://docs.aws.amazon.com/eks/latest/userguide/access-policy-permissions.html> |
| 節點角色的政策 | `AmazonEKSWorkerNodePolicy`、`AmazonEC2ContainerRegistryPullOnly`；VPC CNI 沒有自己的角色時加 `AmazonEKS_CNI_Policy` | D（AWS re:Post 知識中心） | <https://repost.aws/knowledge-center/eks-worker-nodes-cluster> |
| 擋 Pod 取節點憑證 | IMDSv2 必填、跳數上限 1：沒用主機網路的 Pod 問 IMDS 會被拒 | D | <https://docs.aws.amazon.com/whitepapers/latest/security-practices-multi-tenant-saas-applications-eks/restrict-the-use-of-host-networking-and-block-access-to-instance-metadata-service.html> |
| 公有 IPv4 | 每個每小時 0.005 美元（含 EKS 節點） | D | <https://aws.amazon.com/blogs/aws/new-aws-public-ipv4-address-charge-public-ip-insights/> |
| Pod Security | 等級用命名空間標籤 `pod-security.kubernetes.io/enforce` 等設定；baseline 就禁止主機網路、hostPath、主機連接埠 | D（2026-12-09 查） | <https://docs.aws.amazon.com/eks/latest/best-practices/pod-security.html> |
| Terraform kubernetes provider 與同模組的叢集 | 官方警告連線資訊來自同一模組建的叢集時不要在該模組用 provider 資源；最可靠是分兩次套用，第二段用資料來源；EKS 用 exec 跑 `aws eks get-token` | D（2026-12-09 查） | <https://raw.githubusercontent.com/hashicorp/terraform-provider-kubernetes/main/docs/index.md>「Stacking with managed Kubernetes cluster resources」 |
| EKS API 端點 | 新叢集預設只開公開端點；開私有端點後節點到控制平面走 VPC 內；公開端點可用 CIDR 限制 | D（2026-12-09 查） | <https://docs.aws.amazon.com/eks/latest/userguide/cluster-endpoint.html> |
| 節點放公有子網路 | 子網路必須自動配發公有 IPv4（`MapPublicIpOnLaunch`），或啟動範本設 `AssociatePublicIpAddress` | D（2026-12-09 查） | <https://docs.aws.amazon.com/eks/latest/userguide/network-reqs.html> |
| `DescribeCluster` 查無叢集 | 回 `ResourceNotFoundException`（404） | D（2026-12-09 查） | <https://docs.aws.amazon.com/eks/latest/APIReference/API_DescribeCluster.html> |
| 託管節點群組的 SSH | 給 SSH 金鑰卻沒指定來源安全群組時，22 埠對 0.0.0.0/0 開放 | D（2026-12-09 查） | <https://docs.aws.amazon.com/eks/latest/APIReference/API_RemoteAccessConfig.html> |

## 5. Claude Code（全部來自官方文件）

| 主題 | 查到的事實 | 來源 |
|---|---|---|
| CLAUDE.md | 每個 session 都載入；只放「從程式碼看不出來」的事；目標 200 行以內；一再被忽略的規則應改成 hook 而不是加粗 | <https://code.claude.com/docs/en/best-practices>、<https://code.claude.com/docs/en/memory> |
| AGENTS.md | repo 同時有 `CLAUDE.md` 與 `AGENTS.md` 時預設只讀 `CLAUDE.md`；要共用就在 `CLAUDE.md` 以 `@AGENTS.md` 匯入。直接讀 `AGENTS.md` 需 v2.1.277+ | <https://code.claude.com/docs/en/memory> |
| 路徑範圍規則 | `.claude/rules/*.md` 加 `paths:` frontmatter，只在碰到相符檔案時載入 | 同上 |
| 確定性 vs 非確定性 | 提示、CLAUDE.md、skill 由模型決定是否遵守；hook、deny 規則由 harness 強制。「零例外」的規則才做成 hook，且強制集合要小 | <https://code.claude.com/docs/en/best-practices> |
| Hooks | 事件含 `PreToolUse`、`PostToolUse`、`Stop`、`SessionStart` 等；matcher `"Edit\|Write"` 為精確名單；stdin 為 JSON（`tool_input.file_path`）；exit 2 = 阻擋並把 stderr 回饋給 Claude；Stop hook 連續阻擋 8 次會被覆寫；`$CLAUDE_PROJECT_DIR` | <https://code.claude.com/docs/en/hooks> |
| Skills | `.claude/skills/<name>/SKILL.md`；自訂指令已併入 skills（`.claude/commands/` 仍可用，同名時 skill 優先）；frontmatter 含 `description`、`argument-hint`、`disable-model-invocation`、`allowed-tools`、`model`、`effort`、`context: fork`、`agent`、`paths`；`SKILL.md` 建議 500 行內 | <https://code.claude.com/docs/en/skills> |
| Subagents | `.claude/agents/*.md`；frontmatter 含 `name`、`description`、`tools`、`disallowedTools`、`model`（`sonnet`/`opus`/`haiku`/`fable`/完整 ID/`inherit`）、`effort`、`maxTurns`、`permissionMode`、`memory`、`isolation`；只給 `Read, Grep, Glob` 就是無法改檔的審查者 | <https://code.claude.com/docs/en/sub-agents> |
| 權限 | 評估順序 deny → ask → allow，allow 無法在 deny 上開例外；`Bash(npm run *)` 萬用字元語法；路徑 `/path` 相對於設定檔來源、`./path` 相對於 cwd；deny 在所有模式下都生效 | <https://code.claude.com/docs/en/permissions> |
| settings.json | `$schema`: `https://json.schemastore.org/claude-code-settings.json`；嚴格 JSON（不可有註解）；專案檔 `defaultMode` 的 `auto`／`bypassPermissions` 不生效 | <https://code.claude.com/docs/en/settings> |
| 模型與思考等級 | 別名 `fable`→Fable 5.2、`opus`→Opus 5.5、`sonnet`→Sonnet 5.5、`haiku`→Haiku 5.5；訂閱方案預設模型 Opus 5.5，沒有任何方案預設 Fable；Fable 5.2、Opus 5.5、Sonnet 5.5、Haiku 5.5 的預設等級都是 `medium`；等級 `low/medium/high/xhigh/max`；使用者設定檔的頂層 `effortLevel` 對這幾個模型無效（專案設定檔有效），`max` 不能寫進設定且只在當前 session 有效；官方說明 `medium` 適合範圍清楚的日常功能、`high` 適合驗證重要或邊界多的工作（例如修既有程式的 bug）、`max` 收益遞減；Fable 依方案可能改扣用量點數（usage credits），`/model` 選單會標「Requires usage credits」；被安全分類器標記的請求（多為資安、生物）會自動改用其他模型。2026-12-05 重新查證 | <https://code.claude.com/docs/en/model-config> |
| 子代理的模型 | frontmatter `model` 接受 `sonnet`／`opus`／`haiku`／`fable`／完整 ID／`inherit`；`effort` 覆寫 session 等級；不認得的欄位會被**靜默忽略**；決定順序：呼叫時傳入的 `model` → 定義檔 `model` → `CLAUDE_CODE_SUBAGENT_MODEL` → 主對話模型；子代理與 `context: fork` 的 skill 都不帶主對話歷史。2026-12-05 查證；同日實測：主對話寫下暗號後以 `/asset-review`（`context: fork`）詢問，分叉的代理回報看不到暗號，上下文只有系統提示、各層 CLAUDE.md 與規則、技能內容 | <https://code.claude.com/docs/en/sub-agents> |
| 模型單價（API） | 每百萬 token 輸入／輸出（美元）：Fable 5.2 8／40、Opus 5.5 4／20、Sonnet 5.5 2／10、Haiku 5.5 0.10／0.50（Haiku 提示超過 100K token 另計 0.50／2.50）。訂閱方案額度的扣法沒有公開比例。Opus 5.5 的 API 也有安全分類器（資安、生物等類別）。查證方式 D：經 Claude Code 內建 claude-api 技能的價目快取（快取日 2026-11-03），未直接開價目頁 | <https://platform.claude.com/docs/en/about-claude/pricing> |
| 權限規則語法（2026-12-08 補查） | `*` 可出現在樣式中間，且可吃到空格與斜線（`Bash(pnpm -C games/*/web typecheck)` 合法但範圍比字面寬）；尾端 ` *` 與 `*` 的差別：`Bash(ls *)` 不比對 `lsof`、`Bash(ls*)` 會；舊寫法 `:*` 只在樣式尾端才認得；Read／Edit 用 gitignore 語法，`/path` 相對設定檔所在的專案根、`//path` 才是檔案系統絕對路徑；複合指令（`&&`、`;`、`\|` 等）要每個子指令都被 allow 才放行，deny／ask 任一子指令命中就套用；`bash -c '…'`、`/bin/rm` 這類包裝擋不住，deny 不是安全邊界（真正的防線是 `main` 規則集）。由此推得：handoff 03 草案的 `Bash(gh api * statuses*)` 要求 `statuses` 前面有空格，擋不到常見的 `gh api repos/…/statuses/…`，`.claude/settings.json` 因此寫成 `Bash(gh api *statuses*)`（`check-runs`、`labels`、`pending_deployments` 同理）【推論，依上面的比對規則】 | <https://code.claude.com/docs/en/permissions> |
| CLI 旗標（2026-12-08 補查） | `--effort low\|medium\|high\|xhigh\|max`（不寫回設定）；`--model` 接受別名 `fable`、`opus`、`sonnet`、`haiku` 或完整 ID（例如 `claude-opus-5-5`）；`--json-schema`、`--max-turns` 只在 print 模式；`--allowedTools`、`--disallowedTools`（裸工具名直接移除該工具）、`--permission-mode`、`--append-system-prompt-file`、`--agent` 都存在 | <https://code.claude.com/docs/en/cli-reference> |
| 審查 workflow：claude-code-action（2026-12-08 查證） | 訂閱憑證輸入 `claude_code_oauth_token`（本機 `claude setup-token` 產生，綁執行者的訂閱）；預設 GitHub App 驗證要 `id-token: write`；給 `prompt` 就是自動化模式；`claude_args` 原樣傳給 CLI；預設權限模式是 auto，要把 `--allowedTools` 當嚴格清單得帶 `--permission-mode default`；`--json-schema` 的結果放在輸出 `structured_output`（單一 JSON 字串）；`allow_fork_prs` 預設 false；`pull_request` 事件下會把 `.claude/`、`CLAUDE.md`、`AGENTS.md` 從基準分支還原；`pull_request_target` 時官方要求不得把不可信的 ref checkout 到工作目錄根，PR 的檔案另放 `path: pr-head` 再 `--add-dir pr-head` | <https://code.claude.com/docs/en/github-actions>、<https://github.com/anthropics/claude-code-action/blob/main/docs/security.md>、`action.yml`（v1.0.296） |
| GitHub：pull_request_target 與部署審核（2026-12-08 查證） | `pull_request_target` 在基準分支的情境執行、可讀秘密，不得 checkout 並執行 PR 的程式；**公開 repo 自 2026-12-02 起預設封鎖 `pull_request_target`**，要建立明確允許它的 Actions 事件政策才會跑（設定頁位置與 API 欄位未查到）；fork 來的 `pull_request` 拿不到秘密；規則集的必要檢查可帶 `integration_id` 指定來源；環境的必要審核者可設「禁止自己核准」，核准端點是 `POST /repos/{owner}/{repo}/actions/runs/{run_id}/pending_deployments`。**限制（2026-12-08 流程審查指出）**：規則集的必要檢查只比對名稱與來源 App，分不出是哪個 workflow；同 repo 的 PR 可以在自己的 `pull_request` workflow 產生同名檢查，被 `if` 略過的 job 也會回報成功【有出處，審查者憑記憶引用 GitHub 的 required status checks 文件，未重新核對】。對策：`review-passed` 一律執行、前置沒成功就失敗；`scripts/check-review-check.sh` 由基準分支的審查 workflow 掃 PR 的 workflow 檔，擋下同名 job、`checks`／`statuses: write`、`write-all`、以運算式組成的 job 名稱，以及 review.yml 多出的觸發條件。這是靜態掃描，不是技術隔離（例如用 `GITHUB_TOKEN` 以外的憑證建立檢查擋不到）；規則集若能指定「必須通過的 workflow」，應改用那個方式【未查證是否適用於個人帳號的 repo】 | <https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target>、<https://docs.github.com/en/actions/reference/security/secure-use>、<https://docs.github.com/en/rest/repos/rules>、<https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/review-deployments>、<https://docs.github.com/en/rest/actions/workflow-runs> |
| 獨立審查 | 內建 `/code-review` 以未看過對話的新 subagent 審 diff；審查提示要寫「skip style」，否則審查者一定會找出東西 | <https://code.claude.com/docs/en/best-practices> |

## 6. 未查證事項（X）

實作時遇到下列項目，先查證再用；查證後把結果移到上面的表格。編號固定（其他文件以編號引用），查證完的項目直接移走、留空號。

- 第 3 項：**golangci-lint v2 的 `standard` 預設集合內容**：官方 linters 頁未明列；`.golangci.yml` 已把預期的五個（errcheck、govet、ineffassign、staticcheck、unused）顯式列入 `enable`，不依賴預設。
- 第 8 項：**字型授權**：俐方體 11 號、Noto Sans TC 的授權條款以記憶為準（皆為 SIL OFL），下載時再確認。
- 第 9 項：**模型速度**：單價已查證（見 §5「模型單價」），速度沒有公開數字，以實際體感為準。
- 第 10 項：**這類產品的營收結構、候選玩法比較**：為前一階段研究代理的結論，本階段未重新查證；README 只引用結論，不引用數字。
- 第 11 項：**2026 記憶體漲價的具體漲幅**：僅讀了一篇背景報導（<https://technews.tw/2026/01/16/where-does-the-memory-shortage-come-from/>：AI 伺服器需求使大廠優先生產 HBM，排擠一般 DRAM 與 NAND 產能），未交叉查證各產品線漲幅；文件中不寫百分比。
- 第 13 項：**GitHub Actions 這個來源的 `integration_id` 數值**：建立規則集時把 `review-passed` 的來源限定為 GitHub Actions 要用，文件沒寫數值，建立時從既有檢查的 API 回應讀，不憑記憶填。

## 7. 遊戲規則與數學

只記規格引用的外部事實與出處；數值由各遊戲的規格以窮舉或計算重現。

| 項目 | 事實 | 查證 | 來源 |
|---|---|---|---|
| 百家樂八副牌組合數與回報 | 莊勝 2,292,252,566,437,888、閒勝 2,230,518,282,592,256、和 475,627,426,473,216、總數 4,998,398,275,503,360；回報 −0.010579、−0.012351、−0.143596（和派 8 倍） | D（2026-12-08；[百家樂規格](../games/baccarat/docs/spec/game-rules.md) §7 以整數窮舉重算，逐位相同） | <https://wizardofodds.com/games/baccarat/basics/>〈Baccarat Rules for Beginners & House Edge〉的 Eight-Deck Analysis |
| 百家樂六副、一副牌的回報 | 六副 −0.010558、−0.012374、−0.144382；一副 −0.010117、−0.012864、−0.157461 | D（2026-12-08；同上，6 位小數相同） | 同頁的 Six-Deck Analysis、One-Deck Analysis |
| 百家樂八副牌莊家優勢（摘要） | 莊 1.06%、閒 1.24%、和（派 8 倍）14.36% | D（2026-12-08） | <https://wizardofodds.com/games/baccarat/>〈Baccarat: Rules, Odds & Strategy〉 |
| 百家樂一局用掉 4、5、6 張的機率（八副） | 0.378868、0.303444、0.317687 | D（2026-12-08；同上，逐位相同） | <https://wizardofodds.com/games/baccarat/appendix/1/>〈The Number of Combinations of Each Possible Hand〉 |
| 卡方分布上尾機率 10^-6 的臨界值（百家樂 `deal` 輸出的檢定，game-rules §7.3） | 自由度 415：566.6083115026671；自由度 9：44.81093787068782 | D（H 線，2026-12-15：以 scipy 1.18.1 實跑 `chi2.isf(1e-6, 自由度)`，臨時環境、不是依賴；`TestChiSquareCritical` 另以自己寫的不完全 gamma 函數回算上尾機率，相對誤差在 10^-9 內） | <https://docs.scipy.org/doc/scipy/reference/generated/scipy.stats.chi2.html> |
| punto banco 補牌表；八副牌莊家優勢（第二來源） | 莊的補牌表（莊兩張 0–7 點 × 閒第三張 0–9）；莊 1.06%、閒 1.24%、和（派 8 倍）14.4% | D（2026-12-08） | <https://en.wikipedia.org/wiki/Baccarat> 的 Tableau of drawing rules、Odds and strategy |
