# platform/backoffice：營運後台（公開唯讀頁）

決策在 [ADR-0002](../../docs/adr/0002-ops-backoffice.md)，介面在 [platform/opsmetrics/SPEC.md](../opsmetrics/SPEC.md)，驗收條件在 [docs/acceptance/d-backoffice-v1.md](../../docs/acceptance/d-backoffice-v1.md) 與 [d-backoffice-real.md](../../docs/acceptance/d-backoffice-real.md)（接真資料）。

## 這一版放什麼

一頁、免登入、唯讀，網址 `/ops/`。只放**已開放那款遊戲的演練 bot**（SPEC §11），每款遊戲的開關預設關閉。
版面是「三款並排」（擁有者 2026-12-10 從版面稿兩案挑定）：頁首一句大標講有沒有 RTP 超出容許帶（有就點名並能跳到那一列），接著各款並排對照（狀態、RTP 判定、演練次數與五個加總），再往下是逐次演練的 RTP 帳目。手機直拿時對照表改成一款一行，加總放到每款帳目的開頭。

- 每次公開的演練：押注、派彩、莊家淨收（押注 − 派彩，虛擬積分）、局數、同時在線峰值與平均。
- 每個（RTP 版本, 下注種類）：實際 RTP、理論值、理論值 ±3σ 的容許帶與判定（在帶內、超出、樣本不足、不畫帶；SPEC §6.1.1）。算實際 RTP 的欄位（派彩，或以回報計時的回報）遊戲標沒提供時，那一列判定「無資料」，不拿遊戲送的 0 算（SPEC §6「沒提供與 0」）；數字格的「無資料」與這個判定都經 `NotProvided`。
- 每個數字可點開：遊戲 `Describe` 給的欄位來源與查詢原文，以及後台送出的 `QueryStats`（F1）。每個 bot 的數字旁標「模擬族群」（F3）。
- 時間範圍只有三個：近 24 小時、近 7 天、開放以來（最多 366 天）；全部只到完整界線 C 為止。
- 遊戲不是可公開的狀態時（尚未開放、介面版本不符、界線倒退、設定錯誤、暫時無法判斷、尚無已完成的資料），那款只顯示狀態與原因，沒有任何數字。
- 頁首插圖與空狀態插圖用平台素材：`static/office-header.webp`、`static/office-empty.webp` 是 `platform/web/ui-kit/assets/` 的複本（Go 的嵌入讀不到套件目錄外），由公開頁自己送（同源，CSP 的 `img-src 'self'`）；測試比對兩份一個位元組都不差，素材重新產生後要重新複製。`static/` 底下的檔照副檔名查表送出（`server.go` 的 `staticTypes`），加新種類要加一列。
- 外框和大廳同一套（平台美術規則書 `platform/web/ui-kit/design/art-direction.md` §1、§8；擁有者 2026-12-11 要兩個後台照設計改版）：頂列左上是回大廳的膠囊（`platform/web/ui-kit/design/lobby-link.md`），接著是大廳的品牌標誌；頁首整塊用插圖當背景，只放示範標示、頁名與最大的那句 RTP 判定，字在左半的暗區（手機是插圖靠右上、標題疊在淡出的下緣），時間範圍與資料時間在插圖下面的平底上，說明段在頁尾「怎麼讀這一頁」；RTP 與容許帶的定義畫面上只在「RTP 帳目」的區塊說明講一次（每張演練卡的表格說明留給讀屏）；各款對照與每款帳目是大卡片，每次演練是卡片裡較暗的一格；空狀態插圖 160×120 置中、說明在下。GM 後台（`platform/gm/cmd/server`）用同一套樣式，兩份樣式表各自內嵌，改一邊要對照另一邊。

畫面：[screens/](screens/)（手機直拿 390×844、手機橫放 844×390、桌面 1280×800，資料來自 `cmd/server` 的示範資料）。

## 示範模式與正式模式

只有一個進入點 `cmd/server`，部署單元的 `MR_STAGE` 選模式（驗收 [d-backoffice-real.md](../../docs/acceptance/d-backoffice-real.md) BR4）：

