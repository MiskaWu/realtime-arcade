# 百家樂協定規格（protocol_version = 1）

訊息定義的唯一來源是 [`proto/baccarat/v1/`](../../../../proto/baccarat/v1/)；本檔說明 proto 檔裡寫不下的東西：傳輸、版本規則、連線流程、各訊息什麼時候送、錯誤碼與關線碼、上限。
牌桌的狀態、下注檢查與重連語意在 [table.md](table.md)（本檔的訊息對應 table §11 的抽象名稱）；規則數值在 [game-rules.md](game-rules.md)。

`TestProtocolDocCoversProto` 檢查 proto 檔裡每一則訊息、每一個錯誤碼都在本檔出現；`TestCloseTableMatchesProtocolDoc` 與前端的 session 測試檢查 §6.2 的關線碼表和兩端的程式逐列一致。

## 1. 傳輸分工

| 通道 | 用途 | 編碼 |
|---|---|---|
| HTTPS | 訪客登入、健康檢查 | 預設 `application/x-protobuf`；除錯可送 `application/json`（protojson），回應格式依 `Accept` |
| WSS | 牌桌即時訊息 | 每個 binary frame 恰為一則 `ClientMessage` 或 `ServerMessage`；不使用 text frame；不啟用 permessage-deflate |

不啟用壓縮：訊息多為數十位元組的二進位，壓縮率低，每條連線卻要付壓縮視窗的記憶體。

| proto 檔 | 內容 |
|---|---|
| `common.proto` | 列舉（`Area`、`TablePhase`、`BetState`、`BetRejectReason`、`VoidReason`、`PauseReason`、`ErrorCode`）、`Error`、`Bet`、`BetReturn`、`DealtCard`、`AreaTotal` |
| `realtime.proto` | `ClientMessage`、`ServerMessage` 與其全部子訊息 |
| `api.proto` | HTTPS 請求／回應與 `service AuthService` |

`service` 定義只作為契約文件與 lint 對象；伺服器以 `net/http` 手寫路由（§4），不引入 RPC 框架。

部署時整個服務掛在網址前綴底下（預備環境是 `/baccarat/`），由前面的反向代理剝掉前綴再轉給伺服器；本檔的路徑都是剝掉前綴之後的。

## 2. 版本規則

**套件 `baccarat.v1` 內只允許向後相容的變更**（[CONSTITUTION.md](../../../../CONSTITUTION.md) 第 4 條），`make proto-check` 以 `origin/main` 為基準跑 `buf breaking`：

| 允許 | 禁止 |
|---|---|
| 新增訊息、新增欄位（用新編號）、新增列舉值、新增 `oneof` 成員 | 改欄位編號或型別、改欄位名稱、重用已刪欄位的編號或名稱、刪列舉值、把既有欄位搬進或搬出 `oneof` |

- 接收端遇到不認得的欄位照 proto3 忽略；不認得的列舉值當成 `*_UNSPECIFIED` 處理，不可當機。
- `protocol_version`（`Hello`、`TableSnapshot`）是**語意**版本：線格式相容但行為不相容時加一。伺服器只接受目前的版本，不符時以 4004 關線（§6.2），用戶端提示重新整理頁面。
- 新增關線碼時，舊的用戶端照「表外的關線碼」處理：保留憑證、照退避重連（§6.2）。所以新的關線碼只能用在「照退避重連」是安全預設的情況；要用戶端做別的事，就要先發新版用戶端。

## 3. 連線生命週期

```mermaid
sequenceDiagram
    participant C as 用戶端
    participant A as HTTPS
    participant T as 牌桌（WSS）
    C->>A: POST /v1/auth/guest
    A-->>C: GuestLoginResponse{access_token, expires_at, ws_url}
    C->>T: GET v1/ws（升級）
    C->>T: Hello{protocol_version, access_token}
    T-->>C: TableSnapshot
    loop 每局
        T-->>C: RoundOpened / TableTotals / BettingClosed / Dealt / RoundResult / MyResult …
        C->>T: PlaceBet / Ping
        T-->>C: BetAccepted / BetRejected / Pong
    end
    T-->>C: Error + 關線（§6.2）
```

