# 交接：目前狀態與待辦

更新：2026-12-08 01:39（台北）。接手的人從這份開始讀；做完一項就更新這份，不另開新檔。

## 現況

- repo 已改成遊戲平台 monorepo（[ADR-0001](adr/0001-monorepo-platform.md)）：搶記憶體在 `games/memory-rush/`，`platform/` 目前只有 README（模組清單由 P 線的 ADR-0003 決定），Go 模組是 `github.com/MiskaWu/realtime-arcade`。
- 搶記憶體路線圖做到 D7 收尾（[roadmap](../games/memory-rush/docs/roadmap.md)）：本機四個瀏覽器加 bot 打完一局、驗牌 6 項吻合。
- 2026-12-08 G0 治理線（依擁有者 2026-12-07 的授權，範圍為 handoff 10、03、11、12）：憲法換成新版並補上強制手段、`games/memory-rush/RULES.md`、權限通用化、四個新代理、審查與上架 workflow、PR 範本與證據檢查、裁決紀錄格式、治理檢查接進 l0-static。
- 效能數字改為只採用專案租用的雲端機器量測（憲法第 8 條）；README 指標表暫時全部標 TBD，等演練線重量。

## 待辦

| # | 事項 | 建議 |
|---|---|---|
| 1 | README「這個專案是怎麼做出來的」第 5 步，和 [ai-workflow.md](ai-workflow.md) §7 對「誰寫了哪些文件」說法相反：前者說憲法、工作守則是 Opus 5.5 補的，後者把 CONSTITUTION、AGENTS、CLAUDE、references 列在 Fable 5.2 名下 | **列入 2026-12-08 當晚摘要問擁有者**哪一份正確，只改錯的那幾個字 |
| 2 | README「遊戲一覽」的天數要靠 tag `memory-rush/playable` 與 `memory-rush/v1` 計算，目前都還沒打 | `git tag` 已被權限擋下（tag 只能由上架 workflow 打）；playable 與 v1 改由協調線請擁有者打，或併進上架流程 |

原本的「憲法第 12 條的工具與實際強制手段不同」已由新版憲法第 12 條處理；「設定 `CI_ENABLED=true`」已由協調線完成。

### F0 地基線的交付項（G0 留下的骨架）

| 項目 | 現況 | 完成的樣子 |
|---|---|---|
| `scripts/check-game-conformance.sh` 完整版 | 已強制：規章存在、每條指向存在的測試、第 1–3 條有對應、待補清單格式與只能變短、待補遊戲與降級複核未補的遊戲不得上架（裁決 [D-2026-12-08-G0-01](decisions/2026-12-08-G0-01.md)） | 把 [`scripts/conformance-pending.tsv`](../scripts/conformance-pending.tsv) 每一列換成真的檢查並刪掉該列（企劃書、設計產物、弱網路、UI 檢查、只用點數提示、統計介面、每局只結算一次、數學複核、CI 數學報告、`make golden-init`） |
| 走訪 `games/*` | 已走訪（F0 PR 1）：Makefile 各層依 `CAPS_<id>` 逐款走訪，腳本吃 `GAME` 或走訪 `games/*`；`verify-fast.sh` 仍用目錄是否存在判斷要跑哪些層、`perf-report.sh`、`bench-report.sh` 單款預設 memory-rush | 所有遊戲層腳本吃 `GAME` 或走訪 `games/*` |
| L5 結果檔加 `instance_type` | `bench-report.sh` 讀 `PERF_INSTANCE_TYPE`，L5 的結果檔還沒有 | 每份 `games/*/perf/results/*.json` 都帶雲端機型，`scripts/check-metrics-table.sh` 會擋缺欄位的檔 |
| `make new-game ID= KIND=` | 已建（F0 PR 1）；同時在待補清單登記這款遊戲缺的項目，規章佔位是 `待建`（裁決 [D-2026-12-08-F0-01](decisions/2026-12-08-F0-01.md)） | 腳手架產生的空遊戲 L0 全綠；留著佔位卻沒有 `placeholder` 列會失敗 |
| 規章的「待建」佔位 | 已定案（裁決 [D-2026-12-08-F0-01](decisions/2026-12-08-F0-01.md)）：測試欄寫反引號的 `待建`，它不是參照；有佔位的遊戲，待補清單一定要有 `<id>／placeholder` 一列，沒有或多出來都失敗。規格階段的遊戲仍走 `spec-stage`（[G0-02](decisions/2026-12-08-G0-02.md)） | 「待建（待補 `<項目鍵>`）」那套設計不採用。還剩一件另案：規章測試欄禁止拿 `make verify*` 這類總目標當參照（F0-01 理由第 3 點留給審查的部分：假參照不在本機制範圍） |

### 請協調線處理（G0 做不到，要 GitHub 設定或擁有者）