- **示範模式**（沒設 `MR_STAGE`；示範資料在 `demo/`）：只給本機看畫面，部署的單元一定有 `MR_STAGE`。三款都接契約替身（`statsfake`），數字是寫好的。頁首在大標之前標「示範資料：以下數字由契約替身產生，不是實際營運數字」（`DemoNotice`），分頁標題加「（示範資料）」，開頭那句改成「這一頁目前是示範」。任何一屏單獨截圖都看得出是示範：頁首大標以「示範：」開頭，每款帳目標題旁有「示範」膠囊，頁尾聲明重複一次標示；h1 用 `aria-describedby` 指到標示；不寫「每 30 秒更新」（示範數字啟動後不會增加）。
- **正式模式**（`MR_STAGE=next` 預備站、`MR_STAGE=prod` 正式站）：讀那個環境內嵌的設定（[sites/next.yaml](sites/next.yaml)、[sites/prod.yaml](sites/prod.yaml)），經 `platform/svclink` 呼叫各款的統計監聽，沒有示範標示。開關關著的款不連、不需要金鑰與憑據，顯示「檢查中」；開關打開的款要有憑據與營運金鑰才啟動得了，連不上就顯示「暫停顯示：這次沒拿到完整資料」，遊戲回界線 0 就顯示「等待資料」。三種都沒有任何數字。允許的版本是部署單元給的 `MR_BUILD_VERSION`（SPEC §11「本次部署的版本」，裁決 [D-2026-12-11-D-01](../../docs/decisions/2026-12-11-D-01.md)、[D-2026-12-18-D-01](../../docs/decisions/2026-12-18-D-01.md)），頁面照實寫明只顯示整次都跑在這一版上的演練；它沒給或不是 `sha-` 加 7 位十六進位就不啟動。其他 `MR_STAGE` 值不啟動。
- 頁面標不標示範跟著資料來源走：用戶端實作 `statsapi.Synthetic` 而且回 true（替身就是），這次刷新就是示範模式。只要有一款是替身，整頁都標示範，寧可把真數字也標成示範，不會把替身的數字當成實際營運數字。

## 怎麼做的

| 檔案 | 做什麼 |
|---|---|
| `gate.go` | SPEC §11 的開放判斷：上線日自檢、開放前的演練、用過的版本、C 的順序、超過 366 天分段查 |
| `refresh.go` | 每 30 秒刷新：`Describe`、判斷、三個範圍的顯示查詢、同一個 C 的第二次判斷，產生 `View` |
| `boundary.go` | SPEC §4「取用端遇到倒退」：記住每款的最大界線 M 並寫進狀態檔；倒退就隱藏那款，等人工清除（進入點的 `clear-regressed <遊戲>`）。狀態檔是唯一的真相：每次判斷重讀、每次修改在檔案鎖裡讀改寫，換版時兩個位子與清除指令開同一個檔也不會互相蓋掉。記憶體儲存的遊戲另外記住回應者的開機編號：換了就把 M 從零重記，一次刷新混到兩個開機編號就這次不顯示 |
| `rtp.go` | 容許帶與判定 |
| `server.go`、`page.go`、`templates/`、`static/` | 公開頁：只收 GET、HEAD，回應一律從快取給，每個來源限流（鍵與表用 `platform/sourcelimit` 的 `Rate`：IPv4 一個位址、IPv6 一段 /64 算一個來源）；CSP 不允許腳本與外部資源，只允許同源的樣式表與圖片 |
| `statsapi/` | 後台呼叫統計端點的連接埠，與經 `platform/svclink` 的轉接器（`LinkClient`）；每個回應的位子與開機編號由 `WithOrigin` 交給要的呼叫端 |
| `config.go`、`sites/` | 預備站與正式站的設定（內嵌）：連線、每款的上線日與公開開關；營運金鑰與憑據不在設定裡 |
| `statsfake/` | 契約替身：照 `backoffice` 範圍回答（範圍外 403、排除沒有演練編號的紀錄），用它做頁面、測試與展示；`Backend()` 把它掛到 `opsmetrics` 外殼與真的 `svclink` 監聽上測用戶端 |
| `demo/` | 示範資料：三款遊戲的設定與寫好帳目的替身，`cmd/server` 用它 |
| `edge.go` | 部署在 edge 後面：補回被剝掉的 `/backoffice` 前綴，根路徑的 `/readyz`、`/healthz` 回 200；載入了內部連線憑據時，健康回應帶它的到期日（`Svclink-Not-After`，UTC 的日期，排程 `svc-cert-expiry` 讀它提醒換發） |

頁面由伺服器直接產生，沒有前端建置、沒有腳本（ADR-0002：不引入新的前端框架）；點開數字用 HTML 的 `<details>`。樣式只用平台設計符記，`TestStyleUsesPlatformTokens` 對照 `art/styles/platform/tokens.json`。
ui-kit 的元件程式還沒有；有了之後換成 ui-kit 的元件與 uicheck。

