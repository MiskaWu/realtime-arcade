# 交接：目前狀態與待辦

更新：2026-12-08 15:03（台北），由協調線（Z）維護。接手的人從這份開始讀；做完一項就更新這份，不另開新檔。事情的來龍去脈見 [build-log.md](build-log.md)；要擁有者決定的事同時貼在 issue #1。

## 現況

- repo 已改成遊戲平台 monorepo（[ADR-0001](adr/0001-monorepo-platform.md)）：搶記憶體在 `games/memory-rush/`，`platform/` 目前只有 README（模組清單由 P 線的 ADR-0003 決定），Go 模組是 `github.com/MiskaWu/realtime-arcade`。
- 搶記憶體路線圖做到 D7 收尾（[roadmap](../games/memory-rush/docs/roadmap.md)）：本機四個瀏覽器加 bot 打完一局、驗牌 6 項吻合。
- 2026-12-08 G0 治理線（依擁有者 2026-12-07 的授權，範圍為 handoff 10、03、11、12）：憲法換成新版並補上強制手段、`games/memory-rush/RULES.md`、權限通用化、四個新代理、審查與上架 workflow、PR 範本與證據檢查、裁決紀錄格式、治理檢查接進 l0-static。
- 效能數字改為只採用專案租用的雲端機器量測（憲法第 8 條）；README 指標表暫時全部標 TBD，等演練線重量。
- 2026-12-08 起由協調線帶多條工作線並行開發，分工見 [build-log.md](build-log.md) §3。百家樂與老虎機目前只有文件（企劃書、規格、規章）。
- `main` 的 l4-e2e 時好時壞：最近五次跑完的 CI（不算被取消的）紅三次，af0d082、818ae56、34f8ef7 紅，e69ba53、127125c 綠；失敗的是 `fire-predict.spec.ts` 與 `four-players.spec.ts`。四人同房那個的追蹤單是 #15，兩個都由協調線修正中。
- 百家樂與老虎機規格的 Fable 數學補審都不通過（數字全對，定理的陳述要改）：追蹤單 #28 由 H 線修（PR #31）、#29 由 C 線修。
- 2026-12-08 14:27 #2 合併：平台與搶記憶體的風格定稿在 `art/styles/`，搶記憶體 HUD 底板定為不透明（art-direction §2）。
- 2026-12-08 15:02 #31 合併（收 #28，#28 關閉）：百家樂的 RTP 定理只對已結算的注成立、回報上界更正為單注 20,000／一局合計 38,000、補上「承諾不洩漏種子」的前提。複審留下的八項建議已轉 H 線，等 #23 合併後和規章第 4 條的改寫一起做。

## 待辦

### 開著的 PR

