# 後端規範（Go）

Go 模組化單體的結構、慣例與強制手段。版本見 [references.md](references.md) §1；規則見 [spec/game-rules.md](../games/memory-rush/docs/spec/game-rules.md)；同步見 [spec/netcode.md](../games/memory-rush/docs/spec/netcode.md)；協定見 [spec/protocol.md](../games/memory-rush/docs/spec/protocol.md)。
【強制】標出由什麼機器檢查；lint 設定細節見 [static-analysis.md](static-analysis.md)。

## 1. 結構（搶記憶體）

模組路徑 `github.com/MiskaWu/realtime-arcade`（單一 Go module，見 [ADR-0001](adr/0001-monorepo-platform.md)）。下表的套件路徑相對於 `games/memory-rush/`。
第二款遊戲時的抽取候選（連線層、房間 actor、配對、登入、重播框架等）見 ADR-0001 的抽取規則；
抽出去之前，下表的套件都只屬於搶記憶體。

| 套件 | 職責 | 可以 import | 不可以 import |
|---|---|---|---|
| `cmd/server` | 讀設定與訊號、開 listener | `app`、`config`、`clock` | — |
| `internal/app` | 組裝各模組、管理埠、優雅關機（§8）；L3 直接在進程內起它 | 全部 `internal/*` | — |
| `cmd/bot`、`internal/botclient`、`internal/loadtest` | 無頭 bot 用戶端（真實 HTTPS 與 WebSocket）、L5 壓測 | `botai`、`sim/view`、`gen/go` | `room`、`store`、`sim` 的非公開子套件 |
| `cmd/replay` | `verify`／`dump` 重播檔 | `sim`、`gen/go` | `room`、`store`、`api` |
| `internal/api` | HTTPS 路由、JWT、限流 | `match`、`store`、`gen/go` | `sim`（只能透過 `room`） |
| `internal/match` | 配對、bot 補位、建立房間 | `room` | `store`、`api` |
| `internal/room` | 房間 actor、連線、廣播、輸入佇列 | `sim`、`botai`、`gen/go` | `api`、`store`（落庫透過注入的介面） |
| `internal/sim/...` | 純函式模擬 | 只有純計算的標準庫 | 任何 I/O、時間、亂數、同步（見 §2.1） |
| `internal/botai` | bot 決策 | `sim/view` | `sim` 其他子套件 |
| `internal/store` | pgx + sqlc；記憶體版（未設 `MR_DATABASE_URL` 時）與 Postgres 版行為相同，由同一組契約測試（`store/storetest`）鎖定 | `gen/sqlc` | `room`、`sim` |

【強制：golangci-lint depguard，L0】上表「不可以」欄全部寫成 depguard 規則，見 [static-analysis.md](static-analysis.md) §2.2。

## 2. 工具鏈

| 工具 | 用途 | 指令 |
|---|---|---|
| gofumpt | 比 gofmt 更嚴的格式 | `make fmt`（Claude Code 編輯後 hook 自動跑） |
| golangci-lint v2 | 匯集 lint；設定 `.golangci.yml` | `make lint-go` |
| staticcheck | 也在 golangci-lint 內；獨立再跑一次是為了抓到 golangci 未開的檢查 | `make staticcheck` |
| govulncheck | 已知漏洞（只報實際呼叫到的） | `make vuln` |
| `go test -race` | 所有測試在 CI 都開 race | `make verify-l1`、`make verify-l3` |

### 2.1 sim 的純度

`games/memory-rush/internal/sim` 允許的標準庫：`crypto/sha256`、`encoding/binary`、`math/bits`、`errors`、`fmt`（僅 `Errorf`）、`slices`、`cmp`、`hash/fnv`、`embed`、`encoding/json`（僅解析嵌入路徑檔，於 `init` 期間）。
其餘一律禁止，特別是 `time`、`math`、`math/rand*`、`sync*`、`os`、`net*`、`io`、`log*`、`context`、`runtime`、`unsafe`。

【強制】depguard 白名單（L0）＋ `scripts/check-sim-purity.sh`（搜尋 `float32`、`float64`、`go ` 敘述、`range` 一個 map、`select`）＋ 憲法第 2 條列的 L1 測試。

## 3. 寫法慣例

**context**