1. **登入**：`POST /v1/auth/guest` 拿到訪客憑證（24 小時）。積分在第一次進桌時才發（[game-rules.md](game-rules.md) §6），只登入不進桌的不佔帳本。用戶端把憑證存在 `localStorage`（讀寫失敗就只放記憶體），剩不到 60 秒就過期的不用、重新登入。
2. **升級**：連 `ws_url`（對服務根解析的相對參照，伺服器給 `v1/ws`，演練登入給演練桌 `v1/ws/drill`；以 `/` 開頭會讓掛在前綴底下的用戶端連到網站根目錄）。伺服器檢查 `Origin`：沒設定白名單時只允許同源。白名單是啟動設定 `MR_ALLOWED_ORIGINS`（逗號分隔的主機樣式，照 websocket 套件的比對方式）；裡面有會放行任何網站的樣式（`*`、`*.*`、`*://*` 這類，判斷方法是連保留的不存在網域 `.invalid` 都比對得到）或寫錯的樣式時，伺服器不啟動（#114 的 P-08）。啟動日誌的設定摘要寫出白名單，沒設定時寫「只允許同源」。升級之前先過每來源的連線上限（§5.3）：同一來源或同一區塊超量回 429、全站滿了回 503，瀏覽器只看到連線失敗；還沒送 `Hello` 就被擠掉的連線直接斷線、不附關線碼。用戶端兩種都照斷線處理（1006）：保留憑證、退避後重連。
3. **握手**：升級成功後 **3 秒內**必須送出第一則訊息，而且必須是 `Hello`。逾時以 4002 關線（不是 4001：憑證沒有問題，用戶端要保留憑證重連）；第一則不是 `Hello` 或解不開以 4003 關線；版本不符 4004；憑證驗不過 4001，憑證是真的但不屬於這張桌（演練 bot 的憑證拿到真人桌，或訪客的憑證拿到演練桌）也是 4001、不入座。憑證只經由 `Hello` 傳送，不放在網址（會進存取日誌）。
4. **進桌**：`Hello` 通過後伺服器讓玩家入座（帳本也記為在座，table §5「全桌額度」與 game-rules §6），送出第一則 `TableSnapshot`。重連也一樣：快照是重連後唯一的對時依據（table §9）。坐不下以 4005 關線：牌桌坐滿、同一區塊在這張真人桌已經坐了 `SEATS_PER_BLOCK` 位（[table.md](table.md) §1「同一區塊的座位上限」，入座與帳本之前就擋），或帳本沒有可以移除的玩家。
5. **同一位玩家的新連線**：新連線通過 `Hello` 並入座後，舊連線以 4009 關線（舊分頁顯示「在別的分頁開著」，等玩家按「在這裡繼續」，不自動重連，否則兩個分頁會互踢）。
6. **進行中**：用戶端送 `PlaceBet`、`Ping`；伺服器送廣播與給本人的回覆（§5）。
7. **閒置**：伺服器 15 秒沒收到用戶端任何訊息就以 1001 關線（不附 `Error`）。用戶端開頭連續送 5 次 `Ping`、間隔 150 ms（取時鐘樣本），之後每 2 秒一次；自己 15 秒沒收到任何訊息就斷線重連。
8. **排空關機**（table §10）：本局打完、停桌後，每條連線先**依序送完已排入的訊息**（最後一局的結果、個人結果、停桌通知），再送 `Error{SHUTTING_DOWN}` 並以 1001 關線；整段共用一次 2 秒的寫出期限。程序要等每條連線都送完並關線（或關機總期限到了）才結束，否則還在送的結果會跟著程序消失。其他原因的關線直接丟掉還沒送出的訊息（§6.2「先送完佇列」欄）。
9. **重連**：用戶端照退避（0.5、1、2、4、8 秒，之後每次 8 秒）重連，收到快照就從頭算。重連不補送沒收到回覆的注（table §9）。

## 4. HTTPS API

