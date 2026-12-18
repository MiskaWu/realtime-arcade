# platform/svclink　平台服務呼叫遊戲的內部連線

營運後台、GM 呼叫遊戲的內部監聽，與它們用的呼叫端。設計在 [ADR-0006](../../docs/adr/0006-platform-to-game-link.md)：網路位置不當防線，認人靠專案自己的 CA 簽的雙向憑證；每個監聽只收一類呼叫端、綁一個資料範圍。驗收條件：[p-svclink](../../docs/acceptance/p-svclink.md)。

只用標準函式庫與 [sourcelimit](../sourcelimit/README.md)。各遊戲不自己組 TLS 設定，也不自己開內部監聽。

## 保證

1. **身分在握手時驗**（決策 2）：TLS 1.3；只信憑據包裡那一把 CA；取已驗證鏈的葉憑證，恰好一個 DNS SAN 且完全等於預期的身分，不看 CN；EKU 恰好是那個角色（伺服器 serverAuth、用戶端 clientAuth），沒有 EKU 或帶「任何用途」都不收。沒有用戶端憑證、別的 CA、同一個 CA 的別的身分、用途互換、過期、拿 CA 當葉憑證，都在握手就失敗，處理程式不會被呼叫。呼叫端一樣核對伺服器的身分（身分固定，跟名稱解析到哪個位址無關）。
2. **憑據包在載入時整份檢查**：一段 PEM，含一把 ECDSA P-256 私鑰（PKCS#8）、自己的葉憑證、簽它的 CA（`pathlen:0`），恰好這三塊、都不帶 PEM 標頭；私鑰與葉憑證對得上；葉憑證與 CA 都在有效期內。多一塊、少一塊、不認得的區塊、壞掉的區塊、區塊之前之間之後的雜訊、任何一條不合，都回 `ErrConfig`，錯誤訊息不含私鑰。有效期最後才看：其他檢查都過、只是葉憑證或 CA 過了有效期，錯誤另外也是 `ErrExpired`，呼叫端可以拿它分辨「原本是好的、放到過期」，照常啟動、只是不開內部監聽；還沒生效、或過期又有別處不對，只有 `ErrConfig`。
3. **每個監聽只收一類呼叫端、只開宣告過的路由**：監聽一定帶資料範圍（`Scope`，型別強制）；零值最窄，所有路由 404。範圍和呼叫端是同一張表：`backoffice` 範圍只收 `backoffice.<專案>.internal`、`internal` 只收 `internal.<專案>.internal`、控制範圍只收 `gm.<專案>.internal`，專案和自己的相同，寫錯一邊 `NewServer` 就失敗。不看範圍的處理程式（`Plain`）只能掛在控制範圍；控制範圍的讀取路由只收 `GET`、`HEAD` 開頭的樣式（寫入一定走 `Write`，才不會繞過前置條件）。`/svclink/` 開頭的路徑保留給模組（`GET /svclink/v1/target`）。路由樣式不合法或衝突回 `ErrConfig`，不當機。
4. **只收 edge 網段**（決策 8、9）：綁在容器自己在 edge 網段裡的 IPv4 位址（`EdgeAddr` 從網路介面找，恰好一個才算），不綁未指定位址（含 IPv4 映射的寫法）。來源不在網段裡的連線一進來就關。網段要是 /24 或更窄，而且是本機或私有網段（127/8、RFC 1918）；開埠之後再驗實際綁到的位址在網段裡，不是就關掉監聽、`Start` 回 `ErrConfig`（L-103：各遊戲原本自己守「內部監聽只綁本機或私有網段」，改走本模組後由這裡統一）。
5. **每來源上限**：同一個來源同時至多 `PerSource` 條（1 到 16）；未完成握手的上限照「網段位址數 × `PerSource`」算，同網段的鄰居灌再多未完成的握手，也擠不掉合法呼叫端。握手逾時預設 5 秒；HTTP 讀標頭 5 秒、讀 10 秒、寫 30 秒、閒置 60 秒、標頭 8 KiB。
6. **寫入的前置條件**（決策 7）：寫入路由的每個請求都要帶 `Idempotency-Key`（1 到 128 個可見 ASCII）與預期的位子、開機編號；缺了回 428、對不上回 412，都帶 `Svclink-Error` 標頭，都在呼叫處理程式之前。開機編號是每個 `Server` 一個 128 位元隨機值，重開後舊的一定對不上。
7. **呼叫端不猜**（決策 7）：錯誤分成兩類。`ErrNotDelivered`：解析不到、連不上、握手失敗，請求一定沒送出去。`ErrMaybeDelivered`：握手之後才失敗（含逾時、讀回應失敗、回應超過上限），請求可能已經處理。讀取依序試每個位址，每個位址的撥號與握手各分到逾時的「1／位址數」，卡住不回應的位址不會吃掉整趟；寫入只打 `Client.Target` 取得的那個位址，不換位址，對方開機編號變了回 `ErrTargetChanged`。每個回應（讀取、錯誤與 404 也算）帶 `Svclink-Slot`、`Svclink-Boot`，讀取端靠它分出回應來自哪一次啟動（SPEC §4 記憶體儲存的遊戲，裁決 D-2026-12-11-D-02）；只用來分辨，不拿來授權。不跟轉址、不吃代理環境變數、每個請求一條新連線、回應本文有上限（預設 8 MiB）。
8. **關機**：`Shutdown` 先關監聽（不再收新連線），再等進行中的請求做完或期限到。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `LoadBundle(pem, self, role, now) (*Bundle, error)`、`(*Bundle).Expiry()` | 載入並檢查憑據包（保證 2；只是過期時另外也是 `ErrExpired`）；這份憑據幾時不能用（葉憑證與 CA 較早的那個到期時刻） |
| `NewServer(ServerConfig, ...Route) (*Server, error)` | 檢查設定、組好監聽，還沒收連線。設定不合規則回 `ErrConfig` |
| `(*Server).Start()`、`Shutdown(ctx)`、`Target()`、`Stats()` | 開始收連線（就緒之後才呼叫）、關機、這個監聽的位子與開機編號、累計拒絕次數（不在網段、超過上限、握手失敗） |
| `Read(pattern, Handler)`、`Write(pattern, Handler)` | 讀取與寫入路由；寫入的樣式要以 POST、PUT、PATCH 或 DELETE 開頭 |
| `Handler`、`HandlerFunc`、`Plain(http.Handler)` | 處理程式拿到請求與監聽的範圍；`Plain` 只給控制範圍 |
| `ScopeBackoffice()`、`ScopeInternal()`、`ScopeControl()` | 三種範圍。範圍的語意由處理程式解讀（統計端點由 [opsmetrics](../opsmetrics/README.md) 強制） |
| `Peer(r) Identity` | 這個請求的呼叫端身分（握手時已驗過） |
| `NewClient(ClientConfig) (*Client, error)` | 呼叫端：自己的用戶端憑據、要找的那一款的固定身分、位子別名與埠 |
| `(*Client).Do(ctx, Request)`、`Target(ctx)`、`Write(ctx, Target, Request)`、`Expiry()` | 讀取（依序試每個位址）、取得目前的位子與開機編號、寫入（只打那個位址）、自己與上一次連到的伺服器的憑證到期時刻 |
| `ParseIdentity(s)`、`EdgeAddr(edge)` | 身分寫法 `<名稱>.<專案>.internal`；從網路介面找 edge 網段裡自己的位址 |

