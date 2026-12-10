# 路線圖（7 天）

每天一個里程碑；每個里程碑拆成數個交付項，一個交付項對應一個 Claude Code session（[CLAUDE.md](../../../CLAUDE.md)）。
驗收一律以指令與輸出為準（憲法第 7 條）。模型分工見 [ai-workflow.md](../../../docs/ai-workflow.md)。

**D3 止損線：本機 4 個瀏覽器視窗 + bot 能完整打完一局。** D3 結束時沒達到，就砍掉 D6 的加分項（驗牌二級、Python bot、AI 素材），把時間全部補給 D3–D5。

## D1　骨架、工具鏈、sim 地基

| 交付項 | 驗收 |
|---|---|
| Go 模組（`github.com/MiskaWu/realtime-arcade`）、根目錄 pnpm workspace 與 `games/memory-rush/web/` Vite 專案、Makefile、lefthook、CI（L0 job） | `make setup && make verify-l0` 通過；GitHub 設 `CI_ENABLED=true` 後 CI 綠 |
| 查證 references §6 未查證項中 D1 能驗的（golangci 設定鍵、buf 外掛、`go list -m -versions`） | `golangci-lint config verify`、`buf generate` 成功；references 更新 |
| `make proto` 產出 Go／TS／Python | `make gen-check` 無差異 |
| sim：PRF、`uniform`、三角表（`go generate`）、路徑檔、子彈 fold、帳本型別 | `make verify-l1`；共用向量 `games/memory-rush/shared/testdata/*_vectors.json` Go 與 Vitest 都過 |
| 實測 `context: fork` 審查是否看不到主對話（references §6 第 7 項） | 結果寫回 references |

## D2　sim 完成 + 黃金重播

| 交付項 | 驗收 |
|---|---|
| 生成排程、開火驗證、命中掃掠、擲骰、翻新貨、到期退還 | L1 守恆／非負／RTP 窮舉／行情獨立全過 |
| 行情（基礎曲線、事件、clamp） | 行情向量 Go = TS |
| 狀態雜湊（Go + TS）、`Step` 零配置 | `TestStepAllocs`、雜湊向量 |
| `games/memory-rush/cmd/replay`、5 個黃金重播 | `make verify-l2` |
| 前端：PixiJS 場景 + 占位幾何，以本機 sim 重播檔離線播放 | 開 `web` 看到目標依路徑游動 |

## D3　連線可玩（止損線）

| 交付項 | 驗收 |
|---|---|
| `room` actor、20 Hz 迴圈、WebSocket 讀寫 goroutine、背壓 | L3：4 bot 打完一局、慢用戶端 4008 |
| `match`（3 秒湊人、bot 補位）、`api`（guest 登入、join） | L3 配對情境 |
| `games/memory-rush/cmd/bot`（無頭用戶端，走真實 WebSocket） | `make bots N=3` |
| 前端 net（編解碼、時鐘同步）、state（套用事件、鏡像）、view（渲染時間軸）、HUD 基本版 | **本機 4 視窗 + bot 打完一局，`desyncCount() == 0`**；錄一段畫面 |

## D4　手感與公平

| 交付項 | 驗收 |
|---|---|
| 自己子彈的預測、時間扭曲收斂、回滾 | L4 `fire-predict`、`reject-rollback` |
| 斷線重連、快照恢復 | L3 重連情境、L4 `reconnect` |
| 惡意輸入情境 | L3 惡意 bot 全數被拒 |
| 結算畫面、一級驗牌（TS 重算） | L4 `verify-seed` |
| 按住連射、冷卻中補開一發、結算動作列靠右（2026-12-09 擁有者試玩後，[驗收條件](../../../docs/acceptance/m-hold-to-fire.md)、[後續修正](../../../docs/acceptance/m-hold-to-fire-fixes.md)） | Vitest `trigger.test.ts`；L4 `hold-fire`、`verify-seed` |
| test hook、Playwright 四頁同房 | `make verify-l4` |

## D5　資料庫、觀測、壓測

| 交付項 | 驗收 |
|---|---|
| goose 遷移、sqlc、非同步落庫、每日排行榜 | L3 落庫情境；`EXPLAIN (ANALYZE, BUFFERS)` 存 `games/memory-rush/perf/explain/` |
| Prometheus 指標、管理埠、優雅關機 | L3 公開埠 404、關機情境、指標基數檢查 |
| L5 壓測腳本與結果檔 | `games/memory-rush/perf/results/*.json`；`make perf-report` 更新 README 指標表 |
| 依 profile 做一輪最佳化 | `perf-analyst` 結論 + 前後 benchstat |
| 營運統計端點 arcadeops v1：統計監聽埠、逐次命中與逐顆退款落庫、重複結算與帳本對帳 | [m-arcadeops-stats](../../../docs/acceptance/m-arcadeops-stats.md) T1–T12；366 天 `BUCKET_ALL` 的查詢耗時待 L5 量（裁決 M-01 第 6 點 (e)） |

## D6　加分項（可砍，依序）

| 交付項 | 驗收 |
|---|---|
| AI 生成素材並自審、換掉占位 | `/asset-review` 全過；L4 截圖更新 |
| 行動版與無障礙（觸控、reduced motion、轉向提示） | L4 `mobile` |
| Python bot | `make bot-py` |
| 驗牌二級（sim 編 WebAssembly） | 瀏覽器重跑一局，每秒雜湊一致 |

