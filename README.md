# Realtime Arcade

即時多人 H5 遊戲平台：同一套憲法、驗證流程與腳手架，量產多款遊戲。所有遊戲只用遊戲內積分，**不儲值、不兌換、不碰現金**。
一個人加數個 AI 模型，在這個 monorepo 裡完成；每款遊戲是 `games/` 底下的一個資料夾。

<!-- 主視覺位置：美術換皮完成後放截圖（docs/img/），目前先留空 -->

## 試玩

正式站在 `arcade.miskawu.com`（v1.1，2026-12-16 起；每一版的內容見 [CHANGELOG](CHANGELOG.md)），發布要擁有者核准；預備環境每次 `main` 更新就自動部署，網址在 `arcade-next.miskawu.com`，路徑相同。「門檻」是 [`scripts/conformance-pending.tsv`](scripts/conformance-pending.tsv) 列出的、還沒補齊的必備項目；補齊之前只能以試營運上正式站，大廳標「試營運」（[憲法](CONSTITUTION.md)第 14 條、[驗收條件](docs/handoff/07-acceptance-criteria.md)）。整體的服務拓樸見 [docs/architecture.md](docs/architecture.md)。

| 入口 | 網址 | 狀態 |
|---|---|---|
| 大廳 | [arcade.miskawu.com](https://arcade.miskawu.com/) | 正式站 |
| 搶記憶體：四人同房的即時射擊 | [試玩](https://arcade.miskawu.com/memory-rush/) | 正式站，試營運 |
| 百家樂：共用牌桌、三區下注 | [試玩](https://arcade.miskawu.com/baccarat/) | 正式站，試營運 |
| 老虎機：四種線注、一局結算 | [試玩](https://arcade.miskawu.com/slots/) | 正式站，試營運；五款各在大廳佔一格：霓虹果園、霓虹礦坑、第三款「霓虹晶洞」（鎖定重轉）、第四款「霓虹冰川」（連消：中獎的格子碎掉、上方往下補位再判一次，倍數照 ×1、×2、×3、×5、×8 往上走）、第五款「霓虹蜂巢」（跨局收集條：每局存花蜜，滿了一次付出） |
| 營運後台：只讀各款的統計 | [/backoffice/](https://arcade.miskawu.com/backoffice/) | 正式站是示範資料：數字由演練 bot 的契約替身產生，不是實際營運數字（[ADR-0002](docs/adr/0002-ops-backoffice.md)；正式站不接統計連線，[D-2026-12-15-D-01](docs/decisions/2026-12-15-D-01.md)）；[預備環境](https://arcade-next.miskawu.com/backoffice/)已接上搶記憶體、百家樂、老虎機三款的真實統計 |
| GM 後台：積分調整與雙人核准 | [/gm/](https://arcade.miskawu.com/gm/) | 正式站是示範身分（v1.1.0 起）：點一位就進去，自己走完「提出申請、換人核准」，只記在後台自己的帳本、不接任何遊戲（[ADR-0005](docs/adr/0005-gm-backoffice.md)）；[預備環境](https://arcade-next.miskawu.com/gm/)已有正式帳號登入、查玩家、雙人核准的積分調整與稽核，調整直接記進百家樂與老虎機（五款）的帳；示範身分在預備環境只動「示範帳本」，不動遊戲的帳；搶記憶體沒有跨局積分，只接局紀錄查詢（唯讀，預備環境已接上，客服與營運在工作台查） |

各款還缺的門檻項目（來源 [`scripts/conformance-pending.tsv`](scripts/conformance-pending.tsv)）：

| 遊戲 | 還缺哪些 |
|---|---|
| 搶記憶體 | 弱網路測試、畫面檢查、純積分聲明檢查、數學複核 |
| 百家樂 | 規章測試欄待建、畫面檢查、數學報告 |
| 老虎機 | 規章測試欄待建、弱網路測試、畫面檢查、數學複核、用戶端回報 |

## 七項主張與目前的證據

證據對照的是 `main` 的現況（`9ee8b428`，正式站 v1.1.3）。還沒有的寫「進行中」並連到追蹤項目。

| 主張 | 目前的證據 |
|---|---|
| C1 做得出博弈玩法的產品，不只一款 | 搶記憶體（即時射擊）、百家樂（牌桌）、老虎機（單次請求）三種形狀都在[正式站](https://arcade.miskawu.com/)以試營運上線，部署包用同一份映像收三款（[deploy/README.md](deploy/README.md)）。老虎機共用一個引擎、每款一份款式資料，五款都在正式站：第三款「霓虹晶洞」（鎖定重轉）、第四款「霓虹冰川」（連消掉落）與第五款「霓虹蜂巢」（跨局收集條）v1.1.0 起上線。 |
| C2 做得對 | 百家樂：[數學複核](games/baccarat/docs/math-review)通過；玩家端的驗算面板在瀏覽器用公開種子重算承諾、牌、勝方與派彩；每注只結算一次在兩個分頁與斷線重送下有測試；[四種網路條件](tools/netsim)與各個斷線時機都有瀏覽器測試。搶記憶體：每局只結算一次在重複、亂序、重送下有測試，數學報告由腳本重算並在單元測試比對；數學複核還缺。老虎機：第二到第五款的[數學複核](games/slots/docs/math-review)通過，上線的第一款還沒有通過的複核（種子期的兩項必須修已在規格改好，待重新複核，見 [fable-queue.md](docs/fable-queue.md) FQ-004）；紀錄頁、驗算面板與重新整理後記得還沒結算的局 v1.1.0 起在正式站（狀態層有測試，瀏覽器測試待建）。演練時 bot 的總帳與伺服器的帳會[逐筆對帳](tools/gameday)。其餘見[門檻進度](scripts/conformance-pending.tsv)。 |
| C3 做得快且可重複 | 見下面的數字：每款規格到第一個可玩版本的時數、被門檻擋下的 PR；新增一款靠[腳手架](scripts/new-game.sh)與[能力宣告](deploy/README.md)，部署與冒煙不用改 workflow。新增一款的邊際成本還沒量，進行中。 |
| C4 懂整門生意 | 共用模組：[session](platform/session/README.md)（訪客憑證）、[ledger](platform/ledger/README.md)（複式帳本）、[opsmetrics](platform/opsmetrics/SPEC.md)（統計介面，營運後台只經它取資料）、[gm](platform/gm/README.md)（權限表、雙人核准、雜湊串起的稽核）、[svclink](platform/svclink/README.md)（後台呼叫遊戲的內部連線，認人靠專案自己的 CA）。兩個後台在正式站是示範版：營運後台照決策放示範資料（[D-2026-12-15-D-01](docs/decisions/2026-12-15-D-01.md)），GM 是示範身分入口、只記在後台自己的帳本；預備環境的 GM 已有正式帳號登入、雙人核准的積分調整與稽核，調整直接記進百家樂與老虎機的帳，營運後台已接上三款的真實統計，進度看[交接文件](docs/handoff.md)。SinShot 進行中。 |
| C5 能上線與維運 | `main` 更新自動部署預備環境並跑部署後冒煙（[image.yml](.github/workflows/image.yml)）；上架流程（[release.yml](.github/workflows/release.yml)）每次發布都等擁有者核准才部署正式環境，已用來上 v1.0.0、v1.0.1（2026-12-11；第一次因正式環境缺三個秘密參數失敗，補上後重跑）、v1.1.0（2026-12-16）、v1.1.1 與 v1.1.2（2026-12-17）、v1.1.3（2026-12-18）；打版本標籤那一步一直被 repo 規則擋下，版本連結先指向當時的 commit（[CHANGELOG](CHANGELOG.md)）；三款都有每來源的連線上限與登入限流（[sourcelimit](platform/sourcelimit/README.md)），部署單元的秘密改成允許清單；EKS 平行驗證有 [Helm 套件](deploy/helm/README.md)，叢集實測的 PR（#112）擱置。 |
| C6 誠實、會取捨 | 驗收條件先訂，[每項一檔](docs/acceptance/README.md)；已知限制在本頁；沒過門檻不計數；每個數字都連到結果檔，[教訓一條一檔](docs/lessons.md)並盡量補成靜態檢查。 |
| C7 能把做法帶進團隊 | [憲法](CONSTITUTION.md)加[每款的規章](games/baccarat/RULES.md)、[腳手架](scripts/new-game.sh)、[獨立審查流程](.github/workflows/review.yml)、[AI 開發流程](#ai-開發流程)已有，審查改成每張 PR 一份、一輪、只擋三類（[D-2026-12-11-Z-01](docs/decisions/2026-12-11-Z-01.md)）；[觀點文](docs/viewpoint.md)已有草稿（擁有者還會改寫），帳本另兩個轉接器、新增一款的引擎改動量等數字還沒量到。 |

## 數字

每個數字來自 repo 內的結果檔，重跑方式寫在腳本開頭。效能數字只會來自租用的雲端機器的演練結果；目前還沒有，所以這裡不放。

<!-- numbers:begin -->
| 項目 | 結果 | 出處 |
|---|---|---|
| 規格到第一個可玩版本（小時） | 搶記憶體 13.2、百家樂 34.9、老虎機 36.6 | [spec-hours.json](docs/results/spec-hours.json) |
| 被門檻擋下的 PR（個） | 241 個 PR 中有 80 個被 CI 或審查擋下（CI 紅 68 個，其中 27 個發生時 main 本身也紅；審查不通過 15 個 PR、25 輪），另有 53 個關掉重切；CI 紅含環境造成的失敗，審查是人工貼的結論，數字只是上限 | [gate-stats.json](docs/results/gate-stats.json) |
<!-- numbers:end -->

## 請試著弄斷它

1. **搶記憶體**：開[搶記憶體](https://arcade.miskawu.com/memory-rush/)打一局，局終按「我要驗牌」，看瀏覽器用公開種子自己重算的結果是否全部吻合。
2. **百家樂**：開[百家樂](https://arcade.miskawu.com/baccarat/)，同一桌多開幾個分頁下注，看各分頁的牌面與結算是否一致；試著在發牌途中重新整理，看那一局的結果有沒有消失；從「紀錄」打開一局的驗算面板，看瀏覽器用公開種子重算的牌與派彩是否吻合。
3. **老虎機**：從[大廳](https://arcade.miskawu.com/)挑五款之一，轉幾局後重新整理，看餘額與上一局結果是否仍對得上；試著連點轉動，看同一局有沒有被結算兩次；在晶洞、冰川、蜂巢的追加流程播到一半時重新整理；從紀錄頁打開一局的驗算面板，看瀏覽器重算的盤面與贏分是否吻合。
4. 想找證據：被擋下的 PR 與審查結論在[被擋下的 PR 統計](docs/results/gate-stats.json)裡逐筆列出；各款的規格與規章在 `games/<遊戲>/docs/`。

斷線重連目前只有約 5 秒的重試（見[同步設計](games/memory-rush/docs/spec/netcode.md)），不適合拿來測，這是已知限制。

## 已知限制

- 三款都還有門檻項目沒補齊（見上面的門檻進度），所以都以試營運上正式站，大廳標「試營運」、不計數。
- 審查 workflow（[review.yml](.github/workflows/review.yml)）目前沒有一次成功啟動；實際的審查由協調線派獨立審查代理執行，結論貼在 PR 留言，所以「合併由審查把關」目前是手動流程。
- AI 代理使用擁有者的 GitHub 身分；審查與上架核准是流程規則加減速帶，不是技術隔離。
- 百家樂與老虎機的帳放在伺服器記憶體，伺服器重啟就清空：正式站每次發布新版本、預備環境每次部署、主機重開都會；只有搶記憶體用 PostgreSQL。
- GM 的積分調整在預備環境接上百家樂與老虎機；搶記憶體每局從 1,000 起算、沒有跨局積分，GM 對它只做局紀錄查詢，預備環境已接上，客服與營運的帳號在工作台查，示範身分不能查（那是真人的遊玩紀錄），看到的是標明的範例資料。正式環境的 GM 只有示範身分、不接任何遊戲的帳，緊急停收走部署流程。
- 正式站的兩個後台是示範版：營運後台顯示演練 bot 的示範數字（真實資料只接在預備環境，正式站照決策不接，[D-2026-12-15-D-01](docs/decisions/2026-12-15-D-01.md)），GM 只有示範身分入口、只記在後台自己的帳本；GM 的正式帳號與接上遊戲的真帳只在預備環境。
- 老虎機可以自己填玩家種子（v1.1.2 起），太好猜的只提醒、不擋；送出過的種子只記在同一個瀏覽器，換裝置或清掉瀏覽器資料就沒有了。
- 搶記憶體的場地、目標、砲台與打擊特效已換成第一批 AI 素材（等擁有者過目）；HUD、押注鈕、行情與新聞列、結算面板仍是 CSS 排版，下一批才換。手感調校需要真人在弱網路上試玩，尚未做。
- 斷線重連只重試約 5 秒，重新整理頁面會丟座位。

---

## 目錄

1. [平台](#平台)
2. [搶記憶體（Memory Rush）](#搶記憶體memory-rush)
3. [技術選型與理由](#技術選型與理由)
4. [驗證金字塔](#驗證金字塔)
5. [AI 開發流程](#ai-開發流程)
6. [靜態檢查](#靜態檢查)
7. [本地執行](#本地執行)
8. [這個專案是怎麼做出來的](#這個專案是怎麼做出來的)
9. [路線圖](#路線圖)
10. [無金流聲明](#無金流聲明)
11. [目錄導覽](#目錄導覽)

---

## 平台

共用有兩層。第一層是**方法**：憲法（[CONSTITUTION.md](CONSTITUTION.md)）、驗證金字塔、AI 開發流程、靜態檢查、CI 與目錄慣例只維護一份，每款遊戲直接沿用。
第二層是**程式**：[ADR-0003](docs/adr/0003-platform-modules.md) 取代了原本「等第二款再抽」的做法，因為第二、三款已經各自複製完了；規則是有兩個以上確定使用者的能力現在就做成 `platform/` 的模組，其餘留在遊戲裡並逐項寫明理由。
依賴方向由憲法第 13 條強制：`platform/` 不依賴任何遊戲，遊戲之間互不依賴（depguard 逐款檢查）。

| 模組 | 一句話 | 使用者（現況） |
|---|---|---|
| [session](platform/session/README.md) | 訪客憑證的簽發與驗證、訪客取名 | 搶記憶體已改用；百家樂、老虎機待改用，期限記在 [scripts/platform-modules.tsv](scripts/platform-modules.tsv) |
| [ledger](platform/ledger/README.md) | 複式、只增不改、交易鍵冪等的積分帳本（連接埠、記憶體轉接器、契約測試） | GM 後台的帳本連接埠照它的形狀；遊戲端改用待接 |
| [opsmetrics](platform/opsmetrics/SPEC.md) | 各款統計端點的共同介面與協定（`arcadeops.v1`） | 營運後台只經它取資料；預備環境接上三款的統計端點，正式站照 [D-2026-12-15-D-01](docs/decisions/2026-12-15-D-01.md) 不接 |
| [gm](platform/gm/README.md) | GM 後台的核心：四種角色的權限表、積分調整、雙人核准、雜湊串起的稽核紀錄 | GM 後台頁面；預備環境接百家樂與老虎機 |

每個模組有自己的 README（介面、使用者、不做什麼），對外介面不超過五個方法。模組的線上格式（憑證欄位、交易鍵）由模組的測試釘住，改名會讓已經發出去的東西失效。

```mermaid
flowchart TB
    subgraph Repo["realtime-arcade（單一 Go module、單一 pnpm workspace、單一 buf module）"]
        PROTO["proto/<br/>各遊戲協定與 arcadeops 統計介面"]
        GEN["gen/go<br/>產生碼"]
        subgraph PLATFORM["platform/"]
            SESS["session"]
            LEDG["ledger"]
            OPSM["opsmetrics"]
            GMM["gm"]
        end
        subgraph Games["games/"]
            MR["memory-rush"]
            BA["baccarat"]
            SL["slots"]
        end
        SHARED["CONSTITUTION、AGENTS、CLAUDE、.claude/、docs/、scripts/、Makefile、CI<br/>共用的方法"]
    end
    PROTO --> GEN --> Games
    PLATFORM --> Games
    SHARED -.-> Games
    SHARED -.-> PLATFORM
```

## 搶記憶體（Memory Rush）

> 試玩：[正式站](https://arcade.miskawu.com/memory-rush/)（服務拓樸見 [docs/architecture.md](docs/architecture.md)）。

> 2026 年，AI 伺服器把記憶體產能吃光：記憶卡、記憶體、SSD、顯示卡全面漲價。
> 四個人搶同一批貨，行情每 50 毫秒跳一次。90 秒後，誰手上的庫存最值錢？

四人同房、捕魚機式射擊的 H5 即時對戰遊戲。伺服器權威 20 Hz 確定性模擬、Protobuf over WebSocket、
開局承諾種子、局終公開，玩家可以按「我要驗牌」自己重算每一筆擲骰與行情。**純積分，無任何金流。**

這份作品集用一個從零開始的專案，示範高併發遊戲伺服器、狀態同步、H5 前端效能、
資料庫設計，以及把 AI 放進開發流程而不讓品質失控的做法。

> 狀態：**D1–D5 完成，D6、D7 部分完成**（Python bot、行動版、壓測數字、截圖有了；第一批 AI 素材換上了場地、目標、砲台與特效，HUD 與結算面板仍是 CSS；真人手感調校、示範影片延後）。
> 本機四個瀏覽器加 bot 能打完一局並通過驗牌；部署列在「之後」。進度與延後項目見 [games/memory-rush/docs/roadmap.md](games/memory-rush/docs/roadmap.md)。
> 表格裡的 TBD 都是「還沒量」，不是「忘了寫」。

![遊戲中：四人同房，左下是即時行情與自己的庫存](games/memory-rush/docs/images/gameplay.png)

![局終驗牌：用公開的種子在瀏覽器重算一整局，6 項全部吻合](games/memory-rush/docs/images/verify.png)

截圖由 `make readme-shots` 讓四個瀏覽器實際打一局後擷取。

### 賣點

| 給誰看 | 看什麼 |
|---|---|
| 玩家 | 一看就懂的時事梗：顯示卡是 100 倍 Boss、「翻新貨」標示 30 倍但可能是假的、全房共用的漲價行情決定最後排名。 |
| 營運 | 魚機核心循環（押注 → 射擊 → 擲骰 → 派彩）＋ 每局不同的行情事件，RTP 以數學證明固定在 96%，與玩家策略無關。 |
| 工程 | 伺服器權威、確定性模擬、只送「原因」不送「位置」的同步設計、可重播、可驗牌、每一條原則都有機器強制手段。 |

### 玩法

1. 按「開始」→ 3 秒內湊滿 4 人，不足由 bot 補位（bot 沒有任何特權，規則與驗證和真人相同）。
2. 每人 1000 籌碼，押注 1／2／5，拖曳瞄準、按下射擊、按住連射，每秒最多 5 發。
3. 目標物：

| 目標 | 倍率 | 特色 |
|---|---|---|
| 記憶卡 | 2x | 小、多、成群出現 |
| 記憶體 | 5x | 長條金手指 |
| SSD | 10x | 扁長、移動快 |
| 翻新貨 | 標示 30x | 外觀和真品一樣但會閃爍；20% 是假貨，打掉才揭曉，假貨不派彩 |
| 顯示卡 Boss | 100x | 剩 30 秒時登場，雙風扇大塊頭 |

4. 擊殺得到籌碼派彩，也得到該零件的**庫存**。全房共用一條即時行情（含「原廠減產」「砍單」新聞事件），
   結算時 `排名分數 = 籌碼 + 庫存 × 倍率 × 結算行情`。
5. 結算畫面公開本局種子，按「我要驗牌」由瀏覽器自己重算一遍。

完整數值、狀態機與數學論證見 [games/memory-rush/docs/spec/game-rules.md](games/memory-rush/docs/spec/game-rules.md)。

### 架構

```mermaid
flowchart LR
    subgraph Browser["瀏覽器（TS + Vite + PixiJS v8）"]
        NET["net<br/>WebSocket、proto 編解碼、時鐘同步"]
        STATE["state<br/>權威鏡像、預測、雜湊、驗牌"]
        VIEW["view / ui<br/>PixiJS 場景、HUD、特效"]
        NET -->|領域事件| STATE -->|唯讀快照| VIEW
        VIEW -->|意圖：開火| STATE
    end

    subgraph Server["Go 模組化單體（單一執行檔）"]
        API["api<br/>HTTPS 路由、JWT"]
        MATCH["match<br/>配對、bot 補位"]
        ROOM["room<br/>房間 actor、20 Hz 迴圈、廣播"]
        SIM["sim<br/>純函式模擬（零 I/O）"]
        BOTAI["botai<br/>只看公開視圖"]
        STORE["store<br/>pgx + sqlc"]
        API --> MATCH --> ROOM
        ROOM -->|Step（輸入）| SIM
        ROOM --> BOTAI
        ROOM -->|非同步落庫| STORE
        API --> STORE
    end

    PG[("PostgreSQL 18")]
    PROM["Prometheus /metrics<br/>pprof（內部埠）"]
    PYBOT["Python bot<br/>跨語言冒煙"]

    NET <-->|"HTTPS（protobuf）"| API
    NET <-->|"WSS（binary protobuf）"| ROOM
    PYBOT <-->|WSS| ROOM
    STORE --> PG
    Server -.-> PROM
```

- 前端三層的依賴方向由 dependency-cruiser 強制（`view` 不得碰 `net`），見 [docs/frontend.md](docs/frontend.md)。
- 後端模組邊界與 `sim` 純度由 depguard 強制，goroutine 模型見 [docs/backend.md](docs/backend.md)。
- 協定與訊息見 [games/memory-rush/docs/spec/protocol.md](games/memory-rush/docs/spec/protocol.md) 與 [proto/memoryrush/v1/](proto/memoryrush/v1/)。

### 同步與防作弊

摘要（細節在 [games/memory-rush/docs/spec/netcode.md](games/memory-rush/docs/spec/netcode.md)）：

- **只送原因不送位置**：目標只送 `Spawned{path_id, spawn_tick}`、子彈只送 `BulletFired{angle, fire_tick}`，位置是雙方都會算的純函式。頻寬與場上物件數無關。
- **延遲渲染時間軸**：畫面落後估計伺服器時間 D tick（2–6，自適應），命中特效與子彈消失對得準。
- **只預測自己的子彈**：開火立即出膛，以「時間扭曲」在 400 ms 內收斂到權威時間軸；被拒就回滾。
- **每秒一次狀態雜湊**：FNV-1a 64，Go 與 TS 共用測試向量；不符時以快照自我修復並計數。
- **防作弊**：協定裡沒有「我打中了」這種訊息；冷卻、押注、角度、序號全在伺服器以伺服器 tick 驗證；翻新貨真假與未來行情在揭露前不存在於任何下行資料。
- **我要驗牌**：開局下發 `sha256(seed)`，局終公開 `seed`，前端逐項重算生成、擲骰、真假、行情、分數（[game-rules.md §12](games/memory-rush/docs/spec/game-rules.md)）。誠實聲明：承諾只證明局中沒換種子，不證明種子沒被事先挑過。

### 高併發設計與指標

設計重點（細節在 [docs/backend.md](docs/backend.md)）：

- 每房一個 goroutine 擁有全部房間狀態，無鎖；連線讀寫各一個 goroutine，以有界 channel 溝通。
- 每 tick 只編碼一次 `Frame`，全房共用同一份位元組。
- 慢用戶端不丟幀，佇列滿就踢掉讓它以快照重連（背壓有上界、記憶體有上界）。
- 落庫走非同步有界佇列，DB 慢不會拖慢 tick。
- `sim.Step` 穩態零配置（以 `testing.AllocsPerRun` 鎖定）。

**指標表**（依憲法第 8 條：每個數字都要有量測環境；此表由 `make perf-report` 從 `games/memory-rush/perf/results/*.json` 產生，未量測一律 TBD）

<!-- metrics:memory-rush:begin -->
| 指標 | 目標 | 實測 | 環境 |
|---|---|---|---|
| 單機同時房間數（tick p99 < 10 ms） | TBD | TBD | TBD |
| 單機同時 WebSocket 連線數 | TBD | TBD | TBD |
| `sim.Step` 耗時（典型負載） | TBD | TBD | TBD |
| `sim.Step` 每次配置數 | 0 | TBD | TBD |
| tick 抖動 p99 | TBD | TBD | TBD |
| 每用戶端下行頻寬 | 估計 ≈ 4.2 KB/s（[protocol.md §7](games/memory-rush/docs/spec/protocol.md)） | TBD | TBD |
| 每房記憶體 | TBD | TBD | TBD |
| 落庫延遲 p99 | TBD | TBD | TBD |
| 前端 FPS（中階手機，150 物件） | 60 | TBD | TBD |
| 首次載入 JS gzip 大小 | TBD | TBD | TBD |
<!-- metrics:memory-rush:end -->

效能數字改為只採用專案租用的雲端機器量測（憲法第 8 條）；量完由 `make perf-report` 從
[games/memory-rush/perf/results/](games/memory-rush/perf/results/) 的結果檔填入，結果檔要記下雲端機型與 commit。在那之前全部是 TBD。

### 7 天路線圖

7 天里程碑、延後項目與「之後」見 [games/memory-rush/docs/roadmap.md](games/memory-rush/docs/roadmap.md)。

## 技術選型與理由

版本號一律見 [docs/references.md](docs/references.md)，這裡只講理由。

| 選擇 | 理由 | 放棄的選項 |
|---|---|---|
| Go 模組化單體 | 一房一個 goroutine 的 actor 模型天然對應遊戲房間；單一執行檔部署簡單；模組邊界用 lint 強制，日後要拆服務有清楚切線 | 微服務（7 天內只會增加維運面積） |
| coder/websocket | 支援 `context`、API 小、維護中；`SetReadLimit` 與寫入期限好控 | gorilla/websocket（API 較舊、無 context） |
| Protobuf + buf | 一份 schema 產出 Go／TS／Python；`buf breaking` 讓「向後相容」可被機器檢查 | JSON（大且無 schema）、FlatBuffers（工具鏈重） |
| protobuf-es v2 | 產出純 TS 型別、可 tree-shake、符合 ES 模組 | protobufjs（型別較弱） |
| 伺服器權威 + 確定性 sim | 防作弊、可重播、可驗牌、可做黃金回歸，四件事共用同一個前提 | 用戶端判定命中（可被改） |
| PixiJS v8 | WebGL/WebGPU 2D 渲染成熟，合批與圖集是魚機類畫面的效能關鍵 | Phaser（附帶不需要的物理與場景系統） |
| PostgreSQL + pgx + sqlc | SQL 寫在 `.sql`、產生型別安全的 Go；查詢可直接 `EXPLAIN` | ORM（查詢不可見，難調校） |
| 計數器式 SHA-256 PRF | 每一筆抽樣都能單獨驗算，且無法由公開行情反推 | 串流式 PRNG（不可逐筆驗、可反推） |

## 驗證金字塔

| 層 | 內容 | 合併門檻 |
|---|---|---|
| L0 | 靜態檢查：格式、lint、型別、依賴邊界、buf lint/breaking、產生碼漂移、漏洞掃描 | 是 |
| L1 | sim 單元與性質測試：守恆、非負、RTP 窮舉、跨語言雜湊向量、fuzz | 是 |
| L2 | 黃金重播：固定種子＋輸入 → 逐檢查點雜湊一致 | 是 |
| L3 | 進程內整合：真實 WebSocket、bot 對局、惡意輸入、慢用戶端、`-race`、goroutine 洩漏 | 是 |
| L4 | Playwright：四個瀏覽器同房，比對 `stateHash`、去同步 = 0 | 是 |
| L5 | 壓測與 profile：N 房 bot 對打，產出帶環境的結果檔 | 每夜／手動 |
| L6 | 部署後冒煙 | 保留，部署後再做 |

每層的工具、斷言、指令、CI job 與失敗門檻見 [docs/verification.md](docs/verification.md)。

## AI 開發流程

這個專案假設大部分程式碼由 AI 代理撰寫，所以重點不是「AI 寫得多快」，而是**怎麼讓錯誤跑不出去**。現況是：

- **多條工作線並行**：每條線有自己的 worktree 與分支，一個 session 只做一個交付項；由一個協調 session 派工、開 PR、收結果（[工作線](docs/handoff/04-lanes.md)）。
- **每個 PR 一份獨立審查、一輪**：審查代理看不到作者的實作過程，只看差異、規格與測試結果；路徑只決定這一份要多看什麼（資安路徑多看憑證與權限，數學路徑多看機率與結算），不加派第二份（[審查流程](docs/handoff/04-lanes.md)）。審查 workflow 目前啟動不了，所以審查是協調線手動派、貼成 PR 留言（見已知限制）。
- **只擋三類問題**：不能玩、積分或機率會錯、資安；每條必須修都要標類別，審查閘門只收這三類。缺測試、措辭、設計與其他建議不擋合併，開 issue。
- **第二輪只複查擋下的那幾條，沒有第三輪**：修法以外的改動在第二輪一律擋下，要拆出去或從第一輪審起；還不過由協調線決定怎麼收尾（拿出去另開，或關掉重切），但不能放行未解的必須修（[D-2026-12-11-Z-01](docs/decisions/2026-12-11-Z-01.md)）。
- **教訓一條一檔，靜態檢查優先**：每類錯誤記一筆（[docs/lessons/](docs/lessons)），先補 lint、測試或 CI 檢查把它擋住，教訓只是紀錄（[docs/lessons.md](docs/lessons.md)）。

可查的統計（現查，時間是台北時間 2026-12-16 01:34；之後重跑會變）：

| 項目 | 數字 | 怎麼查 |
|---|---|---|
| PR 總數／已合併 | 241／182 | `gh pr list --state all --limit 1000 --json number -q length`；加 `--state merged` 是已合併 |
| 審查輪數／不通過的輪數 | 149／25 | [gate-stats.json](docs/results/gate-stats.json)，由 `scripts/gate-stats.sh` 數 PR 留言的「第○輪審查」標題；人工貼的結論，只是下限 |
| 裁決紀錄 | 45 筆 | `ls docs/decisions \| grep -c '^20'` |
| 教訓條目 | 115 筆 | `ls docs/lessons \| wc -l` |

機制與檔案：

| 機制 | 做什麼 | 檔案 |
|---|---|---|
| 憲法 | 不可違反的原則，每條都附「如何被機器強制」；沒有強制手段的不寫進憲法 | [CONSTITUTION.md](CONSTITUTION.md) |
| 工作守則 | 指令、目錄地圖、完成定義 | [AGENTS.md](AGENTS.md)、[CLAUDE.md](CLAUDE.md) |
| Hooks | 編輯後自動格式化；收工前強制 `make verify-fast`；產生碼與黃金檔禁止直接編輯 | [.claude/settings.json](.claude/settings.json) |
| 技能 | `/verify-pyramid`、`/review-independent`、`/lesson` 等固定流程 | [.claude/skills/](.claude/skills/) |
| 獨立代理 | 審查、驗證、效能、資安、數學、素材，各自限定工具與模型 | [.claude/agents/](.claude/agents/) |
| 模型分工 | 依工作風險指定模型與思考等級，預設偏省 | [docs/ai-workflow.md](docs/ai-workflow.md) |
| 自主決策 | 原本要等擁有者的事，交裁決代理並留紀錄；只有六類事情停下來問擁有者 | [AGENTS.md](AGENTS.md)「自主決策」、[docs/decisions/](docs/decisions/) |

## 靜態檢查

Go：gofumpt、golangci-lint v2（含 depguard 強制 `sim` 純度與模組邊界、errorlint、forbidigo、sloglint 等）、staticcheck、govulncheck、`go vet`。
TypeScript：`tsc --strict`、typescript-eslint `strictTypeChecked`、dependency-cruiser、knip、Prettier。
協定：`buf lint`、`buf breaking`、產生碼漂移。全清單與豁免政策見 [docs/static-analysis.md](docs/static-analysis.md)。

## 本地執行

> 需要 Go、Node（透過 corepack 的 pnpm）、uv 與 podman（本機 PostgreSQL）。指令定義在 [Makefile](Makefile)，`make help` 列出全部。
> 遊戲相關的目標預設 `GAME=memory-rush`（目前唯一的一款）；前端依賴在 repo 根目錄以單一 pnpm workspace 安裝。

```bash
make setup        # 安裝工具鏈與依賴
make dev          # 啟動 postgres（podman）+ server（測試模式）+ web（Vite）
make bots N=3     # 開 3 個無頭 bot 進同一房
make verify       # L0–L4 全跑
make bot-py       # Python bot 跨語言冒煙
```

開四個瀏覽器分頁到 `http://localhost:5173` 即可同房對戰。

## 這個專案是怎麼做出來的

依時間序記錄。每一步誰做、用什麼模型、做了什麼取捨，都寫出來——這本身就是「AI 導入開發流程」的示範。

### 1. 研究：從產品形態讀需求

研究代理先整理這一類產品的形態：以海外 H5 魚機與老虎機為主，所以「高併發」「H5 前端效能」「狀態同步」「Protobuf」不是泛稱，而是對應到真實的產品形態。
結論：作品要能直接對上「多人同房、伺服器權威、H5、可營運的數學模型」。（研究結論未在本階段重新查證，見 [references.md §6](docs/references.md)。）

### 2. 選玩法

比較四個候選：

| 候選 | 對上需求的程度 | 結論 |
|---|---|---|
| 捕魚機式多人射擊 | 高併發、即時同步、H5 渲染壓力、RTP 數學全部都有 | **採用** |
| Crash（爆點） | 同步簡單、數學漂亮，但畫面與同步的挑戰太小 | 不採用 |
| 大老二 | 回合制，展示不了即時同步與渲染效能 | 不採用 |
| 2v2 對戰 | 偏競技，與這類產品的形態距離較遠 | 不採用 |

後註（2026-12-07）：Crash 與大老二當時是以「唯一一款作品」的標準被否決。改成平台後，它們正好補上捕魚機展示不到的能力：Crash 是大房間廣播，棋牌是隱藏資訊、事件溯源與斷線重連，所以列為後續候選。

### 3. 定主題

英文年度詞（太抽象）→ 台灣流行梗（時效短、外國讀者看不懂）→ 定案 **「2026 記憶體／SSD／顯卡漲價」**：
一看就懂、全球通用、直接呼應「AI 吃掉記憶體產能」的新聞（背景報導見 [references.md §6](docs/references.md)），而且「漲價」天然變成一條全房共用的行情。

### 4. 讓目標物好認

原本的目標物是 DDR4／DDR5，但兩者在畫面上分不出來。改成記憶卡／記憶體／SSD／翻新貨／顯示卡，
每一種輪廓都不同（小方塊切角、長條金手指、扁長條、閃爍的假貨、雙風扇大塊頭），見 [games/memory-rush/docs/art-direction.md](games/memory-rush/docs/art-direction.md)。

### 5. 規格代理

- **Claude Fable 5.2** 起草最需要嚴謹推理的部分：遊戲規則與 RTP 證明、同步規格、協定與 proto。
- 因用量取捨切換到 **Claude Opus 5.5**，補完治理與工程文件：本 README、憲法、工作守則、前後端規範、驗證金字塔、靜態檢查、素材方向、AI 分工、路線圖與設定檔草案。
- 原則：Fable 只留給「錯了最貴」的設計；有明確範本可循的文件交給較省的模型（見 [docs/ai-workflow.md](docs/ai-workflow.md)）。

### 6. 交給 Claude Code 實作

依 [games/memory-rush/docs/roadmap.md](games/memory-rush/docs/roadmap.md) 一天一個里程碑，一個 session 一個交付項，先寫失敗測試再寫實作，每項附驗證證據。

### 7. 素材

開發時才由 AI 生成，生成後依 [art-direction.md](games/memory-rush/docs/art-direction.md) 的自審清單逐項檢查；還沒換的部分先用程式繪製或 CSS 排版，遊戲照樣可玩、可測；第一批（場地、目標、砲台、特效）已換上，規格指定由程式繪製的子彈、圓環、灰煙與「?」角標見 art-direction §12。

### 8. 從單一專案改成平台 monorepo

- **決策**：repo 改名為中性的 realtime-arcade，搶記憶體移進 `games/memory-rush/`，`platform/` 先留空。
- **理由**：這類產品每月推多款新遊戲，作品要證明的是「能穩定量產」，不是只做出一款。憲法、CI、驗證金字塔、AI 流程只維護一份，每款遊戲直接沿用；各遊戲從第一個 commit 到可玩、到 v1 的天數放在同一張表上，看得出後續遊戲有沒有變快。
- **刻意不做**：只有一個使用者的能力不抽到 `platform/`（有兩個以上確定使用者的才抽，見 [ADR-0003](docs/adr/0003-platform-modules.md)）；proto 不拆，`memoryrush.v1` 原封保留。
- 決策、考慮過的選項與抽取規則見 [ADR-0001](docs/adr/0001-monorepo-platform.md)。

### 9. 多條 AI 工作線並行開發（2026-12-08 起）

- **做法**：先把計畫寫成交接包（分工、驗收條件、品質門檻、模型配置、自主決策規則），再由一條協調線開多條 Claude Code 工作線。每條線在自己的 worktree 與分支上工作，經 PR、CI 與獨立審查合併；只改自己擁有的路徑，共用檔只有協調線能改，沒有線能審自己的 PR。
- **人只做少數決定**：核准美術風格、試玩後核准上架、憲法修改、重寫既有的黃金重播，以及六類一定要停下來問的事（超支、刪除非臨時資料、真實金錢、資安、改寫歷史、aws-infra 的變更）；其餘由代理照書面規則決定並留紀錄。
- **照實記錄**：第一晚就有兩個 PR 在閘門生效前未經審查合併，事後補審都不通過；CI 的檢查在第一批 PR 上出了兩個問題（合併節點、證據表標題），修 CI 的 PR 自己的測試又被審查找出一個封閉性的缺口。之後還有：GitHub 端的錯誤讓 CI 停了 40 分鐘；協調線拿比 CI 寬鬆的本機檢查回報「L0 通過」，被 CI 打臉後補了對齊測試；治理合併後，協調線有一段時間沒照新的審查組合派審查。經過與修法都寫進紀錄與 lessons。
- 規劃、分工、模型配置、時間軸與遇到的問題見 [開發紀錄](docs/build-log.md)，每到一個里程碑更新。

### 階段紀錄

| 階段 | 遊戲 | 日期 | 做了什麼 | 用了哪些模型／代理 | 遇到的問題與 lessons | 證據 |
|---|---|---|---|---|---|---|
| 開發 | 搶記憶體 | 2026-12-05 | 照路線圖做完 D1–D6：sim、房間與配對、HTTPS API、落庫、Go 與 Python bot、PixiJS 前端（預測、回滾、驗牌）、行動版。AI 素材延後 | 主對話 Claude Opus 5.5（Claude Code，無人值守）；前端與 Playwright 規格交給一個 Opus 子代理 | L-001～L-007：憑記憶寫版本、正則改表格、序號重用、雜湊含私下欄位、`-0`、壓測失敗落在量測窗外、局末寫入已關的連線 | [docs/lessons.md](docs/lessons.md) |
| 驗證 | 搶記憶體 | 2026-12-05 | L0–L4 全套；三個沒看過實作過程的審查代理（模擬核心、執行期與資料庫、資安）各審一遍全部程式，「必須修」全部修掉並補上先紅後綠的測試，其餘列進路線圖「之後」；壓測與 lint 之後的改動再審一輪，「必須修」0 項、8 項建議全改，複核兩次後沒有新問題 | 審查代理三個：Opus 5.5、思考等級 high，指示沿用 [.claude/agents/](.claude/agents/)；第二輪一個（code + security 合併） | L-008～L-011：重試規則寫兩份、關機沒有總期限、配對可灌房、對照表上的測試不存在；L-013、L-014：lint 模式的格式檢查把本模組當成標準函式庫、一個已知原因的失敗遮住了 78 個 lint 問題；L-017：註解宣稱的安全性質（讀不到網站目錄外）沒有測試釘住 | [docs/verification.md](docs/verification.md)、[docs/lessons.md](docs/lessons.md) |
| 壓測 | 搶記憶體 | 2026-12-05 | L5 階梯壓測（bot 與伺服器同機）、CPU profile、`sim.Step` benchmark；壓測數字揭露房間漏掉的 tick 不會補回，改成房間只有一條時間軸、依排程補跑；壓測端改成照協定重試登入、修掉時間到之後 bot 卡住不回的問題 | 主對話 | L-006、L-012、L-015、L-016：壓測失敗落在量測窗外、漏掉的 tick 不補、資料庫一卡就量不到容量、協程有一條退出路徑沒回報 | [games/memory-rush/perf/results/](games/memory-rush/perf/results/)、本頁指標表 |
| 上線 | 三款 | 2026-12-11 起 | 經 `release.yml`、擁有者核准部署正式站：v1.0.0、v1.0.1（12-11）、v1.1.0（12-16，老虎機五款與大廳七格）、v1.1.1（12-17，大廳版面）、v1.1.2（12-17，老虎機自訂玩家種子、百家樂與 GM 的來源限制）、v1.1.3（12-18，三款的中獎、擊破與開牌演出） | 協調線開發布 PR，擁有者在 `prod` 環境核准 | 第一次因正式環境缺三個秘密參數失敗；打 tag 那一步一直被 repo 規則擋（GH013） | [CHANGELOG](CHANGELOG.md) |
| 平台化 | （平台） | 2026-12-07 | 改成遊戲平台 monorepo：搶記憶體與全部程式移入 `games/memory-rush/`、Go 模組改為 `github.com/MiskaWu/realtime-arcade`、根目錄單一 pnpm workspace、憲法新增第 13 條、ADR-0001；L0–L4 重跑 | 主對話 Claude Opus 5.5（Claude Code）；審查：`code-reviewer` 子代理 | README 第一行誤接了一段重複的階段紀錄文字（前一階段改表格時留下），重排時一併拿掉 | [docs/adr/0001-monorepo-platform.md](docs/adr/0001-monorepo-platform.md) |
| 多線並行 | （平台）、百家樂、老虎機 | 2026-12-08 起 | 依交接包的啟動順序開線：治理、地基、文件、設計、百家樂與老虎機規格、營運後台介面共 7 條線並行；開啟無人值守（伺服器端規則集加本機拒絕清單） | 協調線 Claude Opus 5.5（high）；各線用 Sonnet 5.5 或 Opus 5.5（各線配置見開發紀錄 §3，原則見 §4）；審查：每個 PR 派全新的本機子代理（審查 workflow 啟用前的退路；#3、#4 為合併後補審；組合應照 `scripts/review-plan.sh`，治理合併後漏派的幾個 PR 補審中，見開發紀錄 7.11） | L-018～L-024：CI 把合成的合併節點當成 PR 的 commit、照規定貼的證據表必紅、腳本測試在 git hook 裡不封閉、本機 workflow 檢查比 CI 寬、必要檢查只看名稱與結論、workflow 沒寫 shell 時不帶 pipefail、stderr 混進要解析的輸出；PR #3、#4 在閘門生效前合併；commit 帶到個人信箱；衝突的 PR 開新分支取代 | [docs/build-log.md](docs/build-log.md) |

## 路線圖

1. **搶記憶體** D1–D7（[games/memory-rush/docs/roadmap.md](games/memory-rush/docs/roadmap.md)）：D1–D5 完成，D6、D7 部分完成。
2. **百家樂**（第二款）與**老虎機**（第三款）：已以試營運上正式站；兩款以上都要的能力依 [ADR-0003](docs/adr/0003-platform-modules.md) 抽到 `platform/`。老虎機共用一個引擎，新款式只加一份款式資料，目前五款。
3. **補門檻**：三款補齊上面「門檻進度」的項目後才拿掉「試營運」（[憲法](CONSTITUTION.md)第 14 條）。

部署在自架主機的正式站與預備站（[deploy/README.md](deploy/README.md)）；EKS 平行驗證有 [Helm 套件](deploy/helm/README.md)。

## 無金流聲明

本作品為純積分遊戲：沒有儲值、兌換、廣告變現或任何形式的金流，籌碼與分數沒有任何現實價值。
素材不使用真實品牌名稱、商標或真實人物。這兩點寫在 [CONSTITUTION.md](CONSTITUTION.md) 第 12 條，並有機器檢查。

## 目錄導覽

```text
README.md              你正在讀的這份
CONSTITUTION.md        不可違反的原則與強制手段
AGENTS.md              給任何程式代理的工作守則
CLAUDE.md              Claude Code 專屬設定說明
Makefile               全部指令（遊戲相關目標預設 GAME=memory-rush）
go.mod                 單一 Go module
package.json           單一 pnpm workspace（成員 games/*/web）
proto/memoryrush/v1/   搶記憶體協定
gen/go/                全部 proto 的 Go 產生碼
platform/              共用模組：session、ledger、opsmetrics、gm（見 ADR-0003）
games/
  memory-rush/
    docs/              規則、同步、協定規格（spec/）、美術方向、路線圖
    cmd/ internal/     Go 伺服器、bot、重播工具
    web/               H5 前端（TS + Vite + PixiJS）
    shared/            Go 與前端共用的資料與測試向量
    bots/python/       Python bot
    db/                資料庫遷移與查詢
    testdata/golden/   黃金重播
    perf/              壓測結果與 EXPLAIN
scripts/               repo 層腳本
docs/
  adr/                 架構決策紀錄
  references.md        版本與外部事實來源
  frontend.md          H5 前端規範
  backend.md           Go 後端規範
  verification.md      驗證金字塔 L0–L6
  static-analysis.md   靜態檢查與豁免政策
  lessons.md           錯誤 → 規則：流程與範本
  lessons/             教訓條目，一條一檔（L-001.md…）
  ai-workflow.md       模型與思考等級分工
  build-log.md         開發紀錄：多條 AI 工作線怎麼規劃、怎麼做
.claude/               settings、hooks、skills、agents
.github/workflows/     CI
```
