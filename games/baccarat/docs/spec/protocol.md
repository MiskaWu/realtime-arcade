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
2. **升級**：連 `ws_url`（對服務根解析的相對參照，伺服器給 `v1/ws`；以 `/` 開頭會讓掛在前綴底下的用戶端連到網站根目錄）。伺服器檢查 `Origin`：沒設定白名單時只允許同源。
3. **握手**：升級成功後 **3 秒內**必須送出第一則訊息，而且必須是 `Hello`。逾時以 4002 關線（不是 4001：憑證沒有問題，用戶端要保留憑證重連）；第一則不是 `Hello` 或解不開以 4003 關線；版本不符 4004；憑證驗不過 4001。憑證只經由 `Hello` 傳送，不放在網址（會進存取日誌）。
4. **進桌**：`Hello` 通過後伺服器讓玩家入座（帳本也記為在座，table §5「全桌額度」與 game-rules §6），送出第一則 `TableSnapshot`。重連也一樣：快照是重連後唯一的對時依據（table §9）。坐不下以 4005 關線。
5. **同一位玩家的新連線**：新連線通過 `Hello` 並入座後，舊連線以 4009 關線（舊分頁顯示「在別的分頁開著」，等玩家按「在這裡繼續」，不自動重連，否則兩個分頁會互踢）。
6. **進行中**：用戶端送 `PlaceBet`、`Ping`；伺服器送廣播與給本人的回覆（§5）。
7. **閒置**：伺服器 15 秒沒收到用戶端任何訊息就以 1001 關線（不附 `Error`）。用戶端開頭連續送 5 次 `Ping`、間隔 150 ms（取時鐘樣本），之後每 2 秒一次；自己 15 秒沒收到任何訊息就斷線重連。
8. **排空關機**（table §10）：先關 GM 埠（§8），再排空：本局打完、停桌後，每條連線先**依序送完已排入的訊息**（最後一局的結果、個人結果、停桌通知），再送 `Error{SHUTTING_DOWN}` 並以 1001 關線；整段共用一次 2 秒的寫出期限。程序要等每條連線都送完並關線（或關機總期限到了）才結束，否則還在送的結果會跟著程序消失。其他原因的關線直接丟掉還沒送出的訊息（§6.2「先送完佇列」欄）。
9. **重連**：用戶端照退避（0.5、1、2、4、8 秒，之後每次 8 秒）重連，收到快照就從頭算。重連不補送沒收到回覆的注（table §9）。

## 4. HTTPS API

| 方法與路徑 | 請求 → 回應 | 說明 |
|---|---|---|
| `POST /v1/auth/guest` | `GuestLoginRequest` → `GuestLoginResponse` | 顯示名稱 1..16 個字元，去掉控制字元與前後空白；空的由伺服器產生 `Guest-NNNN`。本文上限 4 KiB、5 秒內要讀完。同一個來源位址每分鐘最多 10 次（`MR_GUEST_PER_MIN`），超過回 429 與 `Retry-After: 60` |
| `GET /v1/ws` | WebSocket 升級 | 見 §3 |
| `GET /healthz` | 純文字 `ok` | 程序活著 |
| `GET /readyz` | 純文字 | 可以接新玩家時 200；排空中或牌桌停了 503（新玩家不再分到這個程序） |
| 其他 `/v1/…` | `Error{NOT_FOUND}` | 404 |
| `/internal/…`、`/debug/…`、`/metrics` | 純文字 | 404：GM 端點只在 GM 埠，`/debug/…` 與 `/metrics` 只在管理埠（§8） |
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

| 項目 | 上限 | 超過時 |
|---|---|---|
| 單則訊息大小 | 1,024 位元組 | 伺服器關線（websocket 套件以 1009 結束讀取） |
| 握手 | 3 秒內送 `Hello` | 4002 |
| 每位玩家的上行訊息速率 | 每秒補 10 則、最多存 20 則；額度以玩家計、放在牌桌層，重連不重新給滿（table §8） | 4006 |
| 每條連線的送出佇列 | 64 則 | 4008，該玩家的注照常結算，重連後從快照取回 |
| 單則送出的寫出期限 | 2 秒 | 直接斷線（不附 `Error`） |
| 閒置 | 伺服器 15 秒沒收到任何訊息 | 1001（不附 `Error`） |
| 座位 | 每桌 100 位 | 4005 |
| `bet_id` | 16 位元組；每位玩家每局 64 個、每桌每局 6,400 個（table §5 檢查 3） | 長度不對 4003；個數超過回 `TOO_MANY_BETS` 或 `BUSY` |