| PR | 內容 | 卡在哪 | 負責 | 下一步 |
|---|---|---|---|---|
| #11 | UX 版面與狀態稿 | 流程審查（程式）第三輪通過；UX 線交付前自己送過兩輪 ux-reviewer。#2 留給的兩項（三處文字過期、對比檢查少純白）UX 線已推修正（232358d），架構與畫面（Opus）複審都通過、必須修 0；CI 的 l0 只壞在說明檢查（驗收欄）。驗收欄連不到合適的檔（main 只有 G0 專屬那份），等 #23 拆出每項一檔 | UX 線 | 照「不排隊」原則，UX 線先推四項文件建議（不等 #23），協調線派小的增量複審；#23 合併後只改說明的驗收欄（連 A1、A2）就合併 |
| #18 | 營運後台的統計介面 | 裁決 D-2026-12-08-Z-01：拆分，執行期機制移到 ADR-0004。照「不排隊」原則，D 線先在工作分支寫 v3 的純文件部分（SPEC 四條性質、ADR-0002、ADR-0004 草稿、Z-01 紀錄） | D 線 | 只有 buf.gen.yaml、lessons 與 fable-queue 等 #23；#23 合併後從新 `main` 切 v3 帶入已寫好的檔，協調線開替換的 PR |
| #23 | F0 地基第四版（取代 #7、#21） | 第六輪（269dbd9）：資安（Opus）通過；架構（Opus）不通過 2 項，都出在這輪新加的東西：golden-init 的「讀不到基準就拒絕」沒有測試、L-033 標「已強制」但只擋一處。已轉 F0 線，請它只修這兩項（L-033 用最小改法），建議記進後續。待補清單的 `memory-rush／golden-init` 列留到合併後由協調線刪 | F0 線 | F0 線推修正後，協調線換說明、派架構增量複審，通過就合併；合併後刪那一列 |
| #26 | 老虎機：種子警示的重試鈕與出路 | 第二輪四份不通過的項目 C 線已修（a1929ed）並收錄裁決 D-2026-12-08-Z-02（382a226）。說明換成最終版，合併副本（main 8492160 加 382a226）沒有衝突；第三輪程式、數學（Fable）與資安、架構（Opus）四份同時派出 | C 線 | 四份通過就合併；不通過就轉 C 線。合併後 C 線做 #29 的數學補審（比較堵法的分析已先開始） |
| #27 | 開發紀錄（取代 #8）：[build-log.md](build-log.md) 與本頁 | 第一輪程式（Sonnet）要修 1 項、資安（Opus）與架構（Opus）通過；複核（Sonnet）要修 2 項，修正在最新一顆 commit | 協調線 | 複核通過就合併 |
| #30 | 修 `main` 不穩的兩個 L4 測試（#15 留言的分房；#15 本文的快照點不足不在範圍） | 三輪審查後，程式與架構（Opus）增量複審都通過、必須修 0（頭 4331817）。和 #23 在 `docs/lessons.md` 同一處新增，後合的會衝突 | 協調線 | #23 先合，再從新的 `main` 重切，l4-e2e 至少跑 3 次才合併（判定方式寫在驗收第 2 項） |

### 協調線的待辦

1. 合併順序：#23，再來是 D 重切的 #18，然後開第 1 波其餘的線（F0 其餘部分、P 平台模組）。#23 是第 1 波的閘門。
2. 修 `main` 不穩的 l4 測試：#30 已開，合併前讓 CI 重跑多次確認。
3. 補派治理合併後漏掉的審查都做完了，結果貼在各 PR：資安（#20、#22、#25）通過；數學併進 #28、#29；架構 #22、#24、#25 通過，#19、#20 不通過；Fable 的程式審查 #24 通過，#25 不通過。不通過的必須修都併進 #28、#29，等原線的 PR。
   - 資安補審的兩條要接手：規章測試欄只寫目錄時，目錄一建立就算通過（#25），#23 合併後列進 F0 的交付項，請 F0 讓 conformance 不接受目錄參照；推到 `main` 的 squash commit 不經過提交訊息與信箱檢查（#22），協調線在推到 `main` 時對新 commit 跑同一支檢查。
4. 做一道能擋的機制：審查檢查比對「已派的審查者」與 `review-plan.sh` 的輸出。在那之前靠協調線派之前先跑腳本。
5. #23 合併後：改 CI 設定檔開頭「本機與 CI 跑同一條指令」的說法、把 `make lint-games` 接進 CI、加 PR 標題檢查、改 PR 說明後重跑證據檢查。
6. #23 合併後：更新它列給協調線的過時文件（ADR-0001、`platform/README.md`、`games/slots/RULES.md`）；憲法第 75 行要擁有者授權。
7. 把裁決 D-2026-12-08-Z-01 轉給 P、H、C 線：P 起草 ADR-0004（排在搶記憶體用到的模組抽取之後）；H 確認百家樂的儲存方式與收尾流程；C 照 #18 留下的 §9 做統計端點。
   - H 已回覆（對 `main` 34f8ef7）：押注紀錄與帳本分錄分開寫，沒有共同的原子操作（帳本每筆扣款、結算、退款各是一筆以交易鍵去重的交易，牌桌非同步送出；局紀錄是另一個儲存，由牌桌同步寫入，注要到截止、扣款都有結果才整批附進去）；儲存技術規格沒指定。收尾以局紀錄的階段為準（排空看牌桌狀態，意外結束後只看局紀錄），可以當 ADR-0004 的對照基準。
   - P 線開工時寫進開工提示，ADR-0004 要補的五件：帳本「依局列出託管中的注」（開局與作廢階段的局紀錄沒有注的清單）；程序掛掉時在途的扣款晚於收尾退款的互斥（#31 選「局被收尾、關閉託管後帳本拒絕該局新的扣款」）；怎麼判斷程序已結束；局紀錄存在哪；帳本的押注交易附上不可改的押注區（#31 的帳本保證 (5)，作廢局退款時用來找回各區的注）。第一、二、五件寫在 #31 的百家樂規格 §6、§10.1。另外 `platform/fairness` 建立時要同時加一組和 sim 同等的允許清單與純度走訪（#23 資安、數學複審），條目寫成 `…/platform/fairness$` 加 `…/platform/fairness/`。
