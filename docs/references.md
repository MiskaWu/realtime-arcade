# 版本與來源總表

> 查證日：2026-12-05（台灣）。本檔是全專案「版本號與外部事實」的唯一來源；其他文件只連到這裡，不重抄版本號。
> 升級任何工具時先改本檔，再改設定檔（見 [CONSTITUTION.md](../CONSTITUTION.md) 第 9 條）。

查證方式代號：

- **R** = 直接查套件登錄（npm registry / PyPI 的 `latest` 與發佈時間）
- **D** = 讀官方文件或官方發佈頁
- **P** = 只在 pkg.go.dev 版本頁看到，頁面同時顯示「非此模組最新版」警示，視為**部分查證**，D1 以 `go list -m -versions` 再確認
- **X** = 未查證（見 §6）

## 1. 後端（Go）

| 項目 | 採用版本 | 發佈日 | 查證 | 來源 |
|---|---|---|---|---|
| Go | 1.27.4 | 2026-11-10 | D | <https://go.dev/doc/devel/release> |
| golangci-lint | v2.15.0 | 2026-10-16 | D | <https://golangci-lint.run/docs/product/changelog/>（v2.13.0 起支援 go1.27） |
| github.com/coder/websocket | v1.8.15 | 06-15（頁面未標年，pkg.go.dev 標 2026） | D | <https://github.com/coder/websocket/releases> |
| github.com/jackc/pgx/v5 | v5.13.0 | 2026-11-11 | P | <https://pkg.go.dev/github.com/jackc/pgx/v5>（README：支援 Go 1.25+、PostgreSQL 14+） |
| sqlc | v1.31.1 | 2026-04-22 | D | <https://github.com/sqlc-dev/sqlc/releases> |
| goose（遷移） | v3.29.0 | 10-11 | D | <https://github.com/pressly/goose/releases>（v3.28.0 起最低 Go 1.26） |
| gofumpt | v0.12.0 | 2026-09-07 | P | <https://pkg.go.dev/mvdan.cc/gofumpt> |
| staticcheck（honnef.co/go/tools） | v0.8.2 | 2026-10-12 | P | <https://pkg.go.dev/honnef.co/go/tools/cmd/staticcheck> |
| govulncheck（golang.org/x/vuln） | v1.10.0 | 2026-11-17 | P | <https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck> |
| PostgreSQL | 18.x（18.7） | — | D | <https://www.postgresql.org/support/versioning/>（19.0 於 2026-11-19 才發佈，本專案先用 18） |

### Go 1.27 中本專案直接依賴的事實（來源：<https://go.dev/doc/go1.27>）

- `goroutineleak` profile 已正式可用（1.26 為實驗），端點 `/debug/pprof/goroutineleak`；`goroutineleakprofile` 實驗旗標已刪除。偵測以可達性為基礎，經由全域變數可達的阻塞可能漏報。
- `testing/synctest` 新增 `Sleep`（= `time.Sleep` + `synctest.Wait`）。
- `net/http/httptest.NewTestServer(t, handler)`：預設使用記憶體內網路，官方文件註明適用於 `testing/synctest`。
- `asynctimerchan` 已移除：`time` 建立的 channel 一律無緩衝。
- `encoding/json` 改由 v2 實作支撐，預設拒絕無效 UTF-8 與重複鍵。
- `go vet` 的 printf 檢查會抓「以 `%w` 包裝指向 error 型別的指標」。
- 語言：支援泛型方法。

### `testing/synctest` 的限制（來源：<https://pkg.go.dev/testing/synctest>）

- 互斥鎖、真實網路 I/O、系統呼叫**不算**「持久阻塞」，會讓 bubble 無法前進假時鐘。
- bubble 內不可呼叫 `T.Run`、`T.Parallel`、`T.Deadline`。
- 假時鐘從 2000-01-01 00:00 UTC 起算。

## 2. 前端（H5）