`Server` 對外四個方法、`Client` 四個、`Bundle` 一個、`Handler` 一個（ADR-0003「模組的規矩」第 2 條）。測試用的 CA 與憑據在 [svclinktest](svclinktest/svclinktest.go)。

## 憑證

`scripts/svc-certs.sh <專案> <名稱>...` 由擁有者在自己的電腦上跑：每次產一把新的 CA（P-256、`pathlen:0`、90 天），簽每個名稱的葉憑證（恰好一個 DNS SAN `<名稱>.<專案>.internal`、EKU 依角色），寫進 Parameter Store 的 `/<專案>/svc_<名稱>`（名稱的連字號換成底線，例如 `svc_memory_rush`：平台同步秘密只收英數與底線；SecureString，經檔案、不放指令參數），產完刪掉 CA 私鑰。`internal` 身分只在帶 `--with-internal` 時產生。`--out <目錄>` 是乾跑。

換 CA 與撤銷是同一件事：整組重跑、同一次部署全部換。新舊兩組在部署的那幾分鐘互相連不上（雙向憑證的每一條連線兩邊都要驗對方，舊的一側不信新 CA）。每份憑據包只有一把 CA、信任是對稱的，所以跨 CA 的連線一律在呼叫端驗伺服器憑證時就失敗、歸 `ErrNotDelivered`：讀取換到同一把 CA 的位子，寫入確定沒送出去、可以安全重來（[D-2026-12-10-P-01](../../docs/decisions/2026-12-10-P-01.md)，`TestRotationMatrix`）。

## 使用者

- 三款遊戲的統計監聽：`opsmetrics.NewShell(...).Routes(營運金鑰)` 掛在 `ScopeBackoffice()`，只收 `backoffice.<專案>.internal`（各遊戲線接上）。
- 百家樂、老虎機的 GM 監聽：控制範圍，只收 `gm.<專案>.internal`，只在預備環境（決策 6）。
- 搶記憶體的 GM 監聽（唯讀）：局紀錄查詢，只收 `gm.<專案>.internal`，只在預備環境（ADR-0005 決策 11；接上的那一張在搶記憶體線）。GM 這側的轉接器是 `platform/gm/gamelink`。
- 營運後台與 GM 的呼叫端。

## 不做什麼

- 不撤銷單張憑證、不查 CRL 或 OCSP：撤銷就是整組重發加重新部署（決策 10）。
- 不做冪等：`Idempotency-Key` 的語意（同一把鑰匙只做一次）由遊戲的寫入處理程式負責，模組只保證它在、格式對。
- 不決定範圍的語意：統計端點的資料範圍在 opsmetrics，GM 的上限在遊戲（決策 6）。
- 不管名稱解析與服務探索：位子別名由部署給，身分固定寫在設定裡。
- 不做無縫換 CA：換 CA 與撤銷一樣是整組重發、同一次部署全部換（D-2026-12-10-P-01）。
- 不做 IPv6：edge 網段是 IPv4。
- 不收共用位址空間（CGNAT，100.64.0.0/10）當 edge 網段：那是電信業者做 NAT 用的位址，不是部署平台自己的私有網段，刻意不收；edge 網段只收本機（127/8）與 RFC 1918（保證 4）。
