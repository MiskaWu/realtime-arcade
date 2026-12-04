# 後端規範（Go）

Go 模組化單體的結構、慣例與強制手段。版本見 [references.md](references.md) §1；規則見 [spec/game-rules.md](spec/game-rules.md)；同步見 [spec/netcode.md](spec/netcode.md)；協定見 [spec/protocol.md](spec/protocol.md)。
【強制】標出由什麼機器檢查；lint 設定細節見 [static-analysis.md](static-analysis.md)。

## 1. 結構

模組路徑 `memoryrush`（草案；上 GitHub 後改為 repo 路徑，同步改 `.golangci.yml` 與 `buf.gen.yaml`）。

| 套件 | 職責 | 可以 import | 不可以 import |
|---|---|---|---|
| `cmd/server` | 組裝、讀設定、啟動與關機 | 全部 `internal/*` | — |
| `cmd/bot` | 無頭 bot 用戶端（真實 WebSocket） | `botai`、`sim/view`、`gen/go` | `room`、`store` |
| `cmd/replay` | `verify`／`dump` 重播檔 | `sim`、`gen/go` | `room`、`store`、`api` |
| `internal/api` | HTTPS 路由、JWT、限流 | `match`、`store`、`gen/go` | `sim`（只能透過 `room`） |
| `internal/match` | 配對、bot 補位、建立房間 | `room` | `store` |
| `internal/room` | 房間 actor、連線、廣播、輸入佇列 | `sim`、`botai`、`gen/go` | `api`、`store`（落庫透過注入的介面） |
| `internal/sim/...` | 純函式模擬 | 只有純計算的標準庫 | 任何 I/O、時間、亂數、同步（見 §2.1） |
| `internal/botai` | bot 決策 | `sim/view` | `sim` 其他子套件 |
| `internal/store` | pgx + sqlc | `gen/sqlc` | `room`、`sim` |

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

`internal/sim` 允許的標準庫：`crypto/sha256`、`encoding/binary`、`math/bits`、`errors`、`fmt`（僅 `Errorf`）、`slices`、`cmp`、`hash/fnv`、`embed`、`encoding/json`（僅解析嵌入路徑檔，於 `init` 期間）。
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
- 對外：`api` 把內部錯誤對映到 `ErrorCode`（[protocol.md](spec/protocol.md) §6），`Error.message` 不含 SQL、堆疊、token。
- 不用 `panic` 做流程控制；房間 goroutine 頂層 `recover`，記錄後以 `INTERNAL` 關閉該房，其他房不受影響。

**日誌：`log/slog`**

- 只用 `slog`，JSON handler；禁止 `log`、`fmt.Print*`。【強制：`forbidigo`、`sloglint`（kv-only、snake_case 鍵、必須帶 context 的 `*Context` 方法）】
- 固定鍵：`room_id`、`match_id`、`seat`、`tick`、`player_id`（雜湊後）；不記錄 token、名稱、IP 原文。
- 熱路徑（每 tick）不記錄日誌；改用計數器。

**設定**

- 單一 `config.Config` struct，從環境變數讀（`MR_` 前綴），啟動時驗證並印出遮罩後的值；缺必要值直接結束（exit 1）。
- 規則數值**不是**設定，它們是 `internal/sim/rules.go` 的常數（[game-rules.md](spec/game-rules.md) 是唯一來源）。
- 祕密（`MR_JWT_SECRET`、`MR_DATABASE_URL`）只從環境變數來，`.env` 不進版控、受 Claude Code deny 規則保護。

## 4. goroutine 模型

```mermaid
flowchart TB
    subgraph Process["cmd/server"]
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
- Actor 永遠不阻塞在寫入上（`select` + `default`）；永遠不阻塞在 DB 上（`persist` 滿時丟棄**重播**並計數 `persist_dropped_total`，但局終結果改走同步重試路徑，最多 3 次）。
- 每個 goroutine 都有明確的擁有者與結束條件（ctx 取消或 channel 關閉）。【強制：L3 測試結束時查 `goleak` 等價檢查——Go 1.27 的 `goroutineleak` profile，見 [references.md](references.md) §1】

### 4.1 背壓與慢用戶端

| 位置 | 容量 | 滿了怎麼辦 | 指標 |
|---|---|---|---|
| 連線 `out` | 64 則 | `Error{SLOW_CONSUMER}` + 4008 關線，用戶端以快照重連 | `ws_slow_consumer_total` |
| 單次寫入 | 期限 2 秒 | 同上 | `ws_write_timeout_total` |
| 房間 `inputs` | 256 則 | reader 丟棄該則並回 `RATE_LIMITED`（4006） | `room_input_dropped_total` |
| 單連線速率 | 權杖桶 30/s | 4006 | `ws_rate_limited_total` |
| 配對 | 房間上限 `MR_MAX_ROOMS` | 503 `SERVER_BUSY` + `Retry-After` | `match_rejected_total` |
| 落庫 | 1024 | 見上 | `persist_dropped_total` |

理由見 [netcode.md](spec/netcode.md) §9：事件幀不可丟，與其補送不如重連。

## 5. 資料庫

PostgreSQL 18；pgx v5 連線池；sqlc 產生查詢；goose 管遷移（`db/migrations/NNNN_name.sql`，`-- +goose Up/Down`）。

```sql
-- 0001_init.sql（草案）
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
  PRIMARY KEY (match_id, seat)
);