| 項目 | 採用版本 | 發佈日 | 查證 | 來源／備註 |
|---|---|---|---|---|
| Node.js | 24 LTS（v24.23.0 “Krypton”） | — | D | <https://nodejs.org/en/about/previous-releases>（最新 LTS 為 v26.14.0 “Lithium”；取 24 求穩） |
| pnpm | 12.26.0 | — | R | npm registry |
| TypeScript（原生版，`tsc`） | 7.0.2 | 2026-07-08 | R + D | <https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/> |
| TypeScript（JS 版，供 lint 用 API） | 6.0.x（`@typescript/typescript6` 6.0.2，指令 `tsc6`） | — | R + D | 同上；7.0 不含編譯器 API |
| typescript-eslint | 8.74.0 | 2026-11-23 | R + D | 支援 TypeScript `>=4.8.4 <6.1.0`、ESLint `^8.57 \|\| ^9 \|\| ^10`：<https://typescript-eslint.io/users/dependency-versions> |
| ESLint | 10.16.0 | 2026-11-27 | R | npm registry |
| Prettier | 3.10.2 | 2026-12-03 | R | npm registry（替代：Biome 2.6.10） |
| Vite | 8.4.1 | 2026-12-02 | R | npm registry；Vite 8 改用 Rolldown：<https://vite.dev/blog/announcing-vite8> |
| PixiJS | 8.23.0 | 2026-11-11 | R | npm registry（GitHub 發佈頁查到 8.22.0，2026-10-01） |
| @bufbuild/protobuf、protoc-gen-es | 2.17.0 | 2026-11-05 | R | npm registry |
| Vitest | 5.1.2 | 2026-11-25 | R | 需 Node `^22.12 \|\| ^24 \|\| >=26` |
| @playwright/test | 1.65.2 | 2026-12-01 | R | npm registry |
| dependency-cruiser | 18.9.0 | 2026-11-22 | R | npm registry |
| fast-check | 4.11.0 | — | R | npm registry |
| knip | 6.51.1 | — | R | npm registry |
| @noble/hashes | 2.4.0 | — | R | npm registry（驗牌用同步 SHA-256） |
| @assetpack/core | 1.7.0 | — | R | npm registry（圖集打包） |

### PixiJS v8 效能事實（來源：<https://pixijs.com/8.x/guides/concepts/performance-tips>）

- 精靈可跨最多 16 張貼圖合批（依硬體）；不同 blend mode 或物件類型交錯會打斷批次。
- 以 spritesheet 減少貼圖總數；`@0.5x` 後綴的半解析度圖集會被自動放大。
- `Graphics` 不頻繁改動時最快；約 100 點以下會合批；數百個複雜 `Graphics` 應改成貼圖精靈。
- 文字每次變更都會重畫並重新上傳 GPU；頻繁變動的文字用 `BitmapText`。
- 遮罩成本：軸對齊矩形（scissor）< `Graphics`（stencil）< 精靈遮罩（濾鏡）。
- 濾鏡昂貴；無互動子物件的容器設 `interactiveChildren = false`；culling 預設關閉，CPU 受限時反而變慢。
- `ParticleContainer`／`Particle`：無子物件、無事件、無濾鏡；官方標示 API「穩定但實驗性」（<https://pixijs.com/8.x/guides/components/scene-objects/particle-container>）。
- `Ticker`：`deltaTime` 受 `speed` 影響、`deltaMS` 為真實毫秒；`minFPS` 限制單幀最大時間步（<https://pixijs.com/8.x/guides/components/ticker>）。

## 3. 協定

| 項目 | 採用版本 | 查證 | 來源／備註 |
|---|---|---|---|
| buf CLI | 1.76.0 | R | npm `@bufbuild/buf`；本 repo 的 proto 草案已用此版本實跑 `buf lint`、`buf build`、`buf format -d` 通過 |
| buf.yaml / buf.gen.yaml | v2 格式 | D | <https://buf.build/docs/configuration/v2/buf-yaml/>、<https://buf.build/docs/configuration/v2/buf-gen-yaml/>（lint 預設類別 `STANDARD`、breaking 預設 `FILE`） |
| protoc-gen-es 選項 | `target=ts`、`import_extension`（預設 `none`）、`json_types` 等 | D | <https://github.com/bufbuild/protobuf-es/blob/main/packages/protoc-gen-es/README.md> |

## 4. 工具鏈與 CI