- 第一個參數一律是 `ctx context.Context`（`sim` 例外：它不碰 context）。【強制：`contextcheck`、`noctx`】
- 不把 context 存進 struct；房間 actor 在 `Run(ctx)` 取得一次，傳給它啟動的 goroutine。
- 對外呼叫（DB、HTTP）一律帶期限：DB 查詢 2 秒、落庫批次 5 秒。

**錯誤處理**

- 包裝：`fmt.Errorf("load player %s: %w", id, err)`；訊息小寫、不加句號、描述「正在做什麼」。【強制：`errorlint`、`wrapcheck`（只對跨套件邊界）、`err113`（禁止動態建立哨兵錯誤）】
- 比對：`errors.Is`／`errors.As`，不比字串。
- 只處理一次：要嘛回傳、要嘛記錄，不要兩者都做。
- 對外：`api` 把內部錯誤對映到 `ErrorCode`（[protocol.md](../games/memory-rush/docs/spec/protocol.md) §6），`Error.message` 不含 SQL、堆疊、token。
- 不用 `panic` 做流程控制；房間 goroutine 頂層 `recover`，記錄後以 `INTERNAL` 關閉該房，其他房不受影響。

**日誌：`log/slog`**

- 只用 `slog`，JSON handler；禁止 `log`、`fmt.Print*`。【強制：`forbidigo`、`sloglint`（kv-only、snake_case 鍵、必須帶 context 的 `*Context` 方法）】
- 固定鍵：`room_id`、`match_id`、`seat`、`tick`、`player_id`（雜湊後）；不記錄 token、名稱、IP 原文。
- 熱路徑（每 tick）不記錄日誌；改用計數器。

**設定**

