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

## 9. GM 監聽（唯讀的局紀錄查詢）

GM 後台的客服查一位玩家的局紀錄用（[ADR-0005](../../../../docs/adr/0005-gm-backoffice.md) 決策 4 的局紀錄連接埠與決策 11；[ADR-0006](../../../../docs/adr/0006-platform-to-game-link.md) 決策 2、5、6、8、9）。搶記憶體沒有跨局的積分：每局每人從 1000 起算（[game-rules.md](game-rules.md)「起始籌碼」），資料庫只存每局結束時的座位快照與那局的結算、退款，GM 沒有東西可以調整。所以這個監聽**只讀**：沒有寫入路由，不改資料庫的任何一列，不加表、欄或索引。驗收條件在 [g-mr-gm-lookup](../../../../docs/acceptance/g-mr-gm-lookup.md)。

不改規則（`rules_version` 不變）、不改玩家的協定（proto 不動）：這是新的內部 HTTP 監聽，玩家碰不到。

走 `platform/svclink` 的雙向憑證監聽，身分 `memory-rush.<MR_PROJECT>.internal`，憑據 `/run/secrets/svc`（和統計監聽同一份），但各開一個監聽、各自的連線計數，灌一個擠不到另一個。公開埠與管理埠沒有這些路徑（404）。

- **開不開**：有 `MR_GM_PORT`、而且 `MR_STAGE=next`（預備站）才開。`MR_STAGE=prod` 或沒設，給了也不開，其他 GM 設定都不看，啟動時記一筆警告寫明原因。這是決策 5 三道各自擋的其中一道；另外兩道是正式範本沒有這些變數（`per-env.sh` 不收正式環境的列），以及正式環境的 GM 不接任何遊戲（ADR-0005 決策 5）。`MR_STAGE` 只收 `next`、`prod` 或不設，其他值伺服器不啟動。沒設當正式：漏設環境時是關，不是開。
- **憑據過期**：伺服器照常啟動、照常收玩家，這個監聽和統計監聽都不開，記一筆 Error；GM 那一側看到的是連不上。整組重發並重新部署之後才會再開。憑據的其他問題（讀不到、別款的、還沒生效、私鑰對不上）照舊不啟動。
- **誰能呼叫**：握手時只收 `gm.<MR_PROJECT>.internal` 的用戶端憑證（svclink 的控制範圍），綁在自己在 edge 網段的位址（決策 9），不綁專案網路那一側。沒有權杖。
- **只有讀取路由**（`svclink.Read`）：沒有冪等鍵與預期位子的前置條件。兩個位子連同一個資料庫，查到哪個位子結果都一樣。
- **資料庫只讀**：每次查詢在 `READ ONLY` 交易裡、帶 2 秒的陳述式等待上限（`SET LOCAL statement_timeout`），用伺服器原本的連線池，不另開資料庫帳號。整個請求另有 2 秒的總期限，從佔到查詢名額算起，包含向連線池借連線的等待：連線池被落庫佔滿時，GM 等滿 2 秒拿到 503 `unavailable`，不會一直掛著。
- **查得到哪些局**：只有已經落庫的局。進行中的局還沒有紀錄；剛結束的局由非同步落庫器寫入，通常幾秒內查得到；落庫失敗的局本來就沒有紀錄。被統計守門擋下的局（`matches.ops_fenced`）照樣查得到：守門只管統計完不完整，不影響局本身；這種局沒有寫結算與退款，明細的兩個陣列是空的。bot 的座位（`player_id` 是 NULL）不會被查到。演練玩家（§4 演練登入建的玩家，`players.drill_id` 有值）是資料庫裡真的玩家列，用他的玩家編號照樣查得到；回應不帶演練欄位，GM 從回應分不出是不是演練。
- **回什麼**：只回被查的那位玩家自己座位的資料。清單：局號、結束時間、規則版本、座位、分數、期末籌碼、押注總額、派彩總額。一局的明細另加這個座位的每一筆結算（`client_seq`、時刻、押注、派彩、目標種類、build 版本）與退款（`client_seq`、時刻、金額、build 版本）。
- **不回什麼**：能識別真人的資料一概不回。資料庫本來就沒有連線位址與裝置資訊（`players` 只有編號、名稱、建立時間與演練欄位），回應也不會有；另外不回玩家名稱（玩家自己打的字，可能是真名）、玩家的建立時間、演練欄位、同局其他座位的玩家編號與數字、種子與種子承諾。驗算用公開的 `GET /v1/replays/{match_id}`（§4，本來就公開、內容不含個資）；回應只帶局號，不另組連結：驗算要的連結由 GM 這一側用公開的重播網址加局號自己組（ADR-0005 決策 4），遊戲不回網址。
- **上限**（決策 6，遊戲自己擋，不信 GM 已經檢查過）：請求的範圍超出時回 400，不自動縮小範圍；同時數與每小時次數到頂回 503 `busy`；明細讀出超過 500 筆回 503 `unavailable`。
  - 時間範圍：`from`、`to` 是台北時區的日期（`YYYY-MM-DD`，比對 `match_players.day`），含頭尾最多 7 天；`to` 不晚於今天，`from` 不早於今天往前 90 天，`from` 晚於 `to` 也是 400。兩個都沒給時是最近 7 天（含今天）；只給一個是 400。
  - 筆數：清單一次最多 50 局，新的在前（結束時間、局號）；還有更舊的時回 `next` 游標，GM 帶 `before=<游標>` 再查一次，那一次也算一次查詢。游標是不透明字串，伺服器驗格式，範圍照舊受上面的限制。游標只能縮小結果：它只是「比這一局舊」的條件，日期範圍與玩家編號照樣套用，偽造或拿別人的游標查到的仍只是這位玩家在範圍內的局。
  - 一局的明細：一個座位一局最多 450 筆結算加退款（`ROUND_TICKS / FireCooldown` = 1800 / 4，每一發被接受的開火結算或退款恰好一次）。讀出超過 500 筆視為資料異常，回 503 `unavailable`、記 Error，不回半截。
  - 頻率：每個行程同時最多 2 個查詢在跑，多的立刻回 503 `busy`（不排隊）；每小時最多 `MR_GM_LOOKUPS_PER_HOUR` 次，到頂回 503 `busy`（預設 600，寫死的天花板 3,600；不是正整數或超過天花板，伺服器不啟動）。每個行程各算一份，在記憶體裡；GM 那一側另有每個帳號每小時 60 次（ADR-0005 決策 11）。