| 項目 | 採用版本 | 查證 | 來源 |
|---|---|---|---|
| lefthook | 2.2.4 | R + D | npm registry；`jobs` 語法：<https://lefthook.dev/configuration/jobs.html> |
| pre-commit（未採用，僅比較） | 4.7.0 | R | PyPI |
| actions/checkout | v7（v7.0.1） | D | <https://github.com/actions/checkout/releases> |
| actions/setup-go | v7（v7.0.0） | D | <https://github.com/actions/setup-go/releases> |
| golangci/golangci-lint-action | v9（v9.3.0） | D | <https://github.com/golangci/golangci-lint-action/releases> |
| Python bot：protobuf / websockets | 7.36.2 / 17.4 | R | PyPI（需 Python ≥ 3.11） |
| ruff / pytest | 0.17.6 / 9.2.0 | R | PyPI |
| Fly.io 東京區域代碼 | `nrt` | D | <https://docs.fly.io/reference/regions>（清單中無香港；亞太另有 `sin`、`syd`） |

## 5. Claude Code（全部來自官方文件）

| 主題 | 查到的事實 | 來源 |
|---|---|---|
| CLAUDE.md | 每個 session 都載入；只放「從程式碼看不出來」的事；目標 200 行以內；一再被忽略的規則應改成 hook 而不是加粗 | <https://code.claude.com/docs/en/best-practices>、<https://code.claude.com/docs/en/memory> |
| AGENTS.md | repo 同時有 `CLAUDE.md` 與 `AGENTS.md` 時預設只讀 `CLAUDE.md`；要共用就在 `CLAUDE.md` 以 `@AGENTS.md` 匯入。直接讀 `AGENTS.md` 需 v2.1.277+ | <https://code.claude.com/docs/en/memory> |
| 路徑範圍規則 | `.claude/rules/*.md` 加 `paths:` frontmatter，只在碰到相符檔案時載入 | 同上 |
| 確定性 vs 非確定性 | 提示、CLAUDE.md、skill 由模型決定是否遵守；hook、deny 規則由 harness 強制。「零例外」的規則才做成 hook，且強制集合要小 | <https://code.claude.com/docs/en/best-practices> |
| Hooks | 事件含 `PreToolUse`、`PostToolUse`、`Stop`、`SessionStart` 等；matcher `"Edit\|Write"` 為精確名單；stdin 為 JSON（`tool_input.file_path`）；exit 2 = 阻擋並把 stderr 回饋給 Claude；Stop hook 連續阻擋 8 次會被覆寫；`$CLAUDE_PROJECT_DIR` | <https://code.claude.com/docs/en/hooks> |
| Skills | `.claude/skills/<name>/SKILL.md`；自訂指令已併入 skills（`.claude/commands/` 仍可用，同名時 skill 優先）；frontmatter 含 `description`、`argument-hint`、`disable-model-invocation`、`allowed-tools`、`model`、`effort`、`context: fork`、`agent`、`paths`；`SKILL.md` 建議 500 行內 | <https://code.claude.com/docs/en/skills> |
| Subagents | `.claude/agents/*.md`；frontmatter 含 `name`、`description`、`tools`、`disallowedTools`、`model`（`sonnet`/`opus`/`haiku`/`fable`/完整 ID/`inherit`）、`effort`、`maxTurns`、`permissionMode`、`memory`、`isolation`；只給 `Read, Grep, Glob` 就是無法改檔的審查者 | <https://code.claude.com/docs/en/sub-agents> |
| 權限 | 評估順序 deny → ask → allow，allow 無法在 deny 上開例外；`Bash(npm run *)` 萬用字元語法；路徑 `/path` 相對於設定檔來源、`./path` 相對於 cwd；deny 在所有模式下都生效 | <https://code.claude.com/docs/en/permissions> |
| settings.json | `$schema`: `https://json.schemastore.org/claude-code-settings.json`；嚴格 JSON（不可有註解）；專案檔 `defaultMode` 的 `auto`／`bypassPermissions` 不生效 | <https://code.claude.com/docs/en/settings> |
| 模型與思考等級 | 別名 `fable`→Fable 5.2、`opus`→Opus 5.5、`sonnet`→Sonnet 5.5、`haiku`→Haiku 5.5；訂閱方案預設模型 Opus 5.5，沒有任何方案預設 Fable；Fable 5.2、Opus 5.5、Sonnet 5.5、Haiku 5.5 的預設等級都是 `medium`；等級 `low/medium/high/xhigh/max`；使用者設定檔的頂層 `effortLevel` 對這幾個模型無效（專案設定檔有效），`max` 不能寫進設定且只在當前 session 有效；官方說明 `medium` 適合範圍清楚的日常功能、`high` 適合驗證重要或邊界多的工作（例如修既有程式的 bug）、`max` 收益遞減；Fable 依方案可能改扣用量點數（usage credits），`/model` 選單會標「Requires usage credits」；被安全分類器標記的請求（多為資安、生物）會自動改用其他模型。2026-12-05 重新查證 | <https://code.claude.com/docs/en/model-config> |
| 子代理的模型 | frontmatter `model` 接受 `sonnet`／`opus`／`haiku`／`fable`／完整 ID／`inherit`；`effort` 覆寫 session 等級；不認得的欄位會被**靜默忽略**；決定順序：呼叫時傳入的 `model` → 定義檔 `model` → `CLAUDE_CODE_SUBAGENT_MODEL` → 主對話模型；子代理與 `context: fork` 的 skill 都不帶主對話歷史。2026-12-05 查證 | <https://code.claude.com/docs/en/sub-agents> |
| 模型單價（API） | 每百萬 token 輸入／輸出（美元）：Fable 5.2 8／40、Opus 5.5 4／20、Sonnet 5.5 2／10、Haiku 5.5 0.10／0.50（Haiku 提示超過 100K token 另計 0.50／2.50）。訂閱方案額度的扣法沒有公開比例。Opus 5.5 的 API 也有安全分類器（資安、生物等類別）。查證方式 D：經 Claude Code 內建 claude-api 技能的價目快取（快取日 2026-11-03），未直接開價目頁 | <https://platform.claude.com/docs/en/about-claude/pricing> |
| 獨立審查 | 內建 `/code-review` 以未看過對話的新 subagent 審 diff；審查提示要寫「skip style」，否則審查者一定會找出東西 | <https://code.claude.com/docs/en/best-practices> |