| 項目 | 為什麼 |
|---|---|
| 建立 `main` 的規則集：必要檢查 `l0-static`、`l1-unit`、`review-passed`（來源指定 GitHub Actions）、禁止強制推送與刪除 | 權限規則只是第二層，真正的防線在規則集 |
| Actions 的事件政策允許 `pull_request_target` | GitHub 自 2026-12-02 起在公開 repo 預設封鎖它（references §5）；審查 workflow 要用它才能以基準分支的版本審查 |
| 設定 repo 秘密 `CLAUDE_CODE_OAUTH_TOKEN` | 擁有者本機執行 `claude setup-token` 產生；不設的話審查 workflow 會失敗，只能走本機退路 |
| `prod` 環境設擁有者為必要審核者 | 上架 workflow 的正式部署 job 綁在 `prod` |
| 轉告 H 與 C 線規格階段的做法（[D-2026-12-08-G0-02](decisions/2026-12-08-G0-02.md)） | 一、只有規格的遊戲登記一列 `spec-stage`，也回應老虎機規章裡「已請協調線決定」那一句；G0 先合併時，C 在自己的 PR 加 slots 那一列。二、現在就補上「## 憲法條文對應」第 1、2、3 條各一列，測試欄可先寫待建。三、離開規格階段後每列都要有自己的反引號參照，「同上」不算 |

## 已決定

- **2026-12-07　憲法第 5 條恢復人工確認**：`make golden-update`、`make gen-tables`，以及它們底下的 `go run ./games/memory-rush/cmd/replay record`、`go generate`，在 `.claude/settings.json` 都改成詢問。只改 make 目標擋不住，因為底下的指令原本直接放行。
- 2026-12-05 為了無人值守開發放行的本機 commit、加套件、改規格與協定、`make migrate*`，目前維持放行（見 [CLAUDE.md](../CLAUDE.md)）。

## monorepo 改造的驗收（2026-12-07）

在改造 commit 上比較前後兩顆的結果。

| 驗收項 | 結果 |
|---|---|
| 搬移被認成改名 | 199 個改名、54 個修改、3 個新增；`tsconfig.json`、`eslint.config.js` 為 R100 |
| Markdown 相對連結與錨點 | 全部存在 |
| `make help`、`make -n` 十個目標 | 只出現新路徑；`make -n bots` 為 `go run ./games/memory-rush/cmd/bot play --count 3` |
| 設定檔可解析 | 五個 YAML、settings.json、eslint 與 dependency-cruiser 設定、hook 腳本；golangci config verify、buf lint／format、actionlint、shellcheck 全過 |
| 規格與 proto 未變 | 差異 58 行，全是路徑、連結或註解；proto 只有註解變更 |
| 獨立審查（code-reviewer） | 必須修 1 項：憲法第 13 條說跨遊戲 import 都會被編譯器擋，但 `internal/` 外的 `games/memory-rush/shared` 與 `gen/go/memoryrush` 擋不到。已新增 depguard `games-isolation`，用故意越界的暫存檔確認會擋。建議 7 項改了 5 項 |

### 刻意保留的舊式路徑

殘留檢查還剩 20 行，都不是錯誤（兩份 2026-12-05 的量測紀錄已在 2026-12-08 移除）：

| 位置 | 行數 | 理由 |
|---|---|---|
| `docs/backend.md` 套件表 | 9 | 表頭已註明相對於 `games/memory-rush/` |
| AGENTS.md、README.md 目錄樹 | 6 | 縮排在 `games/memory-rush/` 底下 |
| `storetest/postgres.go` 的註解與錯誤訊息 | 2 | 往上找 `db/migrations` 的相對名稱 |
| `games/memory-rush/sqlc.yaml` | 1 | 相對於 sqlc.yaml 自己 |
| `.dependency-cruiser.cjs` 的例外 | 1 | 相對於前端套件 |
| `.claude/hooks/post-edit.sh` | 1 | `$web/node_modules` 是變數 |

### 跟原始任務寫法不同、或還不確定的地方

- [lessons.md](lessons.md) 的強制手段路徑有改：收工檢查會核對檔案存在，不改就過不了。敘事沒動，L-013 補一行說明模組已改名。
- `scripts/perf-report.sh` 仍用自己的參數，沒改吃 Makefile 的 `GAME`；等第二款遊戲再改。
- README 階段紀錄的「平台化」列只寫了模型，沒寫思考等級。
- `tools/go.mod`、`tools/actionlint/go.mod` 的模組名仍是 `memoryrush/tools…`；只給 `go tool -modfile` 用，沒有程式引用。

## 延後的事

- AI 生成的美術素材：畫面仍是程式繪製的占位。
- 手感參數調校：要真人在加延遲的網路上試玩。
- 示範影片、前端 FPS、部署：路線圖「之後」。
- 寫入逾時指標會把任何寫入錯誤都算成逾時：要在真實網路上重現。

## 環境上踩到的事

- 推 GitHub 走 SSH；HTTPS 遠端網址在沒有存憑證的機器上會失敗。
- 搬目錄後 Python bot 的虛擬環境會失效（腳本寫死舊路徑），在 `games/memory-rush/bots/python` 跑一次 `uv sync --reinstall`。
- 某台 WSL 連本機 28080、29090 埠會卡住，L5 改用 `MR_L5_ADDR=127.0.0.1:38080 MR_L5_ADMIN=127.0.0.1:39090`，原因沒查。
- 教訓總表在 [lessons.md](lessons.md)。
