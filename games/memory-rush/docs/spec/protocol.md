# 協定規格（protocol_version = 1）

訊息定義的唯一來源是 [`proto/memoryrush/v1/`](../../../../proto/memoryrush/v1/)；本檔說明 proto 檔裡寫不下的東西：傳輸、版本規則、連線流程、錯誤碼、限制與頻寬估算。
同步語意（tick 順序、預測、雜湊）在 [netcode.md](netcode.md)；規則數值在 [game-rules.md](game-rules.md)。

## 1. 傳輸分工

| 通道 | 用途 | 編碼 |
|---|---|---|
| HTTPS | 訪客登入、配對、排行榜、重播 | 預設 `application/x-protobuf`；除錯可送 `application/json`（protojson），回應格式依 `Accept` |
| WSS | 對局即時訊息 | 每個 binary frame 恰為一則 `ClientMessage` 或 `ServerMessage`；不使用 text frame；不啟用 permessage-deflate |

不啟用壓縮的理由：訊息多為數十位元組的二進位，壓縮率低，卻要為每條連線付出壓縮視窗的記憶體與 CPU。

| proto 檔 | 內容 |
|---|---|
| `common.proto` | 列舉、`Error`、`PlayerState`／`TargetState`／`BulletState` |
| `realtime.proto` | `ClientMessage`、`ServerMessage` 與其全部子訊息 |
| `api.proto` | HTTPS 請求／回應與 service 定義 |
| `replay.proto` | `ReplayLog`（重播儲存格式） |

`service` 定義只作為契約文件與 lint 對象；伺服器以 `net/http` 手寫路由（§4），不引入 RPC 框架。

## 2. 版本規則

**套件 `memoryrush.v1` 內只允許向後相容的變更**（[CONSTITUTION.md](../../../../CONSTITUTION.md) 第 4 條）：

| 允許 | 禁止 |
|---|---|
| 新增訊息、新增欄位（用新編號）、新增列舉值、新增 `oneof` 成員 | 改欄位編號或型別、改欄位名稱、重用已刪欄位的編號或名稱、刪列舉值、把既有欄位搬進或搬出 `oneof` |
| 刪除欄位（必須同時 `reserved` 編號與名稱） | 改變既有欄位的語意或單位 |

- 機器強制：CI 以 `buf breaking --against '.git#branch=main'`（`FILE` 類別）檢查；lint 用 `STANDARD`。設定見 [`buf.yaml`](../../../../buf.yaml)。
- 不相容的修改一律開新套件 `memoryrush.v2`，兩版並存到舊用戶端下線。
- 列舉零值一律為 `*_UNSPECIFIED`；接收端遇到不認得的列舉值或 `oneof` 成員必須忽略該訊息並計數，不可當機。
- `protocol_version`（`Hello`、`Welcome`、`JoinMatchRequest`）是**語意**版本：線格式相容但行為不相容時加一。伺服器不支援時回 `ERROR_CODE_UNSUPPORTED_VERSION`。
- `rules_version` 與協定版本獨立，見 [game-rules.md](game-rules.md) §13。

產生碼：`make proto` 產出 Go（`gen/go/`）、TypeScript（`games/memory-rush/web/src/gen/`，protobuf-es v2）、Python（`games/memory-rush/bots/python/gen/`）。產生碼提交進版控，CI 檢查「重新產生後無差異」。

## 3. 連線生命週期

```mermaid
sequenceDiagram
    autonumber
    participant C as 用戶端
    participant A as api / match（HTTPS）
    participant R as room（WSS）
    C->>A: POST /v1/auth/guest
    A-->>C: access_token（guest JWT）
    C->>A: POST /v1/match/join（Bearer）
    Note over A: 最長等 3 秒湊人，不足由 bot 補
    A-->>C: room_id, seat, ws_url, room_token
    C->>R: WebSocket 握手 GET /v1/ws
    C->>R: Hello{protocol_version, room_token}
    R-->>C: Welcome{seat, seed_commit, …}
    R-->>C: Snapshot{tick=0}
    loop 每 2 秒（開頭連續 5 次、間隔 150 ms）
        C->>R: Ping
        R-->>C: Pong
    end
    Note over R: COUNTDOWN 60 tick 後開始
    loop 每 tick（50 ms）
        C->>R: Fire（每秒最多 5 則）
        R-->>C: Frame{tick, events, prices}
    end
    Note over R,C: 每 20 tick 在 Frame 之後多送一則 Snapshot（含 state_hash）
    R-->>C: RoundResult{seed, results, …}
    R-->>C: Close 1000
    C->>A: GET /v1/replays/{match_id}（選用，驗牌二級）
```