- **收到停機訊號最先關**：在排空房間之前關（統計監聽照舊在最後一步和公開埠、管理埠一起關）。只讀，沒有寫到一半的東西。
- **日誌**：每次查詢記一筆 Info：路由、玩家編號、範圍或局號、回了幾筆、耗時，不記回應的數字。誰查的、為什麼查記在 GM 的稽核紀錄（ADR-0005 決策 11），遊戲這邊不知道是哪個 GM 帳號。
- **編碼**：JSON（`application/json`）。只有 GET，沒有本文。查詢參數多一個、少一個必要的、重複、格式不合（玩家編號要小寫的 UUID、局號同）都是 400 `{"result":"invalid"}`。局號在路徑裡，`.` 與 `..` 都不是 UUID：沒編碼的會先被路由器正規化成轉址（307），編碼過的（`%2E%2E`）回 400，兩種都不碰資料庫。時間是 RFC 3339 的 UTC、毫秒；數字都是整數。

| 方法與路徑 | 請求 | 回應 |
|---|---|---|
| `GET /gm/v1/matches?player=<p>[&from=<日>&to=<日>][&before=<游標>]` | `player` 必填 | 200 `{"matches":[{"match","ended_at","rules_version","seat","score","chips","wagered","paid_out"}…],"next":"<游標>"}`，沒有更舊的就沒有 `next`；範圍內沒有局是空陣列（不分有沒有這位玩家）；參數不合或超過上限 400 `{"result":"invalid"}`；同時數或每小時次數到頂 503 `{"result":"busy"}`；資料庫出錯、逾時或資料異常 503 `{"result":"unavailable"}` |
| `GET /gm/v1/matches/{match}?player=<p>` | 局號與玩家編號都要；局的結束日期也受 90 天的限制 | 200 清單那一列的欄位，加 `"settlements":[{"seq","at_ms","bet","payout","target","build"}…]` 與 `"refunds":[{"seq","at_ms","amount","build"}…]`（依 `client_seq`）；這位玩家沒坐這一局或超過 90 天 404 `{"result":"not_found"}`；其餘同上 |

請求與回應的樣例在 `platform/gm/testdata/matchlink_examples.json`，GM 的轉接器與這裡的處理程式共用，兩邊都只認樣例上的形狀；不在樣例上的回應，GM 一律當成「查不到確定的結果」。

**對真實訪客資料的影響**：正式站的資料庫完全不碰（上面三道擋）。預備站（專案 `arcade-next`，資料庫在自己的持久卷、和正式站分開）只讀：不加表、欄或索引，不改任何一列。既有的 `match_players_day_idx`（`day, player_id, score`）就夠用：PostgreSQL 18 對開頭欄位的範圍條件逐日跳著找（skip scan）。2026-12-16 在本機的 18.7 用合成資料量過：120 萬座位、30 萬局、60 天，最常玩的玩家 7 天 741 座，查清單 3 毫秒、7 次索引搜尋；一般玩家 0.15 毫秒。正式的四個查詢（`db/queries/gm.sql`）由 `make explain` 從查詢檔直接取來量，結果在 `perf/explain/`：清單走 `match_players_day_idx`，明細的結算與退款各走 `mr_settlements_key`、`mr_refunds_key`。新增的曝光在 ADR-0006 的類 B：GM 那條連線被冒用時讀得到預備站真人的局紀錄（玩家編號與數字，不含名稱），受上面的範圍與頻率上限。

**撤回**：刪掉預備站的 `memory-rush MR_GM_PORT` 與 GM 的 `MR_GM_MEMORY_RUSH_PORT` 這一對（`per-env.sh` 要求成對），下次部署就關；沒有遷移、沒寫過任何一列，資料庫不用還原。GM 那側的查詢紀錄在記憶體，重新部署就清空。程式整個退掉也只是退掉 PR，沒有資料要清。

**已知限制**：

- 玩家在遊戲畫面上看不到自己的玩家編號與局號（三款都一樣），客服要先拿到玩家編號才能查。要在畫面上露出是介面變更，照 `docs/ui-design.md` 另立一項。
- 不能用名稱查：名稱不唯一，又是玩家自己打的字。
- 搶記憶體的資料沒有保留期限，這個監聽不改變它，只限制 GM 看得到最近 90 天。
- 每小時上限是每個行程各算一份，兩個位子合計最多兩倍。
- 誰查過真人的局紀錄只記在 GM 的稽核紀錄，而它目前在記憶體：每次部署就清空，查過的痕跡跟著消失，要等 GM 的稽核改成持久的儲存才補上（和 ADR-0005 決策 11 寫的是同一個缺口）。遊戲這邊的 Info 日誌只有玩家編號與範圍，沒有 GM 帳號。