## 6. 未查證事項（X）

實作時遇到下列項目，先查證再用；查證後把結果移到上面的表格。

1. **GitHub Actions 主版號**：`actions/setup-node`、`actions/upload-artifact`、`actions/setup-python`。`ci.yml` 內已標 `# 未查證`。
   2026-12-05 補查（部分查證，非官方頁）：`setup-node` 在鏡像站可見 `v7` tag；`upload-artifact` 可見多個 dependabot「6 → 7」升級 PR；`pnpm/action-setup` 可見 6.0.x。`setup-python` 仍未查證（暫用 v6）。D1 以官方發佈頁確認。
2. **golangci-lint 個別 linter 的設定鍵名**：`sloglint`、`revive`、`nolintlint`、`gocritic` 的細項以記憶撰寫；`depguard`、`forbidigo`、`exhaustive`、`errorlint`、`govet`、`errcheck` 的語法已對照官方文件。D1 以 `golangci-lint config verify` 驗證整份設定。
3. **golangci-lint v2 的 `standard` 預設集合內容**：官方 linters 頁未明列；`.golangci.yml` 已把預期的五個（errcheck、govet、ineffassign、staticcheck、unused）顯式列入 `enable`，不依賴預設。
4. **`coder/websocket` 在 `httptest.NewTestServer` 記憶體網路＋`synctest` bubble 內能否完成握手與收發**：兩者各自查證過，組合未實測。備案見 [verification.md](verification.md) §L3。
5. **buf 遠端 Python 外掛**（`buf.build/protocolbuffers/python`、`pyi`）的現行版本與可用性；官方 v2 文件示範的是 `protoc_builtin`。
6. **`buf.gen.yaml` 的 `local` 以陣列呼叫 `go tool protoc-gen-go`**：依 buf v2 文件對 `local` 的說明撰寫，未實跑（本機無 Go 1.27）。
7. **`context: fork` skill 是否完全不帶入主對話歷史**：依文件敘述為「在分叉的 subagent 情境執行」；D1 以一次實測確認審查者看不到實作對話。
8. **字型授權**：俐方體 11 號、Noto Sans TC 的授權條款以記憶為準（皆為 SIL OFL），下載時再確認。
9. **模型速度**：單價已查證（見 §5「模型單價」），速度沒有公開數字，以實際體感為準。
10. **目標公司營收結構、候選玩法比較**：為前一階段研究代理的結論，本階段未重新查證；README 只引用結論，不引用數字。
11. **2026 記憶體漲價的具體漲幅**：僅讀了一篇背景報導（<https://technews.tw/2026/01/16/where-does-the-memory-shortage-come-from/>：AI 伺服器需求使大廠優先生產 HBM，排擠一般 DRAM 與 NAND 產能），未交叉查證各產品線漲幅；文件中不寫百分比。