規則：

- 升級之前先過每來源的連線上限（§5）：同一來源或同一區塊超量回 429、全站滿了回 503，本文是純文字；瀏覽器只看到連線失敗（1006），照斷線退避重連。還沒送 `Hello` 的連線被擠掉時直接斷線、不送 `Error`，同樣是 1006。送了 `Hello`、驗過的那一刻才被擠掉或完成握手的來源數已滿（§5）時也一樣：直接斷線（1006）、不入座，伺服器把它算進主動關線的 1006。
- 握手成功後 3 秒內沒收到合法 `Hello` → 關線（4001）。
- 同一座位的新連線通過 `Hello` 後，舊連線以 4009 關閉。
- 伺服器超過 15 秒沒收到該連線的任何訊息 → 關線（1001）。用戶端的 `Ping` 同時是保活。
- `Frame` 與 `Snapshot` 走同一條有序佇列：同一個 tick 一定先 `Frame` 後 `Snapshot`。
- `RoundResult` 送出後伺服器立即以 1000 關線，不等用戶端。用戶端在這之間送出的 `Fire`、`Ping` 可能碰到已關的連線；一局是否正常結束，只看有沒有收到 `RoundResult`、關線碼是不是 1000，送出失敗不改變這個判斷（lessons L-007）。

## 4. HTTPS API

| 方法與路徑 | 請求 → 回應 | 認證 | 備註 |
|---|---|---|---|
| `POST /v1/auth/guest` | `GuestLoginRequest` → `GuestLoginResponse` | 無 | 每個來源（IPv4 單一位址、IPv6 一個 /64，§5）每分鐘 10 次（權杖桶，超過回 429 + `Retry-After: 60`；限流表最多記 10,000 個來源） |
| `POST /v1/auth/drill?drill_id=&bot_cohort=` | `GuestLoginRequest` → `GuestLoginResponse` | Bearer（演練憑證） | 演練的 bot 登入（[platform/opsmetrics/SPEC.md](../../../../platform/opsmetrics/SPEC.md) §3）：簽出的 access token 帶演練與族群，配對時只和同一個演練同房，統計算成那個演練的 bot。憑證缺少、錯誤、不是 POST、或伺服器沒開演練登入，回應都和 `/v1/` 底下不存在的路徑一樣（404 `NOT_FOUND`），並計入失敗上限（每個來源每分鐘 10 次；來源和訪客登入相同，IPv6 以 /64 計，§5；每一次先扣、憑證對了才退回，同時送來的錯憑證也不超過上限）；到了上限連正確的憑證也是 404。成功的演練登入不扣訪客登入的額度；演練 bot 的連線和其他連線一樣過 `/v1/ws` 的每來源連線上限（§5）。憑證對了才看格式：`drill_id`、`bot_cohort` 都要符合 `[a-z0-9-]{1,40}`，不合回 400 `INVALID_ARGUMENT`。用戶端只把憑證送到 https 或本機 |
| `POST /v1/match/join` | `JoinMatchRequest` → `JoinMatchResponse` | Bearer | 長輪詢，伺服器端上限 5 秒；容量不足或逾時回 503 `SERVER_BUSY` + `Retry-After: 2`；同一位玩家在排隊中再送一次時，前一個請求回 409 `REPLACED`；已坐在進行中（尚未關線）的房間時，立即回原座位（新簽的 `room_token`），不排隊、不開新房（2026-12-05，防止同一個帳號反覆配對佔滿房間） |
| `GET /v1/leaderboard/daily?day=&limit=` | → `GetDailyLeaderboardResponse` | 無 | `day` 預設台北時區的今天（`YYYY-MM-DD`）；`limit` 預設 20、範圍 1–100；伺服器端快取 5 秒；同分依 `player_id` 排序 |
| `GET /v1/replays/{match_id}` | → `GetReplayResponse` | 無 | `match_id` 為不可猜的 UUID；內容不含個資 |
| `GET /v1/ws` | WebSocket 升級 | `Hello.room_token` | 檢查 `Origin`；升級之前過每來源的連線上限（§5） |
| `GET /healthz`、`GET /readyz` | 純文字 | 無 | 存活／就緒；關機排空期間 `/readyz` 回 503 |