| 方法與路徑 | 請求 → 回應 | 說明 |
|---|---|---|
| `POST /v1/auth/guest` | `GuestLoginRequest` → `GuestLoginResponse` | 顯示名稱 1..16 個字元，去掉控制字元與前後空白；空的由伺服器產生 `Guest-NNNN`。本文上限 4 KiB、5 秒內要讀完。同一個來源位址每分鐘最多 10 次（`MR_GUEST_PER_MIN`），超過回 429 與 `Retry-After: 60` |
| `POST /v1/auth/drill?drill_id=<演練>&bot_cohort=<族群>` | `GuestLoginRequest` → `GuestLoginResponse` | 演練 bot 的登入（[platform/opsmetrics/SPEC.md](../../../../platform/opsmetrics/SPEC.md) §3），帶 `Authorization: Bearer <演練憑證>`；本文、名稱規則與回應同訪客登入，玩家編號帶演練身分（`bot.<演練>.<族群>.<UUID>`）。憑證缺少、錯誤或伺服器沒開演練登入，一律回和「其他 `/v1/…`」相同的 404，並計入每個來源每分鐘 10 次的失敗上限；到了上限連正確的憑證也回同樣的 404（不回 429，看不出這個端點存在）。憑證對了，演練編號或族群不合 `^[a-z0-9-]{1,40}$` 回 400。成功不計入，也不受訪客登入的次數上限。回應的 `ws_url` 是演練桌 `v1/ws/drill`；伺服器沒有演練桌（沒給演練憑證）時演練登入也不開 |
| `GET /v1/ws` | WebSocket 升級 | 真人桌，見 §3；只收訪客的憑證，演練 bot 的憑證以 4001 關線 |
| `GET /v1/ws/drill` | WebSocket 升級 | 演練桌（[platform/opsmetrics/SPEC.md](../../../../platform/opsmetrics/SPEC.md) §9「演練與真人不同房」）：規則同 §3、和真人桌共用每來源的連線上限，只收演練登入的憑證，訪客的憑證以 4001 關線。伺服器沒有演練桌時和「其他 `/v1/…`」一樣 404 |
| `GET /healthz` | 純文字 `ok` | 程序活著 |
| `GET /readyz` | 純文字 | 可以接新玩家時 200；排空中或牌桌停了 503（新玩家不再分到這個程序） |
| 其他 `/v1/…` | `Error{NOT_FOUND}` | 404 |
| 其他路徑 | 前端靜態檔 | — |

錯誤一律回 `Error` 本文（§6.1），`message` 只放列舉名稱，不含個資或堆疊。

## 5. 訊息一覽與上限

### 5.1 用戶端 → 伺服器（`ClientMessage`）

| 訊息 | table §11 | 何時 | 伺服器怎麼處理 |
|---|---|---|---|
| `Hello` | Hello | 連線後第一則，只能一次 | §3；第二次以 4003 關線 |
| `PlaceBet` | PlaceBet | 收注中，按確認時 | 照 table §5 的檢查順序回 `BetAccepted` 或 `BetRejected`；`bet_id` 不是 16 位元組以 4003 關線；牌桌的輸入佇列滿了直接回 `BetRejected{BUSY}`（table §8） |
| `Ping` | Ping | 見 §3 第 7 步 | 立刻回 `Pong`，原樣帶回 `client_time_ms` |

### 5.2 伺服器 → 用戶端（`ServerMessage`）