8. 規則集的暫時排除存好後：刪四條帶舊信箱的分支與已無用的 `z/ci-evidence-heading`，刪完當場由協調線拿掉排除（同樣要擁有者存檔確認），並用 `git ls-remote` 確認分支已刪。`z/ci-evidence-heading` 同樣受「禁止刪分支」保護，要一起列進排除。
9. #2 把搶記憶體 HUD 底板改成不透明（art-direction §2），程式的 `games/memory-rush/web/src/ui/styles.css` 還是 85% 的 `--panel`（行情的漲價字與錯誤字都疊在上面）；`.countdown.boss` 的漲價紅直接畫在場地上，脈動到 opacity 0.55 時約 1.85:1。照 UX 稿（#11，裁決 ux-001）改 HUD 的那一輪一起改；開那條線時寫進它的開工提示。
10. #23 合併之後（#31 已合併）：`scripts/conformance-pending.tsv` 百家樂那一列的待建列數從 50 改成 55（兩個 PR 都動這一列，等兩邊都進 `main` 再改）。
. #31 數學複審留給百家樂實作線的建議（開那條線時寫進開工提示）：前提 5 的假設寫成「SHA-256 可視為隨機函數（含抗原像性）」；卡方門檻用函式庫算，不把 566.6、44.8 寫死；作廢局假想淨贏的告警要用三區的共變異數（閒與莊 −0.882045、閒與和 +0.010577、莊與和 +0.009060，寫進規格維持唯一來源）；作廢測試的標準誤按沒作廢的局數算。

### 等擁有者

| 事項 | 要做的事 | 擋住什麼 |
|---|---|---|
| 老虎機的公平性缺口：不誠實的伺服器能跳過大獎（#26 第二輪資安、#29） | 回 issue #1 進度 27：甲（換期由玩家看得到、伺服器挑不了，協調線建議）或乙（保留換期、加上限） | #29 的定理 4 修法；老虎機上架 |
| 規則集的暫時排除（四條帶舊信箱的分支加 `z/ci-evidence-heading`） | 在 GitHub 規則集頁面存檔時，用通行金鑰確認身分 | 刪這五條分支 |
| issue #1 進度 20 的 GitHub 設定 | 允許 `pull_request_target`、設 `CLAUDE_CODE_OAUTH_TOKEN`、`.claude/settings.json` 補三條推送樣式；`review-passed` 在某個 PR 上真的變綠之後，再加進 `main-protect` 的必要檢查。進度 20 的第 3、4 步不用做：`prod` 環境與必要審核者在進度 1 就建好，`main-protect` 規則集在進度 6 就生效（必要檢查 l0-static、l1-unit、l3-integration、l4-e2e） | 審查改由 GitHub workflow 執行（`review-passed`）、上架 |
| aws-infra 的 PR | 照 [交接 02](handoff/02-aws-infra-pr-spec.md) 的規格，在 aws-infra 那邊開 PR（屬於六類停手，協調線不碰） | B 部署線、上架 |
| 主機的 podman 虛擬機 | 卡在「啟動中」，本機跑不了 L3、L4；CI 照常跑，不急，有空在電腦前看一下 | 在本機重現 L3、L4 的失敗 |
| 三個問題 | README 第 5 步與 [ai-workflow.md](ai-workflow.md) §7 對「誰寫了哪些文件」哪份對；`docs/handoff/` 要不要留；憲法第 3 條「餘額不為負」是否只限玩家帳戶（issue #1 進度 20、22） | 不擋開發 |
| tag `memory-rush/playable`、`memory-rush/v1` | 由擁有者打，或併進上架流程（`git tag` 已被權限擋下） | README「遊戲一覽」的天數 |

### F0 地基線的交付項（G0 留下的骨架）