- 單一 `config.Config` struct，從環境變數讀（`MR_` 前綴），啟動時驗證並印出遮罩後的值；缺必要值直接結束（exit 1）。
- 規則數值**不是**設定，它們是 `games/memory-rush/internal/sim/rules/rules.go` 的常數（[game-rules.md](../games/memory-rush/docs/spec/game-rules.md) 是唯一來源）。
- 祕密（`MR_JWT_SECRET`、`MR_DATABASE_URL`）只從環境變數來，`.env` 不進版控、受 Claude Code deny 規則保護。
- 連資料庫只接受 SCRAM 驗證（pgx 的 `require_auth=scram-sha-256`，寫死在 `store.OpenPostgres`）：資料庫要求明文密碼或 MD5、或不驗證就放行時，連線在送出密碼之前中止。共用主機上別的容器能登記同名的網路別名冒充資料庫；連線字串與 `PGREQUIREAUTH` 都放寬不了這條。驗收 [m-db-no-cleartext.md](acceptance/m-db-no-cleartext.md)，查證見 [references.md](references.md)。【強制：`games/memory-rush/internal/store/postgres_auth_test.go:TestOpenPostgresRefusesWeakAuth`、`postgres_auth_integration_test.go:TestOpenPostgresUsesSCRAM`】
- 綁定位址：`MR_ADMIN_ADDR`（`/metrics`、pprof）只能綁本機或私有網段，省略主機、`0.0.0.0`、`::` 與公網位址都在啟動時拒絕；主機只收 IP 字面值或 `localhost`（主機名與 `0`、`0x0` 這類縮寫綁到哪裡由解析器與作業系統決定，系統解析器會把 `0:9090` 綁到所有介面），開埠之後再驗作業系統實際綁到的位址，不是本機或私有網段就不啟動；`MR_TEST_MODE=1` 沒給 `MR_JWT_SECRET` 時用原始碼裡的公開預設密鑰，這時 `MR_ADDR` 必須綁本機，要在區網用手機實測就自己給密鑰。【強制：`games/memory-rush/internal/config/config_test.go:TestBindAddressGuards`、`games/memory-rush/internal/app/stats_integration_test.go:TestServeChecksBoundAddresses`】
- 統計監聽（platform/opsmetrics/SPEC.md §2、ADR-0006）：有 `MR_STATS_PORT` 才開，沒有就不開、啟動照常並記一行警告（預備站與正式站都給）。開的時候走 `platform/svclink` 的雙向憑證：憑據讀 `/run/secrets/svc`（podman secret），自己是 `memory-rush.<MR_PROJECT>.internal`、只收 `backoffice.<MR_PROJECT>.internal`；監聽綁在 `MR_EDGE_NET`（私有位址的 /24 或更窄的 IPv4）裡自己的位址、只收那個網段的來源；`MR_SLOT` 是位子（a、b）；營運金鑰 `MR_OPS_KEY`（輪替時另給 `MR_OPS_KEY_PREVIOUS`）至少 32 位元組。埠號不得與 `MR_ADDR`、`MR_ADMIN_ADDR` 的埠號相同（換成數字再比：`08080` 與 `8080`、`http` 與 `80` 都算相同）；憑據讀不到或是別款的、找不到 edge 位址、埠被占用都不啟動（`Serve` 回錯誤前收掉連線池）。唯一的例外是憑據過期（90 天，`svclink.ErrExpired`）：伺服器照常啟動、照常收玩家，統計監聽與 GM 監聽都不開，記一行錯誤；整組重發並重新部署之後才會再開。開起來之後監聽中途停掉只記一行錯誤，不重開也不關機：遊戲照常，後台那款顯示連不上，這是預期行為（統計是輔助，不拖著遊戲停）。【強制：`games/memory-rush/internal/config/config_test.go:TestStatsListener`、`games/memory-rush/internal/app/stats_link_integration_test.go:TestStatsLinkFailsFast`、`games/memory-rush/internal/app/stats_link_integration_test.go:TestServeClosesWhenStatsLinkCannotStart`、`games/memory-rush/internal/app/link_expired_integration_test.go:TestExpiredLinkStillServesPlayers`】
- GM 監聽（[protocol.md](../games/memory-rush/docs/spec/protocol.md) §9、ADR-0006 決策 5）：唯讀的局紀錄查詢。有 `MR_GM_PORT` 而且 `MR_STAGE=next` 才開；`MR_STAGE=prod` 或沒設時給了也不開，啟動時記一行警告寫明原因；`MR_STAGE` 只收 `next`、`prod` 或不設，其他值不啟動。開的時候和統計監聽共用憑據與 `MR_PROJECT`、`MR_EDGE_NET`、`MR_SLOT`，但各開一個監聽，只收 `gm.<MR_PROJECT>.internal`；埠號不能和公開埠、管理埠、統計監聽相同；`MR_GM_LOOKUPS_PER_HOUR` 是每個行程每小時的查詢上限（預設 600，只收 1 到 3,600）。【強制：`games/memory-rush/internal/config/config_test.go:TestGMListener`】
- 部署版本：`MR_BUILD_VERSION` 是映像標籤（預備站 `sha-` 加 7 位十六進位），寫進 `Welcome.server_build`、重播檔與營運統計的 `build_version`；格式 `[A-Za-z0-9._-]{1,64}`，不合就不啟動；沒給時用 git 版本（`vcs.revision` 前 12 碼，沒有就是 `dev`）。【強制：`games/memory-rush/internal/config/config_test.go:TestBuildVersion`】
- 演練登入：`MR_DRILL_KEY` 是演練憑證（輪替時上一把放 `MR_DRILL_KEY_PREVIOUS`，每把至少 32 位元組，和 `MR_OPS_KEY` 的任一把相同就不啟動），沒給就沒開演練登入（`POST /v1/auth/drill` 一律 404）。bot 的 `play --drill-id <演練> --cohort <族群>` 從同名環境變數讀憑證，不放在命令列。【強制：`games/memory-rush/internal/config/config_test.go:TestDrillKey`】
- `MR_GUEST_PER_MIN`（預設 10）是訪客登入的每 IP 上限（[protocol.md](../games/memory-rush/docs/spec/protocol.md) §4 的權杖桶）。只有 L5 壓測調高：所有 bot 都從本機連線，維持預設會讓九成 bot 登入失敗（lessons L-006）。
- `MR_TRUSTED_PROXIES`（預設空 = 不在代理後面）是受信任的反向代理清單，以逗號分隔，每項是一個本機或私有網段的位址（跟 `MR_ADMIN_ADDR` 同一個判斷）；主機名、網段、公開位址與帶介面代號的位址都在啟動時拒絕。部署平台的 edge 網路上還有別的專案的容器：名稱可以被它們用網路別名冒用，網段會連它們一起信任，所以只收位址；平台把 edge-caddy 固定在 `172.30.0.2`，部署包照填。限流用的來源位址只在 TCP 對端是清單裡的位址時改讀 `X-Real-IP`（`X-Forwarded-For` 一律不看：用戶端自己就能填，經 Cloudflare 時最右邊是 Cloudflare 的位址）；標頭缺少、重複或不是位址時退回對端並記警告（多半是站台設定漏了 `header_up`，全站訪客會被算成同一個來源）。驗收 E4。【強制：`games/memory-rush/internal/config/config_test.go:TestTrustedProxies`、`games/memory-rush/internal/app/realip_integration_test.go:TestRealIPFromEnvOverLoopback`】
- 每來源上限（[protocol.md](../games/memory-rush/docs/spec/protocol.md) §5，`platform/sourcelimit`，#114 P-01、P-02）：訪客登入的 `MR_GUEST_PER_MIN` 與 `/v1/ws` 的五個連線上限 `MR_CONN_PER_SOURCE`（16）、`MR_CONN_MAX_SOURCES`（512）、`MR_CONN_BLOCK_SOURCES`（64）、`MR_CONN_PENDING`（2048）、`MR_CONN_BLOCK_PENDING`（256）都以來源為鍵：IPv4 的單一位址、IPv6 的一個 /64，位址照上一條取；區塊是 IPv4 /24、IPv6 /48。連線上限在升級之前就擋（429／503），還沒送 `Hello` 的連線滿了擠掉同一區塊最舊的；房間驗完 `room_token` 才算完成握手。區塊的值不得大於全站的。只有 L3、L4、壓測與演練（用戶端都從同一個位址連）調高。驗收 [m-sourcelimit.md](acceptance/m-sourcelimit.md)。連線總數的上界 `Pending + MaxSources × PerSource` 維持 10,240 條。【強制：`games/memory-rush/internal/config/conn_test.go:TestConnLimits`、`games/memory-rush/internal/config/conn_test.go:TestConnLimitsKeepMemoryBound`、`games/memory-rush/internal/app/sourcelimit_integration_test.go:TestSourceLimitWithLiveConnections`】

