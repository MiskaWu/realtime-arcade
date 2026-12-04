# 路線圖（7 天）

每天一個里程碑；每個里程碑拆成數個交付項，一個交付項對應一個 Claude Code session（[CLAUDE.md](../CLAUDE.md)）。
驗收一律以指令與輸出為準（憲法第 7 條）。模型分工見 [ai-workflow.md](ai-workflow.md)。

**D3 止損線：本機 4 個瀏覽器視窗 + bot 能完整打完一局。** D3 結束時沒達到，就砍掉 D6 的加分項（驗牌二級、Python bot、AI 素材），把時間全部補給 D3–D5。

## D1　骨架、工具鏈、sim 地基

| 交付項 | 驗收 |
|---|---|
| Go 模組、`web/` Vite 專案、Makefile、lefthook、CI（L0 job） | `make setup && make verify-l0` 通過；CI 綠 |
| 查證 references §6 未查證項中 D1 能驗的（golangci 設定鍵、buf 外掛、`go list -m -versions`） | `golangci-lint config verify`、`buf generate` 成功；references 更新 |
| `make proto` 產出 Go／TS／Python | `make gen-check` 無差異 |
| sim：PRF、`uniform`、三角表（`go generate`）、路徑檔、子彈 fold、帳本型別 | `make verify-l1`；共用向量 `shared/testdata/*_vectors.json` Go 與 Vitest 都過 |
| 實測 `context: fork` 審查是否看不到主對話（references §6 第 7 項） | 結果寫回 references |

## D2　sim 完成 + 黃金重播

| 交付項 | 驗收 |
|---|---|
| 生成排程、開火驗證、命中掃掠、擲骰、翻新貨、到期退還 | L1 守恆／非負／RTP 窮舉／行情獨立全過 |
| 行情（基礎曲線、事件、clamp） | 行情向量 Go = TS |
| 狀態雜湊（Go + TS）、`Step` 零配置 | `TestStepAllocs`、雜湊向量 |
| `cmd/replay`、5 個黃金重播 | `make verify-l2` |
| 前端：PixiJS 場景 + 占位幾何，以本機 sim 重播檔離線播放 | 開 `web` 看到目標依路徑游動 |

## D3　連線可玩（止損線）

| 交付項 | 驗收 |
|---|---|
| `room` actor、20 Hz 迴圈、WebSocket 讀寫 goroutine、背壓 | L3：4 bot 打完一局、慢用戶端 4008 |
| `match`（3 秒湊人、bot 補位）、`api`（guest 登入、join） | L3 配對情境 |
| `cmd/bot`（無頭用戶端，走真實 WebSocket） | `make bots N=3` |
| 前端 net（編解碼、時鐘同步）、state（套用事件、鏡像）、view（渲染時間軸）、HUD 基本版 | **本機 4 視窗 + bot 打完一局，`desyncCount() == 0`**；錄一段畫面 |

## D4　手感與公平

| 交付項 | 驗收 |
|---|---|
| 自己子彈的預測、時間扭曲收斂、回滾 | L4 `fire-predict`、`reject-rollback` |
| 斷線重連、快照恢復 | L3 重連情境、L4 `reconnect` |
| 惡意輸入情境 | L3 惡意 bot 全數被拒 |
| 結算畫面、一級驗牌（TS 重算） | L4 `verify-seed` |
| test hook、Playwright 四頁同房 | `make verify-l4` |

## D5　資料庫、觀測、壓測

| 交付項 | 驗收 |
|---|---|
| goose 遷移、sqlc、非同步落庫、每日排行榜 | L3 落庫情境；`EXPLAIN (ANALYZE, BUFFERS)` 存 `perf/explain/` |
| Prometheus 指標、管理埠、優雅關機 | L3 公開埠 404、關機情境、指標基數檢查 |
| L5 壓測腳本與結果檔 | `perf/results/*.json`；`make perf-report` 更新 README 指標表 |
| 依 profile 做一輪最佳化 | `perf-analyst` 結論 + 前後 benchstat |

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
| Fable 待辦複核（依剩餘用量，可延到「之後」） | [fable-queue.md](fable-queue.md) 每項移到「已處理」並附結論 |

## 之後

- **部署**：Fly.io 東京（`nrt`），單機 + Managed Postgres；kill timeout ≥ 優雅關機期限（[backend.md](backend.md) §8）；啟用 L6 冒煙；CI 加部署 job；`main` 分支保護。
- 玩家 nonce 混入種子（補足承諾－揭露的缺口，[game-rules.md](spec/game-rules.md) §12）。
- 快照最佳化：平時只送雜湊（[protocol.md](spec/protocol.md) §7）。
- 多實例：房間黏著路由、配對服務化。
- bot 接手斷線座位、觀戰。
