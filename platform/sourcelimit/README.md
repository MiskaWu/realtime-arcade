# platform/sourcelimit　每來源上限

給三款 WebSocket 伺服器共用的每來源上限：同時連線數、未完成握手的連線總數、登入的速率。修 [#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-01（一個來源就能坐滿百家樂整桌）、P-02（IPv6 登入限流以單一位址為鍵）、P-03（以來源為鍵的表沒有上界）。驗收條件：[p-sourcelimit](../../docs/acceptance/p-sourcelimit.md)。

模組只提供機制，數值全部由遊戲傳入、不帶預設值；三款各自接上是各遊戲線的 PR（見「怎麼接」）。只用標準函式庫。

## 保證

1. **來源**：IPv4 是單一位址，IPv6 是 /64 前綴；IPv4 映射的 IPv6 位址（`::ffff:a.b.c.d`）當成 IPv4；區域（`%eth0`）不算。不合法的位址全部歸成同一個來源（寧可一起擋）。IPv4 相容（`::a.b.c.d`）與 NAT64（`64:ff9b::/96`）照一般 IPv6 處理。
2. **同時連線**：同一個來源的連線（含還沒完成握手的）不超過 `PerSource`；全部來源合計還沒完成握手的不超過 `Pending`；有連線的來源數不超過 `MaxSources`。被拒的回哨兵錯誤並計數，沒有任何效果。
3. **表有上界**：連線表只放連線數大於零的來源，釋放到零就刪，筆數不超過 `MaxSources`；限流表筆數不超過 `MaxKeys`。灌 10 萬個不同的 /64：連線表 1 萬筆、堆積增加 1.2 MiB（含放行的票）；限流表 1 萬筆、2.1 MiB（`heap_test.go`，本機實測）。
4. **歸還只算一次**：`Established`、`Release` 可以重複呼叫、可以同時呼叫；釋放之後的 `Established` 沒有效果；沒呼叫 `Established` 就 `Release` 也會歸還未完成握手的名額。
5. **登入限流**：表裝得下全部來源時，結果和沒有上界的權杖桶逐次相同（遊戲原本的 `limiter` 同一套算法）；時鐘倒退不補也不扣。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `Key(addr) netip.Prefix` | 位址歸成來源（保證 1）。登入限流、百家樂的每桌座位上限都用這個鍵 |
| `NewConns(ConnConfig) (*Conns, error)` | 建立連線計數。`PerSource`、`Pending`、`MaxSources` 都要是正數，否則 `ErrConfig` |
| `(*Conns).Acquire(addr) (*Ticket, error)` | 占一條連線與一個未完成握手的名額。拒絕時依序檢查並回 `ErrPerSource`、`ErrSources`、`ErrPending`（`errors.Is`） |
| `(*Conns).Middleware(source, next) http.Handler` | 掛在 `GET /v1/ws` 前面：升級之前就擋（`ErrPerSource` 回 429，其餘回 503，都不呼叫 `next`）；放行時票放進 context，`next` 回來時（含 panic）釋放 |
| `(*Conns).Stats() ConnStats` | 目前的來源數、連線數、未完成握手數，與三種拒絕的累計次數 |
| `(*Ticket).Established()`、`Release()`、`Source()` | 握手完成、連線結束、這條連線的來源。nil 的票呼叫什麼都不做（`Source` 回零值） |
| `WithTicket(ctx, t)`、`FromContext(ctx)` | 票放進、取出 context；沒有票時 `FromContext` 回 nil |
| `NewRate(RateConfig) (*Rate, error)` | 建立登入限流：每個來源一個權杖桶，一開始 `Burst` 個、每 `Per` 補滿；表上限 `MaxKeys` |
| `(*Rate).Allow(addr, now) bool`、`Stats() RateStats` | 這一次放不放行；目前筆數、累計擋下次數、表滿時擠掉還在用的來源的次數 |

`Conns` 對外三個方法、`Ticket` 三個、`Rate` 兩個（ADR-0003「模組的規矩」第 2 條）。

## 建議值

數值寫進各遊戲的規格（防灌那一節）與設定，模組不帶預設值。下表是建議的正式值：

| 值 | 建議 | 理由 |
|---|---|---|
| `PerSource` | 4 | 正常玩家一款遊戲一條連線；重連時舊連線可能還沒關完；同一個家用 IPv4 後面可能有幾個人。坐滿百家樂 100 席要 25 個來源，比現在的 1 個貴得多（但見「已知限制」的 IPv6 /48） |
| `Pending` | 256 | 三款的 Hello 等待上限都是 3 秒，正常握手在 1 秒內完成。256 條等於每秒約 85 條新連線持續 3 秒都不擋；沒送 Hello 的連線 3 秒後自己關，灌的人得一直重開 |
| `MaxSources` | 百家樂、老虎機 512；搶記憶體 2048 | 連線總數最多 `MaxSources × PerSource`。百家樂、老虎機的容器 128 MB（`GOMEMLIMIT` 96 MiB），最壞 2048 條；搶記憶體 500 房 × 4 席 = 2000 位真人，容器 256 MB。每條連線約占數十 KB 是**推論**（緩衝、讀寫兩個 goroutine、送出佇列），各遊戲線用自己的灌量測試量過再定 |
| 登入 `Burst`／`Per` | 沿用 `MR_GUEST_PER_MIN`（10）／1 分鐘 | 不改行為，只換鍵與加上界 |
| 登入 `MaxKeys` | 10,000 | 沿用三款 `limiter` 現在開始清表的門檻；量過 1 萬筆約 2 MiB |

**測試與壓測要調高**：L3、L4、壓測、演練的所有用戶端都從同一個位址連（`127.0.0.1`、`::1`），四人同房就剛好 4 條，重連時會撞到 429。照 `MR_GUEST_PER_MIN` 的做法做成環境變數，預設是正式值，測試的設定調高。

## 怎麼接

三款的形狀一樣：登入 API 各有一份相同的 `clientIP`（只在對端是受信任的代理時讀 `X-Real-IP`，驗收 E4）與權杖桶 `limiter`；WebSocket 處理者掛在 API 的 `GET /v1/ws`，在同一個 goroutine 讀到連線結束。所以每款都是下面六步，差別只在檔案與行號（以 `main` 的 `326b56d` 為準）。

**接之前先確認部署的 `MR_TRUSTED_PROXIES` 有設、edge 有覆寫 `X-Real-IP`。** 沒設的話所有人都算成 edge 一個來源：登入限流只是一堆 429，連線上限卻會讓全站只剩 `PerSource` 條連線。建議 app 啟動時，`TrustedProxies` 是空的就把這件事印成警告，L3 用受信任代理加 `X-Real-IP` 打一次 P-01 的測試。

1. **數值**：在規格的防灌那一節寫 `PerSource`、`Pending`、`MaxSources`、登入的 `MaxKeys`（理由抄上表或自己量），設定加環境變數，`config_test` 補範圍檢查。
2. **取來源**：`clientIP` 改回傳 `netip.Addr`（對端位址解不開回零值，`Key` 會把它們歸成同一個來源）。
3. **登入限流**：`newLimiter(...)` 換成 `sourcelimit.NewRate(...)`，`s.guests.allow(s.clientIP(r), now)` 換成 `s.guests.Allow(s.clientIP(r), now)`；刪掉 `http.go` 的 `limiter`、`bucket`、`prune`（同一個 PR 刪，不留兩份）。這一步修 P-02 與限流表那一半的 P-03。
4. **掛載**：`mux.Handle("GET /v1/ws", s.cfg.WS)` 換成 `mux.Handle("GET /v1/ws", s.cfg.Conns.Middleware(s.clientIP, s.cfg.WS))`，`api.Config` 加 `Conns *sourcelimit.Conns`。
5. **握手完成**：WebSocket 處理者驗完 token 之後呼叫 `sourcelimit.FromContext(ctx).Established()`。三款的 `ctx` 都是 `context.WithoutCancel(r.Context())` 衍生的，票在裡面。沒經過 `Middleware` 的單元測試拿到 nil 的票，照常呼叫。
6. **指標與測試**：`Conns.Stats()`、`Rate.Stats()` 用 `prometheus.NewGaugeFunc`／`NewCounterFunc` 接到遊戲自己的註冊表（例如來源數、未完成握手數、`rejected_total{reason="per_source|sources|pending"}`、登入表擠掉次數）。L3 加 P-01 的測試：同一來源開到 `PerSource + 1`，多出的那條被拒、別的來源照常連上；握手完成後 `Stats().Pending` 回到 0、斷線後全部歸零。

| 步驟 | 搶記憶體 | 百家樂 | 老虎機 |
|---|---|---|---|
| 1 數值 | `internal/config/config.go`（`MR_GUEST_PER_MIN` 旁，第 68 行）；規格 `docs/spec/protocol.md` | `internal/config/config.go` 第 56 行旁；規格 `docs/spec/protocol.md` §5.3（P-05 的防灌門檻同一節） | `internal/config/config.go` 第 53 行旁；規格 `docs/spec/game-rules.md` §16 限制值 |
| 2 取來源 | `internal/api/http.go` 第 65 行 `clientIP`；`realip_test.go` 跟著改 | `internal/api/http.go` 第 65 行 | `internal/api/http.go` 第 65 行 |
| 3 登入限流 | `internal/api/api.go` 第 97 行建、第 125 行用；刪 `http.go` 第 14–57 行 | `internal/api/api.go` 第 61、81 行；刪 `http.go` 第 14–57 行 | `internal/api/api.go` 第 53、81 行；刪 `http.go` 第 14–57 行 |
| 4 掛載 | `internal/api/api.go` 第 111 行；`internal/app/app.go` 第 127 行的 `api.Config` 傳 `Conns` | `internal/api/api.go` 第 71 行；`internal/app/app.go` 第 70 行 | `internal/api/api.go` 第 63 行；`internal/app/app.go` 第 79 行 |
| 5 握手完成 | `internal/room/conn.go` `ServeWS`：第 235 行 `h.signer.Verify` 通過之後 | `internal/table/conn.go` `ServeHTTP`：第 268 行 `Signer.Verify` 通過之後 | `internal/wsconn/wsconn.go` `hello`：第 195 行 `Verifier.Verify` 通過之後（`hello` 收到的 `ctx` 就有票） |
| 6 指標 | `internal/room/metrics.go` | `internal/table/metrics.go` | 老虎機目前沒有指標端點：先把計數印進日誌，或等改用 `platform/runtime` 的管理埠時接上 |

路徑都在 `games/<遊戲>/` 底下。

### 百家樂另外要做的（不在本模組）

「同一來源在同一桌最多幾席」是百家樂自己的規則，由百家樂線做：數值寫進百家樂的規格與 `rules`，入座時以 `sourcelimit.FromContext(ctx).Source()` 為鍵計數（和連線上限同一個鍵），超過就照「牌桌滿了」處理。測試照 P-01：同一來源坐到上限加一被拒，別的來源照常入座。

## 使用者

| 使用者 | 狀態 |
|---|---|
| 搶記憶體、百家樂、老虎機 | 還沒接；各遊戲線照「怎麼接」各開一個 PR |

## 不做什麼

- 不決定來源位址：誰是受信任的代理、讀哪個標頭，由遊戲的 `clientIP` 決定（E4）。
- 不做跨程序的計數：每個程序一份。同一款遊戲跑多份時，上限是每份各算（見已知限制）。
- 不管時鐘：`Rate.Allow` 的 `now` 由呼叫端給。
- 不管遊戲的規則：每桌座位、每局下注這類以來源或玩家為鍵的上限留在遊戲裡。
- 不決定 WebSocket 的關線碼：`Middleware` 在升級前用 HTTP 狀態碼拒絕；要在升級之後送遊戲自己的關線碼，遊戲直接用 `Acquire`、`WithTicket` 自己包。

## 已知限制

- **IPv6 一整段 /48 的人仍然有很多來源**：很多雲端主機與家用網路給一整段 /48 或 /56，等於 65,536 或 256 個 /64。這種人坐滿百家樂一桌只要 25 個 /64，連線上限擋不住；擋得住的是表的上限（灌不爆記憶體）與登入限流的成本。要再收緊，可以加第二層「每個 /48 合計」的上限，屆時加在本模組。
- **電信業者的共用 IPv4（CGNAT）**：同一個公網位址後面可能有很多手機用戶，`PerSource` 4 會讓他們互相擋到。目前的流量看不到這種情況；看到 429 變多時再調高，或改成對 IPv4 放寬。
- **登入限流表滿時會擠掉還在用的來源**：同一段時間內超過 `MaxKeys` 個來源在登入時，被擠掉的來源回來會拿到新的 `Burst` 個。能造成這種情況的人本來就有很多來源，擠掉不讓他多得到什麼；擠掉的次數有計數（`Dropped`）可以接告警。連線表不擠（擠掉等於讓連線不再被計算），滿了就拒絕新來源。
- **多份程序各算各的**：要跨程序共用就要外部儲存；目前每款只跑一份。