## 4. goroutine 模型

```mermaid
flowchart TB
    subgraph Process["games/memory-rush/cmd/server"]
        HTTP["http.Server（每請求一個 goroutine）"]
        MM["match.Manager<br/>1 goroutine"]
        subgraph Room["每房一組"]
            RA["room.Actor<br/>1 goroutine，擁有 sim 狀態<br/>time.Ticker 50 ms"]
            IN[("inputs chan<br/>cap 256")]
            subgraph Conn["每連線一組（×4）"]
                RD["reader goroutine<br/>解碼、限流"]
                WR["writer goroutine<br/>寫期限 2 s"]
                OUT[("out chan<br/>cap 64")]
            end
            BOT["bot（進程內）<br/>由 Actor 在 tick 內呼叫，無 goroutine"]
        end
        PW["store.Writer<br/>1 goroutine，批次落庫"]
        PQ[("persist chan<br/>cap 1024")]
        ADM["管理埠 http.Server<br/>/metrics /debug/pprof"]
    end
    HTTP -->|join| MM -->|建立| RA
    HTTP -->|WebSocket 升級| RD
    RD -->|Fire/Ping| IN --> RA
    RA -->|"共用 []byte"| OUT --> WR
    RA -->|局終結果、重播| PQ --> PW --> DB[(PostgreSQL)]
```

規則：

