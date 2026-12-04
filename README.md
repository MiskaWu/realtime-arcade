# 搶記憶體（Memory Rush）

> 2026 年，AI 伺服器把記憶體產能吃光：記憶卡、記憶體、SSD、顯示卡全面漲價。
> 四個人搶同一批貨，行情每 50 毫秒跳一次。90 秒後，誰手上的庫存最值錢？

四人同房、捕魚機式射擊的 H5 即時對戰遊戲。伺服器權威 20 Hz 確定性模擬、Protobuf over WebSocket、
開局承諾種子、局終公開，玩家可以按「我要驗牌」自己重算每一筆擲骰與行情。**純積分，無任何金流。**

這是應徵「遊戲工程師」職缺的作品集：用一個從零開始的專案，示範高併發遊戲伺服器、狀態同步、H5 前端效能、
資料庫設計，以及把 AI 放進開發流程而不讓品質失控的做法。

> 狀態：**規格階段**。本 repo 目前只有規格、治理文件與設定檔草案；程式碼依 [docs/roadmap.md](docs/roadmap.md) 逐日實作。
> 表格裡的 TBD 都是「還沒量」，不是「忘了寫」。

---

## 目錄

1. [賣點](#賣點)
2. [玩法](#玩法)
3. [架構](#架構)
4. [技術選型與理由](#技術選型與理由)
5. [同步與防作弊](#同步與防作弊)
6. [高併發設計與指標](#高併發設計與指標)
7. [驗證金字塔](#驗證金字塔)
8. [AI 開發流程](#ai-開發流程)
9. [靜態檢查](#靜態檢查)
10. [本地執行](#本地執行)
11. [這個專案是怎麼做出來的](#這個專案是怎麼做出來的)
12. [路線圖](#路線圖)
13. [無金流聲明](#無金流聲明)
14. [目錄導覽](#目錄導覽)

---

## 賣點

| 給誰看 | 看什麼 |
|---|---|
| 玩家 | 一看就懂的時事梗：顯示卡是 100 倍 Boss、「翻新貨」標示 30 倍但可能是假的、全房共用的漲價行情決定最後排名。 |
| 營運 | 魚機核心循環（押注 → 射擊 → 擲骰 → 派彩）＋ 每局不同的行情事件，RTP 以數學證明固定在 96%，與玩家策略無關。 |
| 工程 | 伺服器權威、確定性模擬、只送「原因」不送「位置」的同步設計、可重播、可驗牌、每一條原則都有機器強制手段。 |

## 玩法

1. 按「開始」→ 3 秒內湊滿 4 人，不足由 bot 補位（bot 沒有任何特權，規則與驗證和真人相同）。
2. 每人 1000 籌碼，押注 1／2／5，拖曳瞄準、點擊射擊，每秒最多 5 發。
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

完整數值、狀態機與數學論證見 [docs/spec/game-rules.md](docs/spec/game-rules.md)。

## 架構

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
- 協定與訊息見 [docs/spec/protocol.md](docs/spec/protocol.md) 與 [proto/memoryrush/v1/](proto/memoryrush/v1/)。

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

## 同步與防作弊

摘要（細節在 [docs/spec/netcode.md](docs/spec/netcode.md)）：

- **只送原因不送位置**：目標只送 `Spawned{path_id, spawn_tick}`、子彈只送 `BulletFired{angle, fire_tick}`，位置是雙方都會算的純函式。頻寬與場上物件數無關。
- **延遲渲染時間軸**：畫面落後估計伺服器時間 D tick（2–6，自適應），命中特效與子彈消失對得準。
- **只預測自己的子彈**：開火立即出膛，以「時間扭曲」在 400 ms 內收斂到權威時間軸；被拒就回滾。
- **每秒一次狀態雜湊**：FNV-1a 64，Go 與 TS 共用測試向量；不符時以快照自我修復並計數。
- **防作弊**：協定裡沒有「我打中了」這種訊息；冷卻、押注、角度、序號全在伺服器以伺服器 tick 驗證；翻新貨真假與未來行情在揭露前不存在於任何下行資料。
- **我要驗牌**：開局下發 `sha256(seed)`，局終公開 `seed`，前端逐項重算生成、擲骰、真假、行情、分數（[game-rules.md §12](docs/spec/game-rules.md)）。誠實聲明：承諾只證明局中沒換種子，不證明種子沒被事先挑過。

## 高併發設計與指標

設計重點（細節在 [docs/backend.md](docs/backend.md)）：

- 每房一個 goroutine 擁有全部房間狀態，無鎖；連線讀寫各一個 goroutine，以有界 channel 溝通。
- 每 tick 只編碼一次 `Frame`，全房共用同一份位元組。
- 慢用戶端不丟幀，佇列滿就踢掉讓它以快照重連（背壓有上界、記憶體有上界）。
- 落庫走非同步有界佇列，DB 慢不會拖慢 tick。
- `sim.Step` 穩態零配置（以 `testing.AllocsPerRun` 鎖定）。

**指標表**（依憲法第 8 條：每個數字都要有量測環境；此表由 `make perf-report` 從 `perf/results/*.json` 產生，未量測一律 TBD）

| 指標 | 目標 | 實測 | 環境 |
|---|---|---|---|
| 單機同時房間數（tick p99 < 10 ms） | TBD | TBD | TBD |
| 單機同時 WebSocket 連線數 | TBD | TBD | TBD |
| `sim.Step` 耗時（典型負載） | TBD | TBD | TBD |
| `sim.Step` 每次配置數 | 0 | TBD | TBD |
| tick 抖動 p99 | TBD | TBD | TBD |
| 每用戶端下行頻寬 | 估計 ≈ 4.2 KB/s（[protocol.md §7](docs/spec/protocol.md)） | TBD | TBD |
| 每房記憶體 | TBD | TBD | TBD |
| 落庫延遲 p99 | TBD | TBD | TBD |
| 前端 FPS（中階手機，150 物件） | 60 | TBD | TBD |
| 首次載入 JS gzip 大小 | TBD | TBD | TBD |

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

這個專案假設大部分程式碼由 AI 代理撰寫，所以重點不是「AI 寫得多快」，而是**怎麼讓錯誤跑不出去**：

| 機制 | 做什麼 | 檔案 |
|---|---|---|
| 憲法 | 12 條不可違反的原則，每條都附「如何被機器強制」；沒有強制手段的不寫進憲法 | [CONSTITUTION.md](CONSTITUTION.md) |
| 工作守則 | 指令、目錄地圖、完成定義 | [AGENTS.md](AGENTS.md)、[CLAUDE.md](CLAUDE.md) |
| Hooks | 編輯後自動格式化與型別檢查；收工前強制 `make verify-fast`；產生碼與黃金檔禁止直接編輯 | [.claude/settings.json](.claude/settings.json) |
| 技能 | `/verify-pyramid`、`/review-independent`、`/lesson` 等固定流程 | [.claude/skills/](.claude/skills/) |
| 獨立代理 | 審查、驗證、效能、資安、素材，各自限定工具與模型；審查者看不到實作過程 | [.claude/agents/](.claude/agents/) |
| 模型分工 | 依工作風險指定模型與思考等級，預設偏省 | [docs/ai-workflow.md](docs/ai-workflow.md) |
| 錯誤→規則 | 每類 bug 記錄並盡量補成 lint／測試／CI | [docs/lessons.md](docs/lessons.md) |

## 靜態檢查

Go：gofumpt、golangci-lint v2（含 depguard 強制 `sim` 純度與模組邊界、errorlint、forbidigo、sloglint 等）、staticcheck、govulncheck、`go vet`。
TypeScript：`tsc --strict`、typescript-eslint `strictTypeChecked`、dependency-cruiser、knip、Prettier。
協定：`buf lint`、`buf breaking`、產生碼漂移。全清單與豁免政策見 [docs/static-analysis.md](docs/static-analysis.md)。

## 本地執行

> 規劃中，D1 之後才可用。指令定義在 [Makefile](Makefile)。

```bash
make setup        # 安裝工具鏈與依賴
make dev          # 啟動 postgres（docker compose）+ server + web（Vite）
make bots N=3     # 開 3 個無頭 bot 進同一房
make verify       # L0–L4 全跑
make bot-py       # Python bot 跨語言冒煙
```

開四個瀏覽器分頁到 `http://localhost:5173` 即可同房對戰。

## 這個專案是怎麼做出來的

依時間序記錄。每一步誰做、用什麼模型、做了什麼取捨，都寫出來——這本身就是「AI 導入開發流程」的示範。

### 1. 研究：從招募方的角度讀職缺

研究代理先從招募方的角度整理：目標公司營收主力是海外 H5 魚機與老虎機授權，所以 JD 裡的「高併發」「H5 前端效能」「狀態同步」「Protobuf」不是泛稱，而是對應到真實產品形態。
結論：作品要能直接對上「多人同房、伺服器權威、H5、可營運的數學模型」。（研究結論未在本階段重新查證，見 [references.md §6](docs/references.md)。）

### 2. 選玩法

比較四個候選：

| 候選 | 對上 JD 的程度 | 結論 |
|---|---|---|
| 捕魚機式多人射擊 | 高併發、即時同步、H5 渲染壓力、RTP 數學全部都有 | **採用** |
| Crash（爆點） | 同步簡單、數學漂亮，但畫面與同步的挑戰太小 | 不採用 |
| 大老二 | 回合制，展示不了即時同步與渲染效能 | 不採用 |
| 2v2 對戰 | 偏競技，與公司產品線距離較遠 | 不採用 |

### 3. 定主題

英文年度詞（太抽象）→ 台灣流行梗（時效短、外國面試官看不懂）→ 定案 **「2026 記憶體／SSD／顯卡漲價」**：
一看就懂、全球通用、直接呼應「AI 吃掉記憶體產能」的新聞（背景報導見 [references.md §6](docs/references.md)），而且「漲價」天然變成一條全房共用的行情。

### 4. 讓目標物好認

原本的目標物是 DDR4／DDR5，但兩者在畫面上分不出來。改成記憶卡／記憶體／SSD／翻新貨／顯示卡，
每一種輪廓都不同（小方塊切角、長條金手指、扁長條、閃爍的假貨、雙風扇大塊頭），見 [docs/art-direction.md](docs/art-direction.md)。

### 5. 規格代理

- **Claude Fable 5.2** 起草最需要嚴謹推理的部分：遊戲規則與 RTP 證明、同步規格、協定與 proto。
- 因用量取捨切換到 **Claude Opus 5.5**，補完治理與工程文件：本 README、憲法、工作守則、前後端規範、驗證金字塔、靜態檢查、素材方向、AI 分工、路線圖與設定檔草案。
- 原則：Fable 只留給「錯了最貴」的設計；有明確範本可循的文件交給較省的模型（見 [docs/ai-workflow.md](docs/ai-workflow.md)）。

### 6. 交給 Claude Code 實作

依 [docs/roadmap.md](docs/roadmap.md) 一天一個里程碑，一個 session 一個交付項，先寫失敗測試再寫實作，每項附驗證證據。

### 7. 素材

開發時才由 AI 生成，生成後依 [art-direction.md](docs/art-direction.md) 的自審清單逐項檢查；素材完成前用程式繪製的幾何占位，遊戲照樣可玩、可測。

### 階段紀錄（待填）

| 階段 | 日期 | 做了什麼 | 用了哪些模型／代理 | 遇到的問題與 lessons | 證據 |
|---|---|---|---|---|---|
| 開發 | TBD | TBD | TBD | TBD | TBD |
| 驗證 | TBD | TBD | TBD | TBD | TBD |
| 壓測 | TBD | TBD | TBD | TBD | TBD |
| 上線 | TBD | TBD | TBD | TBD | TBD |

## 路線圖

7 天里程碑，D3 止損線是「本機 4 視窗 + bot 可玩」。部署（Fly.io 東京）列為之後。詳見 [docs/roadmap.md](docs/roadmap.md)。

## 無金流聲明

本作品為純積分遊戲：沒有儲值、兌換、廣告變現或任何形式的金流，籌碼與分數沒有任何現實價值。
素材不使用真實品牌名稱、商標或真實人物。這兩點寫在 [CONSTITUTION.md](CONSTITUTION.md) 第 12 條，並有機器檢查。

## 目錄導覽

```text
README.md            你正在讀的這份
CONSTITUTION.md      不可違反的原則與強制手段
AGENTS.md            給任何程式代理的工作守則
CLAUDE.md            Claude Code 專屬設定說明
.claude/             settings、hooks、skills、agents
docs/
  spec/              遊戲規則、同步、協定（規格的唯一來源）
  references.md      版本與外部事實來源
  frontend.md        H5 前端規範
  backend.md         Go 後端規範
  verification.md    驗證金字塔 L0–L6
  static-analysis.md 靜態檢查與豁免政策
  lessons.md         錯誤 → 規則紀錄
  art-direction.md   美術方向與素材規格
  ai-workflow.md     模型與思考等級分工
  roadmap.md         7 天里程碑
proto/               Protobuf 定義
cmd/ internal/       Go 伺服器（實作中）
web/                 H5 前端（實作中）
bots/python/         Python bot（實作中）
db/migrations/       資料庫遷移（實作中）
```