## D7　收尾

| 交付項 | 驗收 |
|---|---|
| 手感參數調校，寫回 netcode §13 | 參數表更新 |
| README：階段紀錄、指標表、截圖、demo 影片 | `make verify` 全綠；`scripts/check-metrics-table.sh` 通過 |
| 全量獨立審查（code + security） | 「必須修」為零 |
| Fable 待辦複核（依剩餘用量，可延到「之後」） | [fable-queue.md](../../../docs/fable-queue.md) 每項移到「已處理」並附結論 |

## 之後

- **部署**：Fly.io 東京（`nrt`），單機 + Managed Postgres；kill timeout ≥ 優雅關機期限（[backend.md](../../../docs/backend.md) §8）；啟用 L6 冒煙；CI 加部署 job；`main` 分支保護。
- 玩家 nonce 混入種子（補足承諾－揭露的缺口，[game-rules.md](spec/game-rules.md) §12）。
- 快照最佳化：平時只送雜湊（[protocol.md](spec/protocol.md) §7）。
- 多實例：房間黏著路由、配對服務化。
- bot 接手斷線座位、觀戰。
- D6 剩下的 AI 素材：第一批（目標五種、砲台、砲管與火光、碎屑、火花、金幣、背景、Boss 警告條、標題底板）2026-12-10 換上；HUD 底板、押注鈕、新聞跑馬燈底條、結算獎牌、圖示（[art-direction.md](art-direction.md) §9 的 A14–A16、A18、A20）還沒做，在有 easel 的 Claude Code 終端機照 §9–§11 生成並 `/asset-review`。
- 用戶端錯誤回報端點 `POST /v1/client-errors`（[frontend.md](../../../docs/frontend.md) §9：v1 只在本地計數）。
- 前端 FPS 量測：Playwright + CDP 量 150 物件場景 60 秒的 FPS p5、長任務數、JS heap 成長（README 指標表「前端 FPS」列）。無頭瀏覽器的 FPS 不代表中階手機，要有實機或固定的模擬條件才有意義。
- 壓測結果的自動基準比較（同一台固定機器上跑，才有可比性）。
- 分機壓測：改為只採用專案租用的雲端機器量測（憲法第 8 條）。bot 與伺服器放在不同機器（或限制 bot 與資料庫的 CPU）才量得到伺服器本身的房數上限；結果檔要記下兩台的雲端機型。
- 手感參數調校（D7 第一項）：在加延遲（例如 CDP 模擬 80／150 ms RTT 與 1% 掉包）與實機上試玩，調整渲染延遲、預測收斂時間、ack 逾時，寫回 [netcode.md](spec/netcode.md) §13。需要真人判斷，無人值守期間沒做。
- README 的示範影片：整局錄影約十幾 MB，不放進 git；公開時以 release 附件或 PR 附件上傳後在 README 連結。
- `mr_ws_write_timeout_total` 目前把任何寫入錯誤都算成逾時（2026-12-05 審查）。本機記憶體網路上，斷線都由讀取端先發現，寫不出能先失敗的測試；真實網路上連線被重置（RST）時才會誤計。要改成只在寫入期限到期時計數，先在 L5 或真實網路上重現。
- 以下五項是 2026-12-05 審查的低風險項目，上線前處理：
  - `Ping` 的每秒 10 則上限（[protocol.md](spec/protocol.md) §5）沒有單獨執行：伺服器對 `Fire` 與 `Ping` 共用每秒 30 則的權杖桶，只送 `Ping` 的連線每秒能送到 30 則。
  - 訪客登入的限流以完整 IP 為鍵：IPv6 用戶在自己的 /64 內換位址就能繞過；表滿 1 萬筆後每次新增都整表掃一次，大量來源位址時是平方成本。改成 IPv6 取 /64 為鍵、清理改為定期批次。
  - 局終前斷線、到房間關閉後才重連的玩家收到 4005 回大廳，看不到這一局的結算（結果已落庫，重播可讀）。可在大廳補顯示上一局結果。
  - 落庫器（`store.Writer`）對永久錯誤也照樣重試到 4 次，例如玩家編號格式不合法（2026-12-05 第二輪審查順帶觀察）。主鍵衝突已單獨辨認；其餘可依 PostgreSQL 錯誤類別區分「重試也不會好」的錯誤，直接記錄並放棄。
  - `games/memory-rush/internal/sim` 的查表（`rules.Kinds`、`MarketDrift`、`geom.Paths` 等）是套件層級的 `var`：Go 沒有常數陣列，憲法第 2 條的「零全域可變狀態」目前靠審查維持。可改成回傳值的函式，或用 `gochecknoglobals` 加白名單擋新增的全域變數。
- 按 IP 限制同時佔用的房間數：同一個 IP 每分鐘可換 10 個訪客帳號，每個帳號各佔一間有人連線的房（lessons L-010 的缺口）。上線前依實際流量決定上限。來源 IP 在代理後面時只採信 edge-caddy 覆寫的 `X-Real-IP`（[backend.md](../../../docs/backend.md) §3 的 `MR_TRUSTED_PROXIES`），這個限制可以沿用同一個來源位址。