## 6. 錯誤碼與關線碼

### 6.1 錯誤碼（`ErrorCode`）

| 錯誤碼 | HTTPS | WSS | 意思 |
|---|---|---|---|
| `ERROR_CODE_UNAUTHENTICATED` | — | 4001 | 憑證驗不過（過期、簽章不對、伺服器換了密鑰） |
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
| 4001 | `ERROR_CODE_UNAUTHENTICATED` | 否 | `Hello` 的憑證驗不過 | `renew` |
| 4002 | — | 否 | 握手逾時：連上之後 3 秒內沒收到 `Hello`。憑證沒有問題，弱網或剛連上就切到背景都會發生 | `retry` |
| 4003 | `ERROR_CODE_INVALID_ARGUMENT` | 否 | 第一則不是 `Hello`、解不開、text frame、未知的種類、重複的 `Hello`、`bet_id` 長度不對 | `retry` |
| 4004 | `ERROR_CODE_UNSUPPORTED_VERSION` | 否 | `protocol_version` 不符 | `outdated` |
| 4005 | `ERROR_CODE_TABLE_FULL` | 否 | 牌桌坐滿，或帳本沒有可以移除的玩家 | `full` |
| 4006 | `ERROR_CODE_RATE_LIMITED` | 否 | 上行訊息超過速率 | `retry` |
| 4008 | `ERROR_CODE_SLOW_CONSUMER` | 否 | 送出佇列滿了 | `retry` |
| 4009 | `ERROR_CODE_REPLACED` | 否 | 同一位玩家的新連線入座 | `replaced` |

**為什麼握手逾時不用 4001**：用戶端把 4001 讀成「憑證壞了」，會清掉憑證換一個新的訪客；握手逾時的憑證沒有問題，換人等於讓玩家變成另一個人、積分重設、押了的那局看不到結果（#79，lessons L-802）。一個關線碼只對應一種用戶端動作，新的關線原因先問「用戶端該做什麼」，再挑關線碼。

## 7. 多語言相容性

- Go（伺服器、bot）、TypeScript（前端，`@bufbuild/protobuf`）共用同一份 proto；產生碼由 `make proto` 產生，不得手改。
- 前端解碼不認得的 `oneof` 成員（新版伺服器才有的訊息）時忽略這則訊息，不當機；`BetPending` 也忽略，畫面本來就顯示送出中。
- `uint64` 的積分在前端轉成 `number`，超過 2^53−1 當成協定錯誤。餘額到不了那裡：唯一能把餘額加大很多的是 GM 調整，調整後的餘額上限是 10^12，之後靠贏的要好幾十萬年才到得了 2^53（[game-rules.md](game-rules.md) §6「GM 調整」）。

## 8. GM 埠

GM 後台調整玩家積分、查餘額用。掛在自己的 **GM 埠**：位址取本機網卡上落在 `MR_GM_PEER_NET` 的那一個，埠號是 `MR_GM_PORT`（見下）。GM 埠上只有下表兩個端點，打 `/metrics`、`/debug/…` 或其他路徑都是 404；反過來，公開埠與管理埠（`MR_ADMIN_ADDR`，只有 `/metrics` 與 `/debug/pprof`，照舊只綁本機）打這兩個路徑也是 404，公開埠的 `/internal/…` 不落到前端靜態檔（§4）。