管理埠（另一個只綁內部介面的 listener）：`/metrics`、`/debug/pprof/*`（含 `goroutineleak`）。細節見 [docs/backend.md](../../../../docs/backend.md) §7。

**網址的基準（服務根）**（2026-12-08：擁有者決定第一個對外網址是 `https://<網域>/memory-rush/`，之後大廳接手網站根目錄時遊戲網址不變）

- 上表的路徑是**伺服器看到的路徑**。一款遊戲可以掛在網址前綴底下，由前面的代理剝掉前綴再轉給伺服器（部署包站台設定的 `handle_path /<遊戲 id>/*`）；伺服器不知道、也不需要知道前綴。
- 用戶端把前綴所在的位址叫「服務根」：瀏覽器是頁面的 `document.baseURI`（頁面在 `https://<網域>/memory-rush/` 時就是它，在根目錄時是 `https://<網域>/`）；bot 是 `--base` 參數，結尾沒有 `/` 時補上。
- 用戶端送出的每個 HTTPS 請求都用**相對參照**（`v1/auth/guest`、`v1/match/join`，不以 `/` 開頭），對服務根解析（RFC 3986 §5）。以 `/` 開頭的路徑會跳回網站根目錄，掛在前綴底下就打錯地方。
- `JoinMatchResponse.ws_url` 也是對服務根解析的參照，伺服器給 `v1/ws`；用戶端解析後把 `http`／`https` 換成 `ws`／`wss`。頁面在 `https://<網域>/memory-rush/` 時連到 `wss://<網域>/memory-rush/v1/ws`。之後房間搬到別的主機時可以給絕對網址（`wss://…`），同一條解析規則照樣適用。
- 相容性（憲法第 4 條）：這是 `ws_url` **值**的語意變更（`/v1/ws` → `v1/ws`），欄位編號與型別不變；`buf breaking` 只驗後者。照這條規則解析的用戶端在根目錄部署時，兩種值都連到 `/v1/ws`，原本以頁面網址解析的舊網頁在根目錄也一樣；把基底網址和路徑直接相接的用戶端會拼出錯的網址。改的時候（2026-12-08）還沒上線、沒有外部用戶端，前端與 repo 內的 Go、Python bot 在同一個變更裡一起改成照規則解析，所以沒有相容期。
- 頁面網址要以 `/` 結尾：`/memory-rush` 的服務根會落在網站根目錄，由前面的代理轉址到 `/memory-rush/`。前端建置出的資產路徑同樣相對於頁面（Vite 的 `base: './'`），所以入口只有服務根本身與它底下的 `index.html`。

**Token**

| Token | 演算法 | 效期 | Claims |
|---|---|---|---|
| `access_token` | HS256 | 24 小時 | `sub`（player_id）、`name`、`iat`、`exp`、`iss` |
| `room_token` | HS256 | 180 秒 | `sub`、`room`、`match`、`seat`、`exp` |

Token 不放在 URL（會進存取日誌），`room_token` 只經由 `Hello` 傳送。密鑰來自環境變數，長度至少 32 位元組。

**顯示名稱**：伺服器去掉控制字元與格式字元（例如零寬空白）、修掉前後空白，截到 16 個字元；結果是空字串時改用 `Guest-NNNN`。不拒絕請求。