本機看畫面：

```bash
MR_ADDR=127.0.0.1:18090 go run ./platform/backoffice/cmd/server
```

然後開 `http://127.0.0.1:18090/backoffice/`。

## 已知限制

- **記憶體儲存的遊戲**（老虎機、百家樂；設定的 `memory_store`，SPEC §4，裁決 [D-2026-12-11-D-02](../../docs/decisions/2026-12-11-D-02.md)）：統計只在伺服器記憶體裡，伺服器重啟（每次部署、當掉）後從零重算，之前的數字從頁面消失、沒有地方留底。頁面在那款的資料完整時刻旁寫明。兩款落庫後拿掉這條。
- **RTP 判定多半是「樣本不足」**：部署後的演練量小，不到容許帶要的 10,000 筆有效樣本（SPEC §6.1.1），頁面看得到局數與實際 RTP，看不到有沒有超出容許帶。
- **正式站的數字只有發布時那一段演練**：換版就從零重新累計，兩次發布之間不會增加。

## 部署需要（交 B 線）

- **進入點**：部署包編 `platform/backoffice/cmd/server`；監聽位址讀 `MR_ADDR`（沒設時只聽 127.0.0.1:8080）；網址前綴 `/backoffice/`，edge 剝掉前綴再轉進來，`EdgeHandler` 補回去，直接連服務帶前綴也行；健康檢查是根路徑的 `/readyz`、`/healthz`，不受限流；預備站與正式站載入了憑據時，健康回應帶 `Svclink-Not-After: <到期日>`（ADR-0006 決策 10，驗收 d-cert-expiry），示範模式不帶。第一次刷新完成前頁面回 503。
- **限流**：每個訪客每分鐘 600、突發 100：`MR_TRUSTED_PROXIES` 列的代理（部署時是 edge-caddy 的 `172.30.0.2`）連進來時採用它覆寫的 `X-Real-IP`，其他來源一律用連線位址，`X-Forwarded-For` 不看；格式不對就不啟動。
- **環境**：`MR_STAGE`（預備站 `next`、正式站 `prod`）與 `MR_BUILD_VERSION`（映像標籤，和遊戲的單元同一個值）。
- **連到遊戲**（開關打開的款才需要）：遊戲的統計監聽走 `edge` 網路上的雙向憑證（ADR-0006）。設定只寫專案與埠（`link.project`、`link.port`）：後台出示 `backoffice.<專案>.internal`、只認 `<遊戲>.<專案>.internal`，依序試位子別名 `<專案>-<遊戲>-a`、`-b`。憑據是 podman secret `<專案>_svc_backoffice` 以檔案掛在 `link.bundle_file`（`/run/secrets/svc`）；每款一把營運金鑰，環境變數 `MR_OPS_KEY_<遊戲代號轉大寫、連字號換底線>`（例如 `MR_OPS_KEY_SLOTS`），至少 32 位元組。後台不連任何資料庫。
- **狀態檔**：界線倒退的標記（SPEC §4）寫在 `MR_STATE_DIR`（部署給的卷，見 deploy/README.md），重啟、換位子都還在；正式模式沒設就不啟動，示範模式用暫存資料夾。人工確認後在容器裡跑 `/app/backoffice/server clear-regressed <遊戲>` 清除，執行中的後台下一次刷新（30 秒內）就照常判斷。

## 每款遊戲要實作的最小端點（交協調線分派）

公開頁第一版只用到下面這些；完整介面見 SPEC，這裡是「讓這一頁有數字」的最小集。

1. **統計監聽**：用 `platform/svclink` 開一個 `backoffice` 範圍的監聽，路由交給 `platform/opsmetrics` 的外殼（`NewShell(...).Routes(keys)`），不自己寫 HTTP 處理與金鑰比較。部署給的變數與秘密見 ADR-0006 與部署包；`POST /arcadeops/v1/describe`、`POST /arcadeops/v1/stats`，`application/x-protobuf`，`Authorization: Bearer <營運金鑰>`（SPEC §2）。
2. **`Describe`**：`game_id`、`display_name`、`build_version`、`interface_version = 1`、`settlement_scope`；`theoretical_rtps` 列出每個（RTP 版本, 下注種類）的 `rtp`、`payout_variance_per_unit`、`math_report_path`；`metric_sources` 涵蓋 SPEC §9 第 2 項的每個欄位，`field` 寫成「訊息名.欄位名」（`EconomyValues.wager_total`）；公開頁查的是 `ShownFields()` 那幾個（沒做的標 `SOURCE_KIND_NOT_PROVIDED`，頁面顯示「無資料」；同一欄位列多筆都會列出；回報總額沒列時用派彩的來源）。各款的 `TestBackofficeFindsEverySource` 拿真實的 `Describe` 走後台的查法（`IndexSources`、`SourcesOf`）。
   **`metric_sources` 的 `description`、`query` 與 `math_report_path` 會原樣放上公開頁**（點開數字就看得到），所以只能寫給訪客看也無妨的內容：不放內部主機名稱或位址、資料庫或服務帳號、連線字串、金鑰與內部網址。查詢原文寫表與欄位就好，參數用 `$1` 之類的佔位。