| 訊息 | table §11 | 對象 | 何時 |
|---|---|---|---|
| `TableSnapshot` | TableSnapshot | 本人 | `Hello` 通過、入座後的第一則；重連也一樣（table §9）。`last_result` 是「自己有注、還沒看過的最近一局結果」：玩家離線時結算的那局，回來的第一份快照一定附上，不論當下牌桌在開局、結果展示或停桌；附過一次就不再附。結果展示中、本局自己也有注時，附的是本局的結果 |
| `RoundOpened` | RoundOpened | 全桌 | 開局：局號、承諾（`sha256(seed)`）、截止時刻 |
| `BetAccepted` | BetAccepted | 本人 | 注被接受（已扣積分）；重送的回覆帶 `resent` |
| `BetRejected` | BetRejected | 本人 | 注被拒，附 `BetRejectReason`（table §5）；`BET_ID_CONFLICT`、`ROUND_MISMATCH`、`TOO_MANY_BETS`、`BUSY` 表示這則訊息沒有被處理 |
| `BetPending` | BetPending | 本人 | 重送時第一筆扣款還在處理中。第一版的帳本是同步的，不會送出；用戶端要能處理 |
| `TableTotals` | TableTotals | 全桌 | 各區合計與人數，最多每 500 ms 一次（合併廣播，table §8） |
| `BettingClosed` | BettingClosed | 全桌 | 截止 |
| `Dealt` | Dealt | 全桌 | 依翻牌順序的牌、各張的翻牌時刻、勝方與點數 |
| `RoundResult` | RoundResult | 全桌 | 種子、勝方、結果展示到什麼時候、各區派彩合計 |
| `MyResult` | MyResult | 本人 | 結算後，只送給本局有注、而且在線上的玩家；離線的玩家改在下一份快照的 `last_result` 拿到 |
| `RoundVoided` | RoundVoided | 全桌 | 作廢：原因與種子（作廢也公開種子） |
| `TablePaused` | TablePaused | 全桌 | 停桌，原因改變時才再送 |
| `Pong` | Pong | 本人 | 回 `Ping` |
| `Error` | — | 本人 | 伺服器關線之前，若這個關線原因有錯誤碼（§6.2） |

### 5.3 上限

每一列的數字和程式的常數逐列對照（`games/baccarat/internal/table` 的 `TestLimitsMatchProtocolDoc`，連線數與訪客登入在 `internal/app` 的 `TestSourceLimitsMatchProtocolDoc`）：改了一邊，另一邊的測試會紅。

| 項目 | 上限 | 超過時 |
|---|---|---|
| 單則訊息大小 | 1,024 位元組 | 伺服器關線（websocket 套件以 1009 結束讀取） |
| 握手 | 3 秒內送 `Hello` | 4002 |
| 每位玩家的上行訊息速率 | 每秒補 10 則、最多存 20 則；額度以玩家計、放在牌桌層，重連不重新給滿（table §8） | 4006 |
| 每條連線的送出佇列 | 64 則 | 4008，該玩家的注照常結算，重連後從快照取回 |
| 單則送出的寫出期限 | 2 秒 | 直接斷線（不附 `Error`） |
| 閒置 | 伺服器 15 秒沒收到任何訊息 | 1001（不附 `Error`） |
| 座位 | 每桌 `TABLE_SEATS` = 100 位（[table.md](table.md) §3） | 4005 |
| 同一區塊在同一張真人桌的座位 | 16 位（[table.md](table.md) §1、§3 `SEATS_PER_BLOCK`；以玩家計） | 入座之前以 4005 關線，不入座、不佔帳本 |
| `bet_id` | 16 位元組；每位玩家每局 `BET_IDS_PER_ROUND` = 64 個、每桌每局 6,400 個（`TABLE_SEATS` × `BET_IDS_PER_ROUND`）（table §5 檢查 3） | 長度不對 4003；個數超過回 `TOO_MANY_BETS` 或 `BUSY` |
| 每個來源的同時連線 | 16 條（含還沒送 `Hello` 的） | 升級之前回 429 |
| 有完成握手的連線的來源數 | 全站 128；同一個區塊 16 | 升級之前回 503（全站）、429（區塊）；送 `Hello` 時才滿的，驗完憑證後直接斷線、不入座 |
| 還沒完成握手的連線 | 全站 1,024；同一個區塊 128 | 不拒絕新的：區塊滿了擠掉這個區塊最舊的那條，全站滿了擠掉未完成握手最多的區塊裡最舊的那條，直接斷線 |
| 訪客登入 | 每個來源每分鐘 10 次；限流表最多記 10,000 個來源 | 429、`ERROR_CODE_RATE_LIMITED` |

每來源上限（#114 P-01，`platform/sourcelimit`）：來源是 IPv4 的單一位址、IPv6 的一個 /64，區塊是 IPv4 /24、IPv6 /48；位址照驗收 E4 取（連線的對端，對端是受信任的代理時才改用它覆寫的 `X-Real-IP`）。表上的連線數值是啟動設定 `MR_CONN_PER_SOURCE`、`MR_CONN_MAX_SOURCES`、`MR_CONN_BLOCK_SOURCES`、`MR_CONN_PENDING`、`MR_CONN_BLOCK_PENDING` 的預設，正式環境不給、用預設；L3 與演練的用戶端都從同一個位址連，由啟動設定調高。都要是正整數，區塊的不得大於全站的，否則啟動失敗；登入次數是 `MR_GUEST_PER_MIN`。理由與已知限制見 [platform/sourcelimit/README.md](../../../../platform/sourcelimit/README.md)「建議值」「已知限制」。