| 項目 | 現況 | 完成的樣子 |
|---|---|---|
| `scripts/check-game-conformance.sh` 完整版 | 已強制：規章存在、每條指向存在的測試、第 1–3 條有對應、待補清單格式與只能變短、待補遊戲與降級複核未補的遊戲不得上架（裁決 [D-2026-12-08-G0-01](decisions/2026-12-08-G0-01.md)） | 把 [`scripts/conformance-pending.tsv`](../scripts/conformance-pending.tsv) 每一列換成真的檢查並刪掉該列（企劃書、設計產物、弱網路、UI 檢查、只用點數提示、統計介面、每局只結算一次、數學複核、CI 數學報告、`make golden-init`） |
| 走訪 `games/*` | conformance 已走訪；`verify-fast`、`perf-report.sh`、`bench-report.sh` 仍寫死 memory-rush | 所有遊戲層腳本吃 `GAME` 或走訪 `games/*` |
| L5 結果檔加 `instance_type` | `bench-report.sh` 讀 `PERF_INSTANCE_TYPE`，L5 的結果檔還沒有 | 每份 `games/*/perf/results/*.json` 都帶雲端機型，`scripts/check-metrics-table.sh` 會擋缺欄位的檔 |
| `make new-game` | 未建；`/new-game` 技能會先檢查它存在 | 腳手架產生的空遊戲 L0 全綠 |
| 規章的「待建」列 | 規格階段的遊戲登記一列 `spec-stage`，只查規章存在（裁決 [D-2026-12-08-G0-02](decisions/2026-12-08-G0-02.md)）；離開規格階段後每列都要有反引號參照 | 「待建」可以寫成「待建（待補 `<項目鍵>`）」，由檢查核對同一款遊戲的待補清單有這個鍵，門檻數字不必為了過檢查移出規章；`/new-game` 的「沒有測試的項目不寫進表」與保留待建列兩種寫法收斂成一種 |

### 請協調線處理（G0 做不到，要 GitHub 設定或擁有者）

| 項目 | 為什麼 |
|---|---|
| 建立 `main` 的規則集：必要檢查 `l0-static`、`l1-unit`、`review-passed`（來源指定 GitHub Actions）、禁止強制推送與刪除 | 權限規則只是第二層，真正的防線在規則集 |
| Actions 的事件政策允許 `pull_request_target` | GitHub 自 2026-12-02 起在公開 repo 預設封鎖它（references §5）；審查 workflow 要用它才能以基準分支的版本審查 |
| 設定 repo 秘密 `CLAUDE_CODE_OAUTH_TOKEN` | 擁有者本機執行 `claude setup-token` 產生；不設的話審查 workflow 會失敗，只能走本機退路 |
| `prod` 環境設擁有者為必要審核者 | 上架 workflow 的正式部署 job 綁在 `prod` |
| 轉告 H 與 C 線規格階段的做法（[D-2026-12-08-G0-02](decisions/2026-12-08-G0-02.md)） | 一、只有規格的遊戲登記一列 `spec-stage`，也回應老虎機規章裡「已請協調線決定」那一句；G0 先合併時，C 在自己的 PR 加 slots 那一列。二、現在就補上「## 憲法條文對應」第 1、2、3 條各一列，測試欄可先寫待建。三、離開規格階段後每列都要有自己的反引號參照，「同上」不算 |

協調線的處理：第一項的規則集 `main-protect` 在 2026-12-08 02:01 已生效（issue #1 進度 6），差的只有 `review-passed`；第四項的 `prod` 環境與必要審核者在 01:02 已建（進度 1）。其餘整理成擁有者的設定清單（進度 20，見上方「等擁有者」；進度 20 把已完成的兩項又列進去，以本頁為準）。第五項已轉告 H、C 線，兩條線的規章對應是 #19、#20，都已合併。

## 已決定

- **2026-12-08　能同時做的就同時做，不排隊**（擁有者）：只有改到同一個檔、或真的要用前一件結果的事才排先後；開線、派審查、轉修正都一起進行。原則寫在 [04 的分工原則](handoff/04-lanes.md) 第 8 條。起因：部署線原本排在地基 PR #23 之後，#23 審了 6 輪，期間各線大半閒著。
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