- **房間狀態只有 Actor 能碰**；沒有鎖。其他 goroutine 只透過 channel 與它溝通。
- Actor 每 tick：排空 `inputs` → 呼叫 bot 決策產生輸入 → `sim.Step` → 編碼一次 `Frame` → 對每條連線 `select { case out <- b: default: 踢掉 }`。
- Actor 永遠不阻塞在寫入上（`select` + `default`）；進行中永遠不阻塞在 DB 上（`persist` 滿時丟棄**重播**並計數 `mr_persist_dropped_total`，局終結果改走同步寫入：房間先送完結算、以 1000 關線，再呼叫 `SaveNow`，玩家不必等資料庫）。
- 重試規則只有一份，在落庫器（`store.Writer.persist`），非同步與同步兩條路共用：每次嘗試最多等 5 秒（`AttemptTimeout`），失敗依 100／400／1600 ms 退避重試 3 次，仍失敗計 `mr_persist_failed_total` 並記錄 `match_id`。主鍵衝突（`ErrDuplicate`）代表上一次其實已寫入（例如提交成功但回應逾時），視為完成。房間與組裝層不另寫重試。
- 每個 goroutine 都有明確的擁有者與結束條件（ctx 取消或 channel 關閉）。【強制：L3 的 synctest bubble 在離開前等所有 goroutine 結束；整個 L3 套件結束時再寫一次 Go 1.27 的 `goroutineleak` profile，數量須為 0（`games/memory-rush/internal/app/leak_integration_test.go`）】

### 4.1 背壓與慢用戶端

| 位置 | 容量 | 滿了怎麼辦 | 指標 |
|---|---|---|---|
| 連線 `out` | 64 則 | `Error{SLOW_CONSUMER}` + 4008 關線，用戶端以快照重連 | `ws_slow_consumer_total` |
| 單次寫入 | 期限 2 秒 | 同上 | `ws_write_timeout_total` |
| 房間 `inputs` | 256 則 | reader 丟棄該則並回 `RATE_LIMITED`（4006） | `room_input_dropped_total` |
| 單連線速率 | 權杖桶 30/s | 4006 | `ws_rate_limited_total` |
| 配對 | 房間上限 `MR_MAX_ROOMS` | 503 `SERVER_BUSY` + `Retry-After` | `mr_match_rejected_total` |
| 落庫 | 1024 | 見上 | `mr_persist_dropped_total` |

理由見 [netcode.md](../games/memory-rush/docs/spec/netcode.md) §9：事件幀不可丟，與其補送不如重連。

## 5. 資料庫（搶記憶體）

PostgreSQL 18；pgx v5 連線池；sqlc 產生查詢；goose 管遷移（`games/memory-rush/db/migrations/NNNN_name.sql`，`-- +goose Up/Down`）。

```sql
-- games/memory-rush/db/migrations/0001_init.sql（以檔案為準）
CREATE TABLE players (
  id          uuid PRIMARY KEY,
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 16),
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE matches (
  id            uuid PRIMARY KEY,
  rules_version int  NOT NULL,
  seed          bytea NOT NULL CHECK (octet_length(seed) = 32),
  seed_commit   bytea NOT NULL CHECK (octet_length(seed_commit) = 32),
  final_hash    bigint NOT NULL,
  started_at    timestamptz NOT NULL,
  ended_at      timestamptz NOT NULL,
  day           date GENERATED ALWAYS AS ((ended_at AT TIME ZONE 'Asia/Taipei')::date) STORED
);

CREATE TABLE match_players (
  match_id  uuid NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
  seat      smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
  player_id uuid REFERENCES players(id),          -- bot 為 NULL
  score     bigint NOT NULL,
  chips     bigint NOT NULL CHECK (chips >= 0),
  wagered   bigint NOT NULL,
  paid_out  bigint NOT NULL,
  day       date NOT NULL,                        -- 寫入時從 matches.day 複製（見下）
  PRIMARY KEY (match_id, seat)
);

CREATE TABLE replays (
  match_id uuid PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
  log      bytea NOT NULL,                         -- ReplayLog（protobuf），TOAST 自動壓縮
  result   bytea NOT NULL                          -- RoundResult（protobuf）
);

-- 每日排行榜：當天真人座位依 (player_id, score) 排好
CREATE INDEX match_players_day_idx ON match_players (day, player_id, score) WHERE player_id IS NOT NULL;
```

- **排行榜的成本只跟當天的量有關。** `match_players.day` 在寫入時以子查詢從同一交易先寫入的 `matches.day` 複製（日期只有一個定義；局寫入後不再修改，不會脫鉤）。查詢先在當天的座位裡算出前 N 名，最後才查 N 個名字。
  `make explain`（`scripts/explain.sh`）在假資料上量 `EXPLAIN (ANALYZE, BUFFERS)`，結果存 `games/memory-rush/perf/explain/`。2026-12-05、每天 4000 局：

  | 寫法 | 歷史 | 讀取的資料頁 | 耗時 |
  |---|---|---|---|
  | 舊：`matches.day` 篩局再 join 座位 | 30 天 | 5990（整張座位表平行全掃） | 56.5 ms |
  | 新：`match_players.day` 索引 | 30 天 | 241 | 6.7 ms |
  | 新 | 120 天 | 241（其中 214 頁不在快取） | 18.3 ms |

  讀取頁數不隨歷史成長；120 天那次較慢是灌資料把當天的頁擠出快取。API 另有 5 秒快取（protocol §4）。