每個來源的同時連線在 2026-12-15 由 4 調成 16（擁有者拍板：同一間辦公室或同一個 Wi-Fi 的第 5 人原本連不上，演練時一台機器也只能開 4 個 bot）；來源數同步調成原本的 1/4（全站 512 → 128、同一區塊 64 → 16），連線總數的上界 1,024 + 128 × 16 = 3,072 條不變。連線上限只間接限制座位（#222），座位另由同一區塊的座位上限管（[table.md](table.md) §1）：同一個區塊在一張真人桌最多 16 席，坐滿 100 席要 7 個區塊。

## 6. 錯誤碼與關線碼

### 6.1 錯誤碼（`ErrorCode`）

| 錯誤碼 | HTTPS | WSS | 意思 |
|---|---|---|---|
| `ERROR_CODE_UNAUTHENTICATED` | — | 4001 | 憑證驗不過（過期、簽章不對、伺服器換了密鑰），或不屬於這張桌（§3 第 3 步） |
| `ERROR_CODE_INVALID_ARGUMENT` | 400 | 4003 | 請求或訊息不合法 |
| `ERROR_CODE_UNSUPPORTED_VERSION` | — | 4004 | `protocol_version` 不是 1 |
| `ERROR_CODE_TABLE_FULL` | — | 4005 | 坐不下 |
| `ERROR_CODE_RATE_LIMITED` | 429 | 4006 | 送太快 |
| `ERROR_CODE_SERVER_BUSY` | — | — | 保留，第一版不送 |
| `ERROR_CODE_SLOW_CONSUMER` | — | 4008 | 送出佇列滿了 |
| `ERROR_CODE_REPLACED` | — | 4009 | 同一位玩家有新連線 |
| `ERROR_CODE_SHUTTING_DOWN` | — | 1001 | 伺服器排空關機 |
| `ERROR_CODE_NOT_FOUND` | 404 | — | 路徑不存在 |
| `ERROR_CODE_INTERNAL` | 500 | 1011 | 伺服器內部錯誤 |

### 6.2 關線碼

每一種關線原因在伺服器是一張表（`games/baccarat/internal/table` 的 `closes`），呼叫端只說原因；用戶端收到關線碼後要做什麼也是一張表（`games/baccarat/web/src/net/session.ts` 的 `CLOSE_ACTION`）。兩張表都和下表逐列比對。

「用戶端」欄的動作：`retry` 是保留憑證、照退避重連；`full` 同 `retry`，另外顯示「牌桌滿了，等有空位」；`renew` 是清掉憑證、換一個新的訪客，馬上重試一次，再被拒就照退避；`outdated` 是不重連、提示重新整理頁面；`replaced` 是不重連、等玩家按「在這裡繼續」。表外的關線碼（包括瀏覽器自己產生的 1006）一律 `retry`。