3. **`QueryStats`**，第一版只需要：
   - `bucket = BUCKET_ALL`，範圍對齊分鐘、最長 366 天（後台會分段）。
   - `filter.player_kind = PLAYER_KIND_BOT`。
   - `group_by` 這三種（白名單在 `gate.go`，全部合 `backoffice` 範圍）：`[drill_id]`、`[drill_id, build_version]`、`[drill_id, rtp_version, bet_type]`。
   - 經濟列：`wager_total`、`payout_total`、`settlements`、`refund_total`、`event_wager_sq_sum`（列是單一組合時）；回報和入帳不同的遊戲另帶 `return_total`（SPEC §6.1，後台的實際 RTP 與容許帶用它）。
   - 營運列：`rounds`、`online_peak`、`online_sample_sum`；`buckets[].online_sample_count`。
   - `complete_until_unix_ms`：通過 SPEC §9「完整界線」四條性質測試之前回 0（後台那款就顯示「尚無已完成的資料」）。
4. **演練身分**：bot 用演練憑證登入，工作階段帶 `drill_id`、`bot_cohort`（SPEC §3）；補位 bot 是 `drill_id` 空字串、`bot_cohort = "fill"`。
5. **開放的前提**（SPEC §9、§11）：「演練與真人不同房」的契約測試成為該款 CI 的必要檢查，並寫進該款 `RULES.md`（一行裡有「演練與真人不同房」與反引號的測試名；站台設定打開開關時，`TestSiteOpenGamesHaveIsolationRule` 讀這一行，沒有就紅）。之後由後台設定打開開關，兩個環境都用本次部署的版本，遊戲要讀部署單元給的 `MR_BUILD_VERSION` 當 `build_version`，對不上的演練不公開。
6. **記憶體儲存的遊戲**（SPEC §4）：`RULES.md` 寫明「記憶體儲存」與界線的做法、標「待遷移」（站台設定打開開關時 `TestSiteOpenGamesHaveIsolationRule` 一起查）；§9 的界線測試在同一次啟動之內跑。開機編號由 `svclink` 的回應標頭自動帶，遊戲不用另外做。
7. **部署接上**（ADR-0006、裁決 [D-2026-12-15-D-01](../../docs/decisions/2026-12-15-D-01.md)）：打開一個環境的開關的同一個 PR 在部署的依環境設定表加那款在那個環境的列（[`deploy/bundle/vars.tsv`](../../deploy/bundle/vars.tsv) 的 `MR_STATS_PORT`，[`deploy/bundle/secrets.tsv`](../../deploy/bundle/secrets.tsv) 的那款自己的營運金鑰與後台的那款的金鑰），部署包照表替那款的單元加上統計監聽與營運金鑰，替後台加上那款的金鑰（`TestSiteStatsLinkMatchesDeploy` 綁住設定與表，表的規則在 `deploy/bundle/per-env.sh`）。合併前擁有者要把那款的 `svc_<遊戲>`、`ops_key_<遊戲>`（與第一次的 `svc_backoffice`）放進那個環境的 Parameter Store；正式環境的前提與順序見 [deploy/README.md](../../deploy/README.md)「正式環境的統計連線」。遊戲的範本都有依環境設定的佔位，不用改範本。

各款要注意的地方：

- 搶記憶體：五種目標各是一種下注種類（σ² 不同），未命中的純退款 `bet_type` 是空字串；帳本在 sim 內，正確性欄位第一版不用。
- 老虎機：`SETTLEMENT_SCOPE_PER_WAGER`，σ² 是整轉（含免費遊戲）的變異數。
- 百家樂：`SETTLEMENT_SCOPE_SHARED_ROUND`，`event_wager_sq_sum` 先把同一手的注加總再平方；莊、閒、和各是一種下注種類；作廢局的退回進 `refund_total`、`bet_type` 空字串。