- 一局的落庫在單一交易內（`matches` → `match_players` → `replays`），用 sqlc 產生的查詢加 `WithTx`，一局 6 次往返。每房 90 秒才落庫一次，往返數不是瓶頸；L5 的 `persist_p99_ms` 若超過 50 ms 再改 `pgx.Batch`。
- `replays` 另存 `result`（`RoundResult` 的 protobuf），`GET /v1/replays/{match_id}` 一併回傳；重播被背壓丟棄的局沒有這一列，回 404。
- 遷移只往前；`Down` 僅供本機。CI 對空資料庫跑 `goose up` → `goose down-to 0` → `goose up` 確認可重複。
- sqlc 產生碼在 `games/memory-rush/internal/gen/sqlc/`，CI 檢查漂移（同 proto）。

## 6. 測試

| 手法 | 用在哪 | 備註 |
|---|---|---|
| 表格驅動 | 全部 | 測試名稱描述規則，不描述實作 |
| 性質測試 | `sim` 守恆、非負、RTP | 固定種子清單 + 隨機種子；失敗印種子 |
| `testing/synctest` | `room` 的計時、逾時、重連 | bubble 內不可用真實網路；L3 用 `httptest.NewTestServer` 的記憶體網路；與 coder/websocket 的組合已實測可用（一整局 1800 tick、4 條 WebSocket 約 0.3 秒，見 [verification.md](verification.md) §L3） |
| Fuzz | `net` 解碼（`ClientMessage` 任意位元組）、`sim.Step`（任意輸入序列，斷言不變量） | CI 每次 30 秒；夜間 10 分鐘；發現的語料提交進 `testdata/fuzz/` |
| Benchmark | `sim.Step`、`Frame` 編碼、雜湊、廣播 | `-benchmem`；`b.ReportAllocs()`；與 `main` 以 `benchstat` 比較 |
| `testing.AllocsPerRun` | `sim.Step` 穩態 | 斷言 = 0 |

**profile 流程**：`make bench PKG=./games/memory-rush/internal/sim` 產出 `cpu.out`、`mem.out` → `go tool pprof -http` 檢視 → 結論與 profile 路徑寫進 PR（憲法第 7、8 條）。線上用管理埠 `/debug/pprof/profile?seconds=30`。

## 7. 觀測（搶記憶體）

管理埠（`MR_ADMIN_ADDR`，預設 `127.0.0.1:9090`，只綁內部介面）提供 `/metrics`（Prometheus）與 `/debug/pprof/*`（含 `goroutineleak`）。公開埠不掛這些路徑。【強制：L3 測試斷言公開埠 `/metrics` 回 404】

| 指標 | 型別 | 標籤 | 用途 |
|---|---|---|---|
| `mr_rooms_active` | gauge | — | 容量 |
| `mr_ws_connections` | gauge | — | 容量 |
| `mr_tick_duration_seconds` | histogram | — | `sim.Step` + 編碼 + 扇出的耗時 |
| `mr_tick_lateness_seconds` | histogram | — | 實際 tick 時刻與排程差（排程 = 開局時刻 + tick × 50 ms；每跑一個 tick 記一筆，補跑的也算，netcode §2） |
| `mr_frame_bytes` | histogram | `type` | 訊息大小，驗證 protocol.md §7 的估計 |
| `mr_fire_total` | counter | `result`（accepted／原因） | 防作弊觀察 |
| `mr_ws_close_total` | counter | `code` | 斷線分佈 |
| `mr_persist_duration_seconds` | histogram | — | 落庫延遲 |
| `mr_persist_dropped_total` | counter | — | 背壓 |
| `mr_persist_failed_total` | counter | — | 重試後仍落庫失敗 |
| `mr_ops_fenced_total` | counter | — | 被完整界線的守門擋下、統計不讀的場（行程凍住超過租約之後才寫；應長期為 0） |
| `mr_match_rejected_total` | counter | — | 配對被拒（容量或關機） |
| `mr_ws_slow_consumer_total`、`mr_ws_write_timeout_total`、`mr_ws_rate_limited_total`、`mr_room_input_dropped_total` | counter | — | 背壓（§4.1） |
| `mr_rtp_ratio` | gauge | — | 全服累計派彩／已結算押注，長期應趨近 0.96 |