- **`MR_GM_PORT`、`MR_GM_TOKEN`、`MR_GM_PEER_NET` 三個都有才開 GM 埠**：缺一個就不開，也不報錯。正式環境三個都不給，所以根本沒有這兩個端點。`MR_GM_TOKEN` 給了但少於 32 位元組，伺服器啟動失敗（權杖太弱是設定寫錯）。
- **位址只從本機網卡取，不查名稱**：`MR_GM_PEER_NET` 是 GM 與百家樂共用的那條私有網路的固定網段（例如 `10.89.7.0/24`，部署包給兩邊同一個值）。啟動時列出本機網卡上的位址，綁落在這個網段內的那一個，埠是 `MR_GM_PORT`（只給埠號，1–65535）。理由：容器同時在 edge 與這條私有網路上，查名稱會把兩條網路的結果合在一起，edge 上任何容器註冊同名的網路別名，就可能讓 GM 埠綁錯位址、起不來；本機網卡上的位址別人改不了。下列情況都不開 GM 埠、寫一筆警告日誌、伺服器照常啟動：`MR_GM_PEER_NET` 不是 CIDR 或不是整段落在私有網段；`MR_GM_PORT` 不是 1–65535 的整數；取不到本機網卡的位址；網段內一個位址都沒有；網段內不只一個（不猜）；綁不上。只給了三個中的一部分時也寫警告，三個都沒給不寫。
- **殘餘風險**：GM 那一側怎麼找到這個位址、同一台主機上其他專案的容器能不能連到 GM 私有網路，由部署包與平台決定，不在本遊戲的範圍；協調線列在已知限制。
- **收到停機訊號最先關**：GM 埠先關（不再接新連線，閒置連線立刻關，處理中的請求最多等 2 秒），之後才開始排空牌局（§3 第 8 步、[table.md](table.md) §10）。換版時新舊兩個位子對 GM 那一側是同一個服務：舊位子關了 GM 埠，GM 的請求才會改打新位子；不先關，排空那段期間（最長約半分鐘）的調整會進舊位子的帳，然後隨程序消失。
- **驗證**：`Authorization: Bearer <MR_GM_TOKEN>`。兩邊先各做一次 HMAC 再以固定時間比較；缺少與不符回同一個 401。驗證在讀本文之前。
- **編碼**：JSON（`application/json`），本文上限 4 KiB（超過回 413），未知欄位、欄位名大小寫不同或重複、多餘的資料、金額不是整數都算內容不合規定（重複的欄位不取最後一個，以免伺服器收到的金額和送出端看到的不同）。回應只有下表的代碼與數字，不帶玩家識別碼、附註或內部錯誤字串。

| 方法與路徑 | 請求 | 回應 |
|---|---|---|
| `POST /internal/gm/v1/adjust` | `{"key","player","amount","note"}`：`key` 是 GM 的指令或申請編號（不含 `gm/` 前綴，交易鍵由伺服器組成 `gm/<key>`）；`amount` 正數補發、負數扣回 | 200 `{"result":"applied","balance":<調整後的餘額>}`；確定的拒絕 409 `{"result":"insufficient"｜"key_conflict"｜"no_account"｜"limit"}`；內容不合規定 400 `{"result":"invalid"}`；帳本已滿或其他錯誤 503 `{"result":"unavailable"}`（結果不明，用同一個 `key` 重送） |
| `GET /internal/gm/v1/balance?player=<p>` | — | 200 `{"balance":<餘額>}`（沒有帳戶的玩家是 0）；玩家不合格式 400 `{"result":"invalid"}` |

兩個端點共用：權杖缺或錯 401 `{"result":"unauthorized"}`；本文過大 413 `{"result":"too_large"}`。語意見 [game-rules.md](game-rules.md) §6「GM 調整」。玩家看到新餘額的時機：重新整理或重連時的快照、下一筆被接受的注、有押注那局的個人結算（第一版不推送）。請求與回應的樣例在 `platform/gm/testdata/baccarat_adjust_examples.json`，伺服器的測試與 GM 那一側的轉接器測試讀同一份；放在平台那側，是因為遊戲可以依賴平台、平台不得依賴遊戲（憲法第 13 條）。

**已知限制（換版）**：帳本在記憶體（[game-rules.md](game-rules.md) §6「記憶體替身」），新位子的帳是空的。換版那幾秒到半分鐘內，還連在舊位子的玩家在新位子上沒有帳戶，GM 調整回 409 `no_account`（查餘額回 0），等玩家連到新位子之後再試。舊位子在關 GM 埠之前生效的調整，隨舊位子的帳一起消失。
