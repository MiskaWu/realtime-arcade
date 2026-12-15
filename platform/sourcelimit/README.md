# platform/sourcelimit　每來源上限

給三款 WebSocket 伺服器共用的每來源上限：同時連線數、未完成握手的連線總數、登入的速率。修 [#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（一個來源就能坐滿百家樂整桌）、P-02（IPv6 登入限流以單一位址為鍵）、P-03（以來源為鍵的表沒有上界）。驗收條件：[p-sourcelimit](../../docs/acceptance/p-sourcelimit.md)。

模組只提供機制，數值全部由遊戲傳入、不帶預設值；三款各自接上是各遊戲線的 PR（見「怎麼接」）。只用標準函式庫。

## 保證

1. **來源與區塊**：來源是 IPv4 的單一位址、IPv6 的 /64 前綴；IPv4 映射的 IPv6 位址（`::ffff:a.b.c.d`）與 NAT64 公定前綴裡的位址（`64:ff9b::a.b.c.d`）當成裡面的 IPv4；區域（`%eth0`）不算。不合法的位址全部歸成同一個來源（寧可一起擋）。區塊是來源所在的 IPv4 /24、IPv6 /48，也就是一個人或一個網路通常整段拿到的範圍。IPv4 相容（`::a.b.c.d`）、NAT64 的自訂前綴（`64:ff9b:1::/48`）與 Teredo 照一般 IPv6 處理。
2. **同時連線**：同一個來源的連線（含還沒完成握手的）不超過 `PerSource`。**來源數只算完成握手的連線**（握手要驗 token）：同一個區塊裡完成握手的來源數不超過 `BlockSources`，全站不超過 `MaxSources`。還沒完成握手的連線不占來源數，握手完成時才算；那時已滿就拒絕這一條（`Established` 回 `ErrBlockSources`／`ErrSources`，`Middleware` 關掉它），已完成握手的不受影響。已經滿了的話 `Acquire` 就先拒絕，不等握手。超過的被拒，回哨兵錯誤並計數，沒有任何效果。
3. **未完成握手**：同一個區塊合計不超過 `BlockPending`，全站不超過 `Pending`。滿了**不拒絕新的**，擠掉一條：區塊滿了擠這個區塊最舊的；全站滿了擠**未完成握手最多的區塊**裡最舊的（一樣多時擠較舊的）。被擠掉的 `Established` 回 `ErrEvicted`，`Middleware` 把它的連線關掉。所以一個區塊灌再多也只擠得掉自己區塊的；很多區塊一起灌，也要每個區塊都只剩一條，才擠得到只有一條的正常玩家。
4. **連線總數與表有上界**：連線總數不超過 `Pending + MaxSources × PerSource`：完成握手的最多 `MaxSources × PerSource` 條、未完成握手的最多 `Pending` 條，多出來的只會是被擠掉或被拒、還沒釋放的；到了上界拒絕新連線（`ErrConns`）。連線表與區塊表只放有連線的，釋放到零就刪，筆數不超過連線總數；限流表筆數不超過 `MaxKeys`。灌 10 萬個各在不同 /48 的來源、都不送 Hello、被擠掉的也不釋放：上界 2.5 萬條時連線表停在 2.5 萬個來源與區塊、堆積增加 8.5 MiB（含放行的票）；限流表 1 萬筆、2.1 MiB（`heap_test.go`，本機實測）。
5. **歸還只算一次**：`Established`、`Release` 可以重複呼叫、可以同時呼叫；`Established` 重複呼叫回同樣的結果，釋放之後回 `ErrReleased`；沒呼叫 `Established` 就 `Release` 也會歸還未完成握手的名額。
6. **登入限流**：表裝得下全部來源、時鐘不倒退時，結果和沒有上界的權杖桶逐次相同（遊戲原本的 `limiter` 同一套算法）；時鐘倒退時不補也不扣。`Refund` 退回剛扣的一個：先照時間補再加一，不超過 `Burst`；沒有紀錄的來源不建紀錄；不改計數。**不提供只看不扣的查詢**：只計失敗的用法（失敗到上限連成功的也擋）一律先 `Allow`、比對成功才 `Refund`。「先看、失敗才扣」在兩次取鎖之間有空檔，同時送來的請求都在扣之前通過檢查，三款遊戲各修過一次（L-504、L-809、L-908），平台這裡也犯過一次（L-104）。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `Key(addr) netip.Prefix` | 位址歸成來源（保證 1）。登入限流、百家樂的每桌座位上限都用這個鍵 |
| `NewConns(ConnConfig) (*Conns, error)` | 建立連線計數。五個上限都要是正數，區塊的不得大於全站的，否則 `ErrConfig` |
| `(*Conns).Acquire(addr) (*Ticket, error)` | 占一條連線與一個未完成握手的名額，這時還不算進來源數。拒絕時依序檢查並回 `ErrPerSource`、`ErrBlockSources`、`ErrSources`、`ErrConns`（`errors.Is`）；未完成握手滿了照樣放行，擠掉一條（保證 3） |
| `(*Conns).Middleware(source, next) http.Handler` | 掛在 `GET /v1/ws` 前面：升級之前就擋（`ErrPerSource`、`ErrBlockSources` 回 429，`ErrSources`、`ErrConns` 回 503，都不呼叫 `next`）；放行時票放進 context，`next` 回來時（含 panic）釋放；這條連線被擠掉、或握手完成時被拒時，關掉 WebSocket 函式庫接管走的連線 |
| `(*Conns).Stats() ConnStats` | 目前完成握手的來源數、有連線的區塊數、連線數、未完成握手數，與四種拒絕、兩種擠掉的累計次數 |
| `(*Ticket).Established() error`、`Release()`、`Source()` | 握手完成（回錯誤表示被擠掉、來源數已滿被拒或已釋放，要關線；`Middleware` 已經關了）、連線結束、這條連線的來源。nil 的票：`Established` 回 nil，其餘什麼都不做（`Source` 回零值） |
| `WithTicket(ctx, t)`、`FromContext(ctx)` | 票放進、取出 context；沒有票時 `FromContext` 回 nil |
| `NewRate(RateConfig) (*Rate, error)` | 建立登入限流：每個來源一個權杖桶，一開始 `Burst` 個、每 `Per` 補滿；表上限 `MaxKeys` |
| `(*Rate).Allow(addr, now) bool`、`Refund(addr, now)`、`Stats() RateStats` | 這一次放不放行（放行就扣）；退回剛扣的一個（只計失敗的用法：先 `Allow`、成功才 `Refund`）；目前筆數、累計擋下次數、表滿時擠掉還在用的來源的次數 |

`Conns` 對外三個方法、`Ticket` 三個、`Rate` 三個（ADR-0003「模組的規矩」第 2 條）。

## 建議值

數值寫進各遊戲的規格（防灌那一節）與設定，模組不帶預設值。下表是建議的正式值：

| 值 | 百家樂、老虎機 | 搶記憶體 | 理由 |
|---|---|---|---|
| `PerSource` | 16 | 16 | 擁有者 2026-12-15 從 4 調成 16：同一間辦公室或同一個 Wi-Fi（同一個公網 IPv4）的第 5 人原本連不上，面試時多人同時試玩會踩到；演練時一台機器也只能開 4 個 bot。正常玩家一款遊戲一條連線，重連時舊連線可能還沒關完。坐滿百家樂 100 席要 7 個來源（同一區塊最多 `BlockSources` 個來源，見下） |
| `MaxSources` | 128 | 512 | 記憶體的上界是連線總數 `Pending + MaxSources × PerSource`（保證 4）。`PerSource` 調成 16 時同步調低成原本的 1/4，最壞總數維持原本的值：百家樂、老虎機 1024 + 128 × 16 = 3072 條，容器 128 MB（`GOMEMLIMIT` 96 MiB）；搶記憶體 2048 + 512 × 16 = 10240 條，容器 256 MB。每條連線約占數十 KB、還沒完成握手的比較便宜（只在等 Hello）是**推論**，還沒有灌量測試量過；量過、確認容器裝得下之前不調高這兩個值的乘積（三款的 `TestConnLimitsKeepMemoryBound` 擋）。代價：全站同時在玩的不同來源，百家樂、老虎機最多 128 個，搶記憶體最多 512 個（500 房 × 4 席 = 2000 位各自一個來源的真人坐不滿，見「已知限制」） |
| `BlockSources` | 16 | 64 | `MaxSources` 的 1/8：要占滿全站的來源數，得有 8 個區塊（8 個 /48，或分散在 8 個以上 /24 的 IPv4），每個 /64 都完成握手（要 token）。一個區塊裡同時有 16 個（搶記憶體 64 個）不同的 /64 在玩，對這個作品集的流量夠用 |
| `Pending` | 1024 | 2048 | 全站滿了擠的是未完成握手最多的區塊，所以要擠到只有一條連線的正常玩家，灌的人得有約 `Pending` 個區塊、每個只掛一條（保證 3）；越大越難。同時也是連線總數上界的一份（見 `MaxSources`） |
| `BlockPending` | 128 | 256 | `Pending` 的 1/8：一個區塊灌再快也只擠得掉自己區塊的；同一個區塊裡同時握手的正常用戶超過這個數才會互相擠到 |
| 登入 `Burst`／`Per` | 沿用 `MR_GUEST_PER_MIN`（10）／1 分鐘 | 同左 | 不改行為，只換鍵與加上界 |
| 登入 `MaxKeys` | 10,000 | 10,000 | 沿用三款 `limiter` 現在開始清表的門檻；量過 1 萬筆約 2 MiB |

**測試與壓測要調高**：L3、L4、壓測、演練的所有用戶端都從同一個位址連（`127.0.0.1`、`::1`），是同一個來源、同一個區塊：四個四人房加上重連就超過 16 條，會撞到 429；同時握手的超過 `BlockPending` 會互相擠掉。照 `MR_GUEST_PER_MIN` 的做法做成環境變數，預設是正式值，測試的設定把 `PerSource` 與區塊的兩個值調高（區塊的不得大於全站的）。

## 怎麼接

三款的形狀一樣：登入 API 各有一份相同的 `clientIP`（只在對端是受信任的代理時讀 `X-Real-IP`，驗收 E4）與權杖桶 `limiter`；WebSocket 處理者掛在 API 的 `GET /v1/ws`，在同一個 goroutine 讀到連線結束，用 `coder/websocket` 的 `Accept` 接管連線。所以每款都是下面六步，差別只在檔案與行號（以 `main` 的 `326b56d` 為準）。

**接之前先確認部署的 `MR_TRUSTED_PROXIES` 有設、edge 有覆寫 `X-Real-IP`。** 沒設的話所有人都算成 edge 一個來源：登入限流只是一堆 429，連線上限卻會讓全站只剩 `PerSource` 條連線。建議 app 啟動時，`TrustedProxies` 是空的就把這件事印成警告，L3 用受信任代理加 `X-Real-IP` 打一次 P-01 的測試。

1. **數值與規格**：在規格的防灌那一節寫五個連線上限與登入的 `MaxKeys`（理由抄上表或自己量），設定加環境變數，`config_test` 補範圍檢查。規格的連線一節（protocol.md §5、§6 或對應章節）同時寫明：超量在升級之前回 429／503，瀏覽器只看到連線失敗；握手還沒完成就被擠掉的連線會直接斷線。前端兩種都照斷線處理，退避後重連。
2. **取來源**：`clientIP` 改回傳 `netip.Addr`（對端位址解不開回零值，`Key` 會把它們歸成同一個來源）。
3. **登入限流**：`newLimiter(...)` 換成 `sourcelimit.NewRate(...)`，`s.guests.allow(s.clientIP(r), now)` 換成 `s.guests.Allow(s.clientIP(r), now)`；刪掉 `http.go` 的 `limiter`、`bucket`、`prune`（同一個 PR 刪，不留兩份）。這一步修 P-02 與限流表那一半的 P-03。老虎機的演練登入只計失敗、用完之後連正確的憑證也擋：失敗次數也換成 `NewRate`，進來先 `Allow(ip, now)`（沒額度就 404）、比對成功才 `Refund(ip, now)`，`limiter` 的 `refund` 一起刪（#199 已經改成先扣後退，L-504）。
4. **掛載**：`mux.Handle("GET /v1/ws", s.cfg.WS)` 換成 `mux.Handle("GET /v1/ws", s.cfg.Conns.Middleware(s.clientIP, s.cfg.WS))`，`api.Config` 加 `Conns *sourcelimit.Conns`。處理者要把 `Middleware` 給的 `ResponseWriter` 原樣交給 `websocket.Accept`：被擠掉時是靠它關連線。
5. **握手完成**：WebSocket 處理者驗完 token 之後、加入房間或牌桌**之前**呼叫 `sourcelimit.FromContext(ctx).Established()`，回錯誤就照驗證失敗關線、結束處理者：這條連線在驗 token 的同時被擠掉了，或這時完成握手的來源數已滿（`Middleware` 已經把底層連線關了，照斷線收尾即可）。回傳值是 `error`，沒看回傳值的呼叫 lint（errcheck）會擋。三款的 `ctx` 都是 `context.WithoutCancel(r.Context())` 衍生的，票在裡面。沒經過 `Middleware` 的單元測試拿到 nil 的票，回 nil。
6. **指標與測試（必做）**：`Conns.Stats()`、`Rate.Stats()` 用 `prometheus.NewGaugeFunc`／`NewCounterFunc` 接到遊戲自己的註冊表（例如來源數、區塊數、連線數、未完成握手數、`rejected_total{reason="per_source|block_sources|sources|conns"}`、`evicted_total{scope="block|global"}`、登入表擠掉次數）。`rejected_total{reason="block_sources"}` 接進告警：同一個 /24 或 /48 的正常用戶共用 `BlockSources`（見已知限制），它變多表示有人灌、或某個區塊的人多到該調高。L3 加 P-01 的測試，**在連線還活著的時候量**：同一來源開到 `PerSource + 1`，多出的那條被拒、別的來源照常連上；未完成握手開到上限加一，最舊的那條被關掉，**而且在被關掉之前收不到任何下行**（沒有房間或牌桌的狀態）；握手完成後 `Stats().Pending` 回到 0、斷線後全部歸零。`Middleware` 假設處理者等連線結束才回來，這條測試同時驗證這件事：處理者提早回來的話，計數會在連線還活著時歸零。

| 步驟 | 搶記憶體 | 百家樂 | 老虎機 |
|---|---|---|---|
| 1 數值 | `internal/config/config.go`（`MR_GUEST_PER_MIN` 旁，第 68 行）；規格 `docs/spec/protocol.md` | `internal/config/config.go` 第 56 行旁；規格 `docs/spec/protocol.md` §5.3（P-05 的防灌門檻同一節） | `internal/config/config.go` 第 53 行旁；規格 `docs/spec/game-rules.md` §16 限制值 |
| 2 取來源 | `internal/api/http.go` 第 65 行 `clientIP`；`realip_test.go` 跟著改 | `internal/api/http.go` 第 65 行 | `internal/api/http.go` 第 65 行 |
| 3 登入限流 | `internal/api/api.go` 第 97 行建、第 125 行用；刪 `http.go` 第 14–57 行 | `internal/api/api.go` 第 61、81 行；刪 `http.go` 第 14–57 行 | `internal/api/api.go` 第 53、81 行；`internal/api/drill.go` 的失敗次數（見第 3 步）；刪 `http.go` 第 14–64 行 |
| 4 掛載 | `internal/api/api.go` 第 111 行；`internal/app/app.go` 第 127 行的 `api.Config` 傳 `Conns` | `internal/api/api.go` 第 71 行；`internal/app/app.go` 第 70 行 | `internal/api/api.go` 第 63 行；`internal/app/app.go` 第 79 行 |
| 5 握手完成 | `internal/room/conn.go` `ServeWS`：第 235 行 `h.signer.Verify` 通過之後 | `internal/table/conn.go` `ServeHTTP`：第 268 行 `Signer.Verify` 通過之後 | `internal/wsconn/wsconn.go` `hello`：第 195 行 `Verifier.Verify` 通過之後（`hello` 收到的 `ctx` 就有票） |
| 6 指標 | `internal/room/metrics.go` | `internal/table/metrics.go` | 老虎機目前沒有指標端點：先把計數印進日誌，或等改用 `platform/runtime` 的管理埠時接上 |

路徑都在 `games/<遊戲>/` 底下。

### 百家樂另外要做的（不在本模組）

「同一來源在同一桌最多幾席」是百家樂自己的規則，由百家樂線做：數值寫進百家樂的規格與 `rules`，入座時以 `sourcelimit.FromContext(ctx).Source()` 為鍵計數（和連線上限同一個鍵），超過就照「牌桌滿了」處理。測試照 P-01：同一來源坐到上限加一被拒，別的來源照常入座。

## 使用者

| 使用者 | 狀態 |
|---|---|
| 百家樂 | 已接（連線上限、訪客登入限流） |
| 搶記憶體、老虎機 | 照「怎麼接」各開一個 PR；老虎機的演練登入失敗次數用 `Allow` 先扣、成功才 `Refund` |
| 營運後台（`platform/backoffice`） | 公開頁的每來源限流用 `Rate`（`MaxKeys` 1 萬）；來源位址由後台自己的 `clientAddr` 決定，規則同遊戲的 `clientIP` |

## 不做什麼

- 不決定來源位址：誰是受信任的代理、讀哪個標頭，由遊戲的 `clientIP` 決定（E4）。
- 不做跨程序的計數：每個程序一份。同一款遊戲跑多份時，上限是每份各算（見已知限制）。
- 不管時鐘：`Rate.Allow` 的 `now` 由呼叫端給。
- 不管遊戲的規則：每桌座位、每局下注這類以來源或玩家為鍵的上限留在遊戲裡。
- 不決定 WebSocket 的關線碼：`Middleware` 在升級前用 HTTP 狀態碼拒絕，被擠掉或握手完成時被拒時直接關掉底層連線；要送遊戲自己的關線碼，遊戲直接用 `Acquire`、`WithTicket` 自己包，並自己關掉 `Established` 回錯誤的連線。
- 不擠已完成握手的連線：它們有 token，算正常玩家；完成握手的來源數滿了只拒絕新來源（`Acquire` 先拒，或握手完成時拒絕那一條）。

## 已知限制

- **手上有 8 個以上區塊、又拿得到 token 的人仍然擋得住新玩家**：用建議值，8 個 /48（或分散在 8 個以上 /24 的 128 個 IPv4 位址；搶記憶體 512 個）每個 /64 各掛一條**完成握手**的連線，就能占滿全站的來源數，之後新來源拿 503，直到他斷線。不送 Hello 的連線不占來源數，做不到這件事。每個 /64 要一張訪客票，登入限流以 /64 計、每分鐘 10 張，不是瓶頸；成本在 8 個不同的 /48（有些雲端業者每個網路配一段 /56 或 /48，開幾個帳號或區域就湊得到，**推論**）或 512 個公網 IPv4，而且連線要一直掛著。看到這種流量時先調低 `BlockSources`，再往外一層（edge 的速率限制）擋。
- **擠掉別人的握手要很多區塊**：要擠到一個區塊只有一條連線的正常玩家，灌的人得有約 `Pending` 個區塊（建議值 1024 個 /48 或 /24），每個只掛一條不送 Hello 的連線，還要比別人握手完成更快地重開（**推論**）。區塊數少於這個時，擠掉的都是灌的人自己的連線。被擠到的玩家看到連線中斷、重連。
- **被擠掉或被拒的連線在處理者結束之前仍算在連線總數裡**：處理者卡住、一直沒結束時，到了上界 `Pending + MaxSources × PerSource` 會拒絕所有新連線（503）。三款的處理者在底層連線關掉時馬上結束，正常碰不到；`rejected_total{reason="conns"}` 不是零就要查。
- **同一區塊的正常用戶共用分額**：行動網路、學校、公司常讓很多人落在同一個 /48 或 /24。區塊裡有人灌時，同區塊的正常用戶會跟著被拒或被擠掉（別的區塊不受影響）；沒人灌時，同一區塊同時有 `BlockSources` 個來源完成握手、或 `BlockPending` 條同時在握手才會撞到。
- **電信業者的共用 IPv4（CGNAT）、辦公室與公共 Wi-Fi**：同一個公網位址後面可能有很多人。`PerSource` 原本是 4，第 5 人就連不上，2026-12-15 已調成 16（擁有者拍板，見「建議值」）；同一個位址同時超過 16 條還是會互相擋到，看到 `rejected_total{reason="per_source"}` 變多時再調高，或改成對 IPv4 放寬（調高前先照 `MaxSources` 那列守住連線總數）。
- **全站同時在玩的不同來源變少**：`PerSource` 調成 16 時 `MaxSources` 同步降到 1/4，連線總數的上界不變。百家樂、老虎機全站同時最多 128 個來源，搶記憶體 512 個；搶記憶體設計上 500 房 × 4 席 = 2000 位真人，各自一個來源時坐不滿，第 513 個來源拿 503。要兩者兼得，得先量每條連線的記憶體、證明容器裝得下更大的上界，或在模組加一個和來源數分開的連線總數上限。
- **NAT64 自訂前綴與 Teredo 不拆**：只拆公定前綴 `64:ff9b::/96`。用自訂前綴（`64:ff9b:1::/48` 或業者自己的）轉換 IPv4 用戶時，所有人會落在同一個 /64，共用 `PerSource`；Teredo（`2001::/32`）的用戶在同一台 Teredo 伺服器底下也是同一個 /64。Teredo 實務上已經停用；部署在只有 IPv6、前面有 NAT64 的環境時要先確認用的是哪個前綴。
- **登入限流表滿時會擠掉還在用的來源**：同一段時間內超過 `MaxKeys` 個來源在登入時，被擠掉的來源回來會拿到新的 `Burst` 個。能造成這種情況的人本來就有很多來源，擠掉不讓他多得到什麼；擠掉的次數有計數（`Dropped`）可以接告警。
- **多份程序各算各的**：要跨程序共用就要外部儲存；目前每款只跑一份。