標籤不可放 `room_id`、`player_id`（基數爆炸）。【強制：L3 測試掃描 `/metrics` 輸出，任一 `mr_` 指標的序列數（不計直方圖的 `le`）> 50 即失敗，且輸出不得含房間或玩家 id】

去同步只在用戶端偵測（測試掛鉤的 `desyncCount()`，L4 斷言為 0）；協定沒有上報管道，所以伺服器沒有去同步指標。

營運統計（arcadeops v1）在統計監聽（§3 的 `MR_STATS_PORT`，svclink 雙向憑證），和 `/metrics`、`/debug` 分開：`POST /arcadeops/v1/describe`、`POST /arcadeops/v1/stats`，要營運金鑰；傳輸、金鑰、範圍檢查與同時查詢的名額在 `platform/opsmetrics` 的外殼。數字從落庫的逐筆紀錄算：局終和局紀錄同一個交易寫入 `mr_settlements`（每發命中）、`mr_refunds`（每顆退款）、`mr_ledger_entries`（籌碼帳每一筆分錄），遷移 `0002_ops_records.sql`。對應與限制見 game-rules §15。【強制：`games/memory-rush/internal/app/stats_integration_test.go:TestStatsEndToEnd`】

完整界線（SPEC §4）：每個行程在 `mr_ops_writers` 登記水位與租約，寫一場時在同一個交易守門，統計請求先用一個短的可重複讀交易發布界線（`mr_ops_boundary`，那一列只鎖幾毫秒），再另開唯讀交易讀資料，所以後台跑長查詢時新行程的登記不用等；遷移 `0004_ops_fence.sql`，做法與參數見規章「營運統計」。連線池替每條連線設 `idle_in_transaction_session_timeout` 30 秒：卡在交易裡的連線由資料庫結束、鎖放掉，界線不會被它一直擋住。統計請求因此也會寫資料庫（標成下線、發布界線），用同一個連線池。【強制：`games/memory-rush/internal/store/fence_integration_test.go:TestCompleteUntilProperties`】

## 8. 優雅關機

收到 `SIGTERM`／`SIGINT`：

1. `/readyz` 改回 503，`match` 停止接受新配對（回 `SHUTTING_DOWN`）。
2. 進行中的房間照常打完（最長 90 秒 + 等待／倒數 ≈ 100 秒）；新連線仍可重連回既有房間。
3. 所有房間 CLOSED 後，等落庫佇列排空（上限 10 秒）。
4. `http.Server.Shutdown(ctx)`，關閉連線池，exit 0。
5. 總期限 `MR_SHUTDOWN_TIMEOUT`（預設 120 秒），第 1–4 步共用，任何一步都不另起自己的計時：
   - 第 2 步最多等到「總期限 − 10 秒」（留給第 3 步）；逾時則對剩餘連線送 `Error{SHUTTING_DOWN}` + 1001，再等房間結束（不超過總期限）。
   - 第 3 步最多 10 秒，也不超過總期限；排不空時記錄未落庫的局數（`unpersisted`，含正在寫的那一局）。
   - 第 4 步期限到了就強制關閉 HTTP。

【強制：L3 測試以 synctest 假時鐘驗證「關機時進行中的局會打完並落庫」（`TestGracefulShutdownFinishesRoundsAndRejectsNewMatches`）、「資料庫卡住時關機不超過總期限」（`TestShutdownStaysWithinTotalDeadline`）、「排不空時記錄未落庫局數」（`TestShutdownLogsUnpersistedMatches`）】
部署平台的 kill timeout 必須 ≥ 此值（部署時處理，見 [roadmap.md](../games/memory-rush/docs/roadmap.md)「之後」）。