## 5. 訊息一覽與限制

用戶端 → 伺服器：

| 訊息 | 時機 | 頻率上限 |
|---|---|---|
| `Hello` | 連線後第一則 | 一次 |
| `Fire` | 玩家開火 | 每 4 tick 一則被接受；超過者回 `FireRejected` |
| `Ping` | 時鐘同步與保活 | 每秒 10 則 |

伺服器 → 用戶端：

| 訊息 | 對象 | 時機 |
|---|---|---|
| `Welcome` | 單一連線 | `Hello` 通過後 |
| `Snapshot` | 單一連線（連線時）／全房（每 20 tick） | 見 [netcode.md](netcode.md) §8 |
| `Frame` | 全房共用同一份位元組 | 每 tick |
| `FireRejected` | 開火者 | 開火被拒 |
| `Pong` | 發送者 | 回應 `Ping` |
| `RoundResult` | 全房 | tick 1800 |
| `Error` | 單一連線 | 關線前的最後一則 |

`Frame.events` 內的事件順序即 tick 內的規範處理順序（[netcode.md](netcode.md) §2），接收端必須依序套用。

| 限制 | 值 | 違反時 |
|---|---|---|
| 用戶端單則訊息大小 | 1024 位元組（`SetReadLimit`） | 1009 |
| 用戶端訊息速率 | 每連線每秒 30 則（權杖桶，容量 30） | 4006 |
| 無法解碼、未知 `oneof`、`Hello` 重複 | — | 4003 |
| 伺服器單則訊息大小（設計上界） | 8 KiB（最壞情況的 `Snapshot` 約 4.8 KiB） | 視為程式錯誤，測試斷言 |
| 每個來源的同時連線 | 16 條（含還沒送 `Hello` 的） | 升級之前回 429 |
| 有完成握手的連線的來源數 | 全站 512；同一個區塊 64 | 升級之前回 503（全站）、429（區塊）；送 `Hello` 時才滿的，驗完 `room_token` 後直接斷線、不進房 |
| 還沒完成握手的連線 | 全站 2,048；同一個區塊 256 | 不拒絕新的：區塊滿了擠掉這個區塊最舊的那條，全站滿了擠掉未完成握手最多的區塊裡最舊的那條，直接斷線 |

每來源上限（#114 P-01、P-02，`platform/sourcelimit`）：來源是 IPv4 的單一位址、IPv6 的一個 /64，區塊是 IPv4 /24、IPv6 /48；位址照驗收 E4 取（連線的對端，對端是受信任的代理時才改用它覆寫的 `X-Real-IP`）。「完成握手」是 `Hello` 的 `room_token` 驗過、房間與座位也對得上。表上的連線數值是啟動設定 `MR_CONN_PER_SOURCE`、`MR_CONN_MAX_SOURCES`、`MR_CONN_BLOCK_SOURCES`、`MR_CONN_PENDING`、`MR_CONN_BLOCK_PENDING` 的預設值（正式值）；區塊的不得大於全站的。只有測試、壓測與演練（用戶端都從同一個位址連）才調高。連線總數的上界是 `MR_CONN_PENDING + MR_CONN_MAX_SOURCES × MR_CONN_PER_SOURCE`（2,048 + 512 × 16 = 10,240 條）。每個來源的同時連線在 2026-12-15 由 4 調成 16（擁有者拍板：同一間辦公室或同一個 Wi-Fi 的第 5 人原本連不上，演練時一台機器也只能開 4 個 bot）；每條連線的記憶體還沒量過，來源數同步調成原本的 1/4（全站 2,048 → 512、同一區塊 256 → 64），上界不變。代價是全站同時最多 512 個不同的來源，500 房 × 4 席的設計容量在每位玩家各自一個來源時坐不滿。

## 6. 錯誤碼