CREATE TABLE replays (
  match_id uuid PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
  log      bytea NOT NULL                          -- ReplayLog（protobuf），TOAST 自動壓縮
);

-- 每日排行榜：每人取當日最高分
CREATE INDEX match_players_player_idx ON match_players (player_id) WHERE player_id IS NOT NULL;
CREATE INDEX matches_day_idx ON matches (day, id);
```

- 排行榜查詢在 D5 以 `EXPLAIN (ANALYZE, BUFFERS)` 驗證走索引，計畫存進 `perf/explain/`；資料量不足時以 `generate_series` 灌 100 萬局再量。必要時加物化視圖 `daily_best`，由落庫 goroutine 增量更新。
- 一局的落庫在單一交易內（`matches` → `match_players` → `replays`），用 `pgx.Batch`。
- 遷移只往前；`Down` 僅供本機。CI 對空資料庫跑 `goose up` → `goose down-to 0` → `goose up` 確認可重複。
- sqlc 產生碼在 `gen/sqlc/`，CI 檢查漂移（同 proto）。

## 6. 測試

| 手法 | 用在哪 | 備註 |
|---|---|---|
| 表格驅動 | 全部 | 測試名稱描述規則，不描述實作 |
| 性質測試 | `sim` 守恆、非負、RTP | 固定種子清單 + 隨機種子；失敗印種子 |
| `testing/synctest` | `room` 的計時、逾時、重連 | bubble 內不可用真實網路；L3 用 `httptest.NewTestServer` 的記憶體網路（與 coder/websocket 的組合未實測，見 [references.md](references.md) §6 第 4 項；備案見 [verification.md](verification.md) §L3） |
| Fuzz | `net` 解碼（`ClientMessage` 任意位元組）、`sim.Step`（任意輸入序列，斷言不變量） | CI 每次 30 秒；夜間 10 分鐘；發現的語料提交進 `testdata/fuzz/` |
| Benchmark | `sim.Step`、`Frame` 編碼、雜湊、廣播 | `-benchmem`；`b.ReportAllocs()`；與 `main` 以 `benchstat` 比較 |
| `testing.AllocsPerRun` | `sim.Step` 穩態 | 斷言 = 0 |

**profile 流程**：`make bench PKG=./internal/sim` 產出 `cpu.out`、`mem.out` → `go tool pprof -http` 檢視 → 結論與 profile 路徑寫進 PR（憲法第 7、8 條）。線上用管理埠 `/debug/pprof/profile?seconds=30`。

## 7. 觀測

管理埠（`MR_ADMIN_ADDR`，預設 `127.0.0.1:9090`，只綁內部介面）提供 `/metrics`（Prometheus）與 `/debug/pprof/*`（含 `goroutineleak`）。公開埠不掛這些路徑。【強制：L3 測試斷言公開埠 `/metrics` 回 404】

| 指標 | 型別 | 標籤 | 用途 |
|---|---|---|---|
| `mr_rooms_active` | gauge | — | 容量 |
| `mr_ws_connections` | gauge | — | 容量 |
| `mr_tick_duration_seconds` | histogram | — | `sim.Step` + 編碼 + 扇出的耗時 |
| `mr_tick_lateness_seconds` | histogram | — | 實際 tick 時刻與排程差（抖動） |
| `mr_frame_bytes` | histogram | `type` | 訊息大小，驗證 protocol.md §7 的估計 |
| `mr_fire_total` | counter | `result`（accepted／原因） | 防作弊觀察 |
| `mr_ws_close_total` | counter | `code` | 斷線分佈 |
| `mr_persist_duration_seconds` | histogram | — | 落庫延遲 |
| `mr_persist_dropped_total` | counter | — | 背壓 |
| `mr_desync_reports_total` | counter | — | 用戶端回報的去同步（應為 0） |
| `mr_rtp_ratio` | gauge | — | 全服累計派彩／已結算押注，長期應趨近 0.96 |

標籤不可放 `room_id`、`player_id`（基數爆炸）。【強制：L3 測試掃描 `/metrics` 輸出，任一指標序列數 > 50 即失敗】

## 8. 優雅關機

收到 `SIGTERM`／`SIGINT`：

1. `/readyz` 改回 503，`match` 停止接受新配對（回 `SHUTTING_DOWN`）。
2. 進行中的房間照常打完（最長 90 秒 + 等待／倒數 ≈ 100 秒）；新連線仍可重連回既有房間。
3. 所有房間 CLOSED 後，等落庫佇列排空（上限 10 秒）。
4. `http.Server.Shutdown(ctx)`，關閉連線池，exit 0。
5. 總期限 `MR_SHUTDOWN_TIMEOUT`（預設 120 秒）；逾時則對剩餘連線送 `Error{SHUTTING_DOWN}` + 1001，記錄未落庫的局數後結束。

【強制：L3 測試以 synctest 假時鐘驗證「關機時進行中的局會打完並落庫」】
部署平台的 kill timeout 必須 ≥ 此值（部署時處理，見 [roadmap.md](roadmap.md)「之後」）。