| 關線碼 | 錯誤碼 | 先送完佇列 | 什麼時候 | 用戶端 |
|---|---|---|---|---|
| 1000 | — | 否 | 用戶端已經離開（讀取結束），伺服器收尾 | `retry` |
| 1001 | — | 否 | 閒置：伺服器 15 秒沒收到任何訊息 | `retry` |
| 1001 | `ERROR_CODE_SHUTTING_DOWN` | 是 | 排空關機（§3 第 8 步），或牌桌已經停止之後才進桌 | `retry` |
| 1011 | `ERROR_CODE_INTERNAL` | 否 | 牌桌 panic 而停止（程序跟著結束、由平台重啟），或進桌時發生意外的錯誤 | `retry` |
| 4001 | `ERROR_CODE_UNAUTHENTICATED` | 否 | `Hello` 的憑證驗不過，或不屬於這張桌 | `renew` |
| 4002 | — | 否 | 握手逾時：連上之後 3 秒內沒收到 `Hello`。憑證沒有問題，弱網或剛連上就切到背景都會發生 | `retry` |
| 4003 | `ERROR_CODE_INVALID_ARGUMENT` | 否 | 第一則不是 `Hello`、解不開、text frame、未知的種類、重複的 `Hello`、`bet_id` 長度不對 | `retry` |
| 4004 | `ERROR_CODE_UNSUPPORTED_VERSION` | 否 | `protocol_version` 不符 | `outdated` |
| 4005 | `ERROR_CODE_TABLE_FULL` | 否 | 牌桌坐滿、同一區塊在這桌的座位已達 `SEATS_PER_BLOCK`，或帳本沒有可以移除的玩家 | `full` |
| 4006 | `ERROR_CODE_RATE_LIMITED` | 否 | 上行訊息超過速率 | `retry` |
| 4008 | `ERROR_CODE_SLOW_CONSUMER` | 否 | 送出佇列滿了 | `retry` |
| 4009 | `ERROR_CODE_REPLACED` | 否 | 同一位玩家的新連線入座 | `replaced` |

**為什麼握手逾時不用 4001**：用戶端把 4001 讀成「憑證壞了」，會清掉憑證換一個新的訪客；握手逾時的憑證沒有問題，換人等於讓玩家變成另一個人、積分重設、押了的那局看不到結果（#79，lessons L-802）。一個關線碼只對應一種用戶端動作，新的關線原因先問「用戶端該做什麼」，再挑關線碼。

## 7. 多語言相容性

- Go（伺服器、bot）、TypeScript（前端，`@bufbuild/protobuf`）共用同一份 proto；產生碼由 `make proto` 產生，不得手改。
- 前端解碼不認得的 `oneof` 成員（新版伺服器才有的訊息）時忽略這則訊息，不當機；`BetPending` 也忽略，畫面本來就顯示送出中。
- `uint64` 的積分在前端轉成 `number`：餘額上限遠小於 2^53，轉換不失真。

## 8. GM 監聽

GM 後台調整玩家積分、查餘額用（ADR-0006 決策 2、5、6、7、8）。走 `platform/svclink` 的雙向憑證監聽，和統計監聽同一份憑據（`/run/secrets/svc`）、同一個身分 `baccarat.<MR_PROJECT>.internal`，但各開一個監聽、各自的連線計數，灌一個擠不到另一個。公開埠與管理埠沒有這兩個路徑（404）。