| `ErrorCode` | HTTP 狀態 | WS 關線碼 | 用戶端處理 |
|---|---|---|---|
| `UNAUTHENTICATED` | 401 | 4001 | 重新登入後重試 |
| `INVALID_ARGUMENT` | 400 | 4003 | 不重試，回報錯誤 |
| `UNSUPPORTED_VERSION` | 426 | 4004 | 提示重新整理頁面 |
| `ROOM_NOT_FOUND` | 404 | 4005 | 回大廳重新配對 |
| `ROOM_FULL` | 409 | 4005 | 回大廳重新配對 |
| `RATE_LIMITED` | 429 | 4006 | 退避後重試 |
| `SERVER_BUSY` | 503 | — | 退避後重試（帶 `Retry-After`） |
| `SLOW_CONSUMER` | — | 4008 | 立刻重連，以快照恢復 |
| `REPLACED` | 409 | 4009 | 不重連（同座位已有新連線；HTTP 用在同一位玩家重複配對） |
| `SHUTTING_DOWN` | 503 | 1001 | 本局照常打完；之後配對會被導到新實例 |
| `NOT_FOUND` | 404 | — | 顯示找不到 |
| `INTERNAL` | 500 | 1011 | 回報錯誤；可重試一次 |

HTTP 非 2xx 的回應本文一律是 `Error`（`/v1/ws` 在升級之前被每來源上限擋下的 429、503 除外，本文是純文字；§3）。WebSocket 在關線前先送一則 `ServerMessage{error}`，再以對應關線碼關閉；關線原因字串只放列舉名稱。
`Error.message` 不得包含個資、token、SQL 或堆疊。

`RejectReason`（`FireRejected`）不屬於錯誤：它是正常對局的一部分，用戶端回滾預測即可（[netcode.md](netcode.md) §6）。

## 7. 頻寬估算

以下為依 proto3 編碼規則手算的**估計值**，D5 以實測取代（README 指標表）。

| 訊息 | 估計大小（位元組） | 說明 |
|---|---|---|
| 空 `Frame` | 22 | 外層 2 + tick 3 + prices 17（5 個 varint，各 2–3） |
| `BulletFired` 事件 | 19 | 含兩層外包 4 |
| `Hit` 事件 | 20 | 含命中座標 |
| `Spawned` 事件 | 14 | |
| `BulletExpired` 事件 | 7 | |
| `Snapshot`（典型：40 目標、40 子彈） | ≈ 1 400 | 玩家 4 × 45 + 目標 40 × 12 + 子彈 40 × 18 + 其他 40 |
| `Snapshot`（最壞：140 目標、160 子彈） | ≈ 4 800 | |
| `Fire`（上行） | 13 | |

單一用戶端、四人全速開火時的下行：

| 項目 | 每秒位元組 |
|---|---|
| 20 則 Frame 的固定部分 | 440 |
| 開火事件 20 × 19 | 380 |
| 命中事件 ≤ 20 × 20 | 400 |
| 生成事件 ≈ 4.7 × 14 | 66 |
| 每秒一則 Snapshot | ≈ 1 400 |
| **應用層合計** | **≈ 2.7 KB/s** |
| WebSocket 標頭（21 則 × 2–4） | ≈ 60 |
| TLS 紀錄與 TCP/IP 標頭（21 個封包 × 約 65） | ≈ 1 400 |
| **線上合計** | **≈ 4.2 KB/s（約 34 kbps）** |

上行：5 則 `Fire` + 0.5 則 `Ping` ≈ 70 B/s（應用層）。

觀察：每秒的全量快照佔應用層流量的一半。已知的最佳化（未排入 v1）：平時每秒只送雜湊（約 12 位元組），全量快照改為每 5 秒或僅在雜湊不符時由用戶端索取。

## 8. 多語言相容性

同一份 proto 產出三種語言的程式碼：Go 伺服器、TypeScript 前端、Python bot（`games/memory-rush/bots/python/`，約百行，使用 `protobuf` 與 `websockets` 套件）。
Python bot 跑完一局並斷言收到 `RoundResult`、且 `sha256(seed) == seed_commit`，作為跨語言相容的冒煙測試（`make bot-py`，見 [docs/verification.md](../../../../docs/verification.md) §L3）。