- **開不開**：有 `MR_GM_PORT`、而且 `MR_STAGE=next`（預備站）才開。`MR_STAGE=prod`（正式環境）或沒設，給了也不開，其他 GM 設定都不看，啟動時記一筆警告寫明原因（決策 5：三道各自擋的其中一道，正式範本本來就沒有這些變數）。沒設當正式，和 GM 服務的預設一致：漏設環境時是關，不是開。`MR_STAGE` 只認 `next`、`prod` 或不設，其他值伺服器不啟動。開的時候要配 `MR_EDGE_NET`、`MR_PROJECT`、`MR_SLOT`（和統計監聽同一組），埠不得和公開埠、管理埠、統計埠相同。
- **誰能呼叫**：握手時只收 `gm.<MR_PROJECT>.internal` 的用戶端憑證（svclink 的控制範圍），綁在自己在 edge 網段的位址、只收那個網段的來源。沒有權杖。
- **憑據過期**：憑據 90 天到期（ADR-0006 決策 10）。伺服器啟動時憑據已經過期，就照常收玩家，統計與 GM 的監聽都不開，記一筆 Error 寫明幾時到期；營運後台與 GM 看到的是連不上，換好憑據重新部署才恢復。只放寬過期這一種，而且要其他條件都對：讀不到、壞掉、身分不對、還沒生效、設定缺漏照舊不啟動，就算同時也過期；那些在部署當下就要發現。執行中才到期的不關監聽，新的連線在握手時失敗，牌桌不受影響。
- **寫入的前置條件**由 svclink 在處理程式之前做：調整要帶 `Idempotency-Key` 標頭與預期的位子、開機編號，沒帶回 428，位子或開機編號不同回 412。GM 先問 `GET /svclink/v1/target`（svclink 內建）再送；伺服器重開之後開機編號不同，舊的調整不會被補送到新的行程。
- **上限**（決策 6）：單筆的絕對值 `MR_GM_CAP_PER_ADJUST`（預設 100,000）、過去一小時生效的絕對值合計 `MR_GM_CAP_PER_HOUR`（預設 1,000,000）。寫死的天花板是單筆 1,000,000、每小時 10,000,000；設定超過天花板、不是正整數或單筆大於每小時，伺服器不啟動。每個行程各算一份，在記憶體裡。GM 那一側的單筆上限設成不超過這裡的單筆上限：正常的核准撞不到，撞到代表有人繞過 GM。另外過去一小時內記下的新冪等鍵最多 1,000 把（生效的與被拒的都算，重送已有的鍵不算；寫死、不給設定）：帳本記得的 GM 鍵有上界（一萬把）而且不釋放：GM 的意圖紀錄在結果不明時會延後重送、可能隔很久，結果一旦忘掉，晚到的重送會被重新判斷，原本被拒的可能變成生效。這個上限讓一直送的一方也要十小時以上才灌得滿。到了上限回 503 不明、不留紀錄，同一個鍵稍後再送照常判斷；次數在指標 `baccarat_ledger_busy_adjust_keys_total`。
- **收到停機訊號最先關**：GM 監聽先關，之後才排空牌局（[table.md](table.md) §10）。帳本在記憶體，排空期間收的調整會隨程序消失；先關，GM 收到的是連不上，不會以為記上了。
- **編碼**：JSON（`application/json`），本文上限 4 KiB。冪等鍵在標頭（GM 的指令或申請編號，不帶 `gm/` 前綴，交易鍵由伺服器組成 `gm/<key>`），本文只有 `player`、`amount`、`note` 三個欄位：多一個欄位（包括 `key`）、少一個、欄位名大小寫不同或重複、多餘的資料、金額不是整數、本文太大，都是內容不合規定（重複的欄位不取最後一個，以免伺服器收到的金額和送出端看到的不同）。回應只有下表的代碼與數字，不帶玩家識別碼、附註或內部錯誤字串。

| 方法與路徑 | 請求 | 回應 |
|---|---|---|
| `POST /gm/v1/adjust`（寫入） | 標頭 `Idempotency-Key`；本文 `{"player","amount","note"}`，`amount` 正數補發、負數扣回 | 200 `{"result":"applied","balance":<調整後的餘額>}`；確定的拒絕 409 `{"result":"key_conflict"｜"no_account"｜"cap"｜"insufficient"｜"limit"}`；內容不合規定 400 `{"result":"invalid"}`；帳本已滿、一小時內的新鍵到了上限或其他錯誤 503 `{"result":"unavailable"}`（結果不明，用同一個冪等鍵重送到同一個位子） |
| `GET /gm/v1/balance?player=<p>`（讀取） | — | 200 `{"balance":<餘額>}`（沒有帳戶的玩家是 0）；玩家不合格式或沒給 400 `{"result":"invalid"}`；帳本出錯 503 `{"result":"unavailable"}` |

判斷順序：內容不合規定、同鍵重送或衝突、沒有帳戶、超過 GM 上限、餘額不足、超過餘額上限。語意見 [game-rules.md](game-rules.md) §6「GM 調整」。玩家看到新餘額的時機：重新整理或重連時的快照、下一筆被接受的注、有押注那局的個人結算（第一版不推送）。請求與回應的樣例在 `platform/gm/testdata/gamelink_examples.json`：伺服器的測試照順序把每一筆送進真的處理程式，GM 那一側的轉接器測試拿同一份當假遊戲，改格式時兩邊都會紅；放在平台那側，是因為遊戲可以依賴平台、平台不得依賴遊戲（憲法第 13 條）。

**已知限制**：帳本在記憶體（[game-rules.md](game-rules.md) §6「記憶體替身」），兩個位子各一本帳。查餘額是讀取，svclink 依序試兩個位子，查到的是先回應的那個位子的餘額；換版時還連在舊位子的玩家在新位子上沒有帳戶，調整回 409 `no_account`，等玩家連到新位子之後再試。
