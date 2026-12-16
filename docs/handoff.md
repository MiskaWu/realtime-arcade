# 交接：目前狀態與待辦

更新：2026-12-17 01:59（台北），由協調線（Z）維護。接手的人從這份開始讀；做完一項就更新這份，不另開新檔。
來龍去脈見 [build-log.md](build-log.md)，每一版上了什麼見 [CHANGELOG](../CHANGELOG.md)；要擁有者決定的事同時貼在 issue #1。
教訓的入口與範本在 [lessons.md](lessons.md)，條目一條一檔在 [lessons/](lessons/)（沒有總表）。

## 現況

- 正式站 `arcade.miskawu.com` 是 v1.1.1（2026-12-17；v1.0.0、v1.0.1 在 12-11，v1.1.0 在 12-16）：大廳加三款，搶記憶體、百家樂、老虎機五款（霓虹果園、礦坑、晶洞、冰川、蜂巢），全部標試營運（憲法第 14 條；各款還缺什麼見 README「試玩」的門檻表）。
- 兩個後台在正式站是示範版：營運後台放契約替身產生的示範數字（[D-2026-12-15-D-01](decisions/2026-12-15-D-01.md)、[ADR-0006](adr/0006-platform-to-game-link.md) 決策 5：正式環境沒有統計連線）；GM 只有示範身分，只記在後台自己的記憶體帳本、不接遊戲（[ADR-0005](adr/0005-gm-backoffice.md)）。
- 發布走 `release.yml`：上架清單的變更合併後，擁有者核准 `prod` 環境才部署。最後打 tag 那一步四版都被 repo 規則擋下（GH013），所以 CHANGELOG 的版本連結指向當時的 commit。
- 預備站 `arcade-next.miskawu.com` 每次 `main` 更新自動部署（`image.yml`），部署後跑一段演練 bot。營運後台接上三款的真實統計；GM 有正式帳號登入與雙人核准，積分調整直接記進百家樂與老虎機的帳；搶記憶體只接局紀錄查詢，監聽還沒打開（#340）。
- 部署在 aws-infra 管理的自架主機（[deploy/README.md](../deploy/README.md)）。EKS 平行驗證的 Helm 套件在 `main`，叢集實測的 PR #112 擱置。
- 審查每張 PR 一份、一輪，必須修只限不能玩、積分或機率錯、資安三類，規則在 [04「審查流程」](handoff/04-lanes.md)。審查 workflow 還沒成功跑過一次，實際由協調線在本機派全新情境的審查代理，結論貼回 PR（見「等擁有者」第 6 項）。

## 待辦

### 開著的 PR

| PR | 內容 | 卡在哪 |
|---|---|---|
| #340 | 搶記憶體 GM 的唯讀局紀錄查詢監聽，只開預備站（取代 #333、#336） | 審查與合併；合併後做「沒人在做」第 9 項 |
| #332 | 老虎機玩家自訂種子（待補列 `slots`／`custom-seed`，期限 12-18；[D-2026-12-11-C-01](decisions/2026-12-11-C-01.md)） | 等擁有者決定「好猜的種子要不要提醒」 |
| #112 | EKS 平行驗證 | 擱置 |

### 等擁有者

1. **正式站營運後台接真數字**。前提是主機平台的租戶隔離修好（資安清單 #114 的 P-26，是 aws-infra 的變更，協調線不碰）；repo 這邊的前置是 #115（部署包整棵重新產生比對，ADR-0006 決策 4）。步驟見 [ADR-0006「主機平台：最小要改什麼」](adr/0006-platform-to-game-link.md)。
2. **版本標籤**：repo 規則不准 `release.yml` 用的權杖建 tag。二選一：規則加例外，或手動補建 v1.0.0–v1.1.1（commit 見 CHANGELOG 底部的連結）。代理打 tag 被權限擋。
3. **#332 的種子提醒**：玩家自訂的種子好猜時要不要提醒。
4. **看預備站營運後台搶記憶體的數字**（#326 起接上）。
5. **第三到五款老虎機的專利請律師看**：已改成上正式站之後的事項，要不要找、什麼時候由擁有者決定；收到下架或侵權通知時照紀錄的復原方法一張 PR 收回那一款（[D-2026-12-16-Z-01](decisions/2026-12-16-Z-01.md)）。
6. **讓審查 workflow 跑起來**（issue #1 進度 20）：Actions 的事件政策允許 `pull_request_target`、設 repo 秘密 `CLAUDE_CODE_OAUTH_TOKEN`；某張 PR 上 `review-passed` 真的綠過之後，再加進 `main-protect` 的必要檢查（現在是 `l0-static`、`l1-unit`、`l3-integration`、`l4-e2e`；[L-022](lessons/L-022.md)）。跑起來之後名單由 workflow 照 `scripts/review-plan.sh` 產生，不再靠協調線手派。
7. **刪舊分支**：在規則集 `all-branches-no-force-no-delete` 暫時排除四條帶舊信箱的分支與 `z/ci-evidence-heading`（存檔要用通行金鑰確認身分），刪完當場拿掉排除，並用 `git ls-remote` 確認。2026-12-17 遠端仍有 `z/ci-evidence-heading`。排除的狀態只記在這裡（build-log 7.12）。
8. **改 `.claude/` 兩處**（要擁有者同意）：`.claude/agents/code-reviewer.md` 還把缺證據、規格與程式不一致列為必須修，要改成只限三類（D-2026-12-11-Z-01 回看重點 3；審查範本與閘門已照三類）；`.claude/hooks/post-edit.sh` 以 `CLAUDE_PROJECT_DIR` 為根，在 worktree 裡算錯相對路徑，`go vet` 會失敗（B 線 #39 回報）。
9. **三個問題**（不擋開發）：README「這個專案是怎麼做出來的」第 5 步與 [ai-workflow.md](ai-workflow.md) §7 對「誰寫了哪些文件」哪份對（[roles.md](roles.md) 等這個答案）；`docs/handoff/` 要不要留；憲法第 3 條「餘額不為負」是否只限玩家帳戶（老虎機的莊家帳戶可為負）。
10. **修憲排隊**（不擋開發）：第 13 條的強制手段寫 depguard `games-isolation`，實際是逐款產生的 `games-isolation-<id>`，條文要跟著改成逐款。

### 沒人在做（協調線依序排）

1. **資安清單 #114 重新對帳**：12-11 對過一次（已做 5、大致 1、部分 7、待做 14），之後沒再對。差異沒碰到的既有資安問題不擋合併，登記追蹤，下一次上正式環境前修完或由擁有者豁免（D-2026-12-11-Z-01 第 5 點）。
2. **交接文件跟上現況**：本次改寫到 2026-12-17；之後每段工作做完由協調線更新這份。
3. **偶發紅燈的測試**：#258 #249 #189 #187 #178 #122 #57 #15。#187 已有 #233 的修法進 `main`，先確認單子還剩什麼。驗證報告的失敗層會存完整輸出（#306），查得到是哪一支。
4. **三款拿掉「試營運」的門檻缺項**，來源 [`scripts/conformance-pending.tsv`](../scripts/conformance-pending.tsv)：搶記憶體 4 列、百家樂 3 列、老虎機 6 列。README 門檻表的老虎機還寫「純積分聲明檢查」，那一列 #299 已刪，下次改 README 時拿掉。`tools/netsim`、`tools/uicheck` 都已交付，弱網路與畫面檢查不用再等工具。
5. **數學複核三項**：[fable-queue.md](fable-queue.md) 的 FQ-003（platform 統計介面與帳本的核心路徑）、FQ-004（老虎機第一款的種子期改版）、FQ-005（搶記憶體，從沒做過）。補做前該款只能試營運；Fable 用量恢復後照 fable-queue 由上而下處理。
6. **遊戲細節**：#223 #224 #222 #104 #108 #32 #44（`/debug` 回 404 三款都已修：#175、#202 與百家樂的 `internal/api/api_test.go`，先確認 #44 還剩什麼）。另有搶記憶體 HUD 底板：art-direction §2 定為不透明，`games/memory-rush/web/src/ui/styles.css` 的 `--panel` 還是 85%（行情的漲價字與錯誤字疊在上面）；`.countdown.boss` 的漲價紅直接畫在場地上，脈動到 opacity 0.55 時約 1.85:1。#11 複審另建議 `platform/web/ui-kit/design/README.md` 第 17 行的「已核准定稿」改成「色票初稿」，改之前先確認色票是否已核准。
7. **部署與平台後續**：#244 #207 #206 #131 #115 #78 #63 #61 #52 #186（#186 已有 #236 的修法，先確認還剩什麼）。
8. **審查留下的建議**：#238 #237 #109 #105 #85 #71 #69 #64 #59 #40 #29，逐張確認是否仍成立。另有 #43 的一條沒開單：伺服器的標誌檔是 `cmd/server/main.go`（`Makefile` 的 `CAP_MARK_server`），只有 `server.go`、沒有 `main.go` 的遊戲會漏，建議改看目錄。
9. **GM 唯讀查詢上預備站後**（#340 合併、監聽打開），改 README「試玩」「已知限制」與 [platform/gm/README.md](../platform/gm/README.md) 的狀態。
10. **conformance 還沒逐項檢查的**（`scripts/check-game-conformance.sh` 開頭的說明指到這裡）：B1 的「規格」（`docs/spec/` 有檔且不是原樣範本，`make new-game` 同步登記待補列）；規章測試欄只收測試或腳本檔名（[L-034](lessons/L-034.md)）；規章測試欄不得拿 `make verify*` 這類總目標當參照（[D-2026-12-08-F0-01](decisions/2026-12-08-F0-01.md) 理由第 3 點）。待補清單的其他項目也還沒有逐項檢查，靠人刪列；補一項就照腳本開頭的做法在 `items` 加一項。
11. **CI 的三道縫**（動 `.github/` 的 PR 帶資安重點）：(a) `check-commit-msgs` 只在 PR 跑，推到 `main` 的 squash commit 不經提交訊息與信箱檢查（#22 的資安補審），在那之前協調線推 `main` 時對新 commit 跑同一支；(b) 證據檢查讀的是觸發當下的 PR 說明，改說明不會重跑，現在靠改完手動重跑，結構修法是讀目前的說明或另開只在 `edited` 觸發的輕量 workflow；(c) `ci.yml` 開頭「本機與 CI 跑的是同一條指令」不對（證據檢查直接跑腳本、幾項只在 PR 跑），並加 PR 標題檢查。
12. **ADR-0004 正式版**（押注生命週期與完整界線的機制，現在是草稿、沒人起草；FQ-003 等它寫成一併審）。H 線 12-08 提的五件，三件已寫進百家樂規格 [game-rules.md](../games/baccarat/docs/spec/game-rules.md) §6 與 [table.md](../games/baccarat/docs/spec/table.md) §10.1（依局列出託管中的注、收尾後拒絕在途的扣款、押注交易附上不可改的押注區），起草時另補兩件：怎麼判斷程序已結束、局紀錄存在哪。
13. **README 的效能數字**：憲法第 8 條只收租用雲端機器的演練結果，目前一份都沒有，指標表全是 TBD。
14. **搶記憶體路線圖「之後」**：第二批素材（HUD、押注鈕、行情與新聞列、結算面板）、真人加延遲的手感調校、示範影片、前端 FPS、`mr_ws_write_timeout_total` 把任何寫入錯誤算成逾時等，細節見 [roadmap](../games/memory-rush/docs/roadmap.md)。

### 進行中

- 三款特效（老虎機、捕魚機即搶記憶體、百家樂）的演出研究與樣稿，協調線負責。

## 已決定

- **2026-12-16　老虎機第三到五款上正式站，不等律師看專利**（擁有者）：[D-2026-12-16-Z-01](decisions/2026-12-16-Z-01.md)。
- **2026-12-16　搶記憶體的 GM 只做局紀錄查詢**（協調線依 GM 線的盤點）：沒有跨局積分，不做調整；正式站不查。[ADR-0005](adr/0005-gm-backoffice.md) 決策 11。
- **2026-12-15　預備站的統計連線寫成依環境設定表的列，正式站不接**：[D-2026-12-15-D-01](decisions/2026-12-15-D-01.md)；整棵比對（ADR-0006 決策 4）另排，追蹤 #115。
- **2026-12-11　審查每張 PR 一份、一輪、只擋三類**（擁有者：「他們一直會花很多的成本跟心力一直在做審查，可是那些審查其實是沒必要的。這裡你要幫我顧好」）：第二輪只在第一輪有必須修時才有、只複查那幾條；沒有第三輪，還不過交協調線決定；協調線每週數一次份數與輪數。[D-2026-12-11-Z-01](decisions/2026-12-11-Z-01.md)。
- **2026-12-10　待補清單上的遊戲以試營運上架**（擁有者核准的憲法第 14 條修正案）：[D-2026-12-10-Z-01](decisions/2026-12-10-Z-01.md)；Fable 降級複核補做前同樣只能試營運（[D-2026-12-10-Z-03](decisions/2026-12-10-Z-03.md)）。
- **2026-12-08　能同時做的就同時做，不排隊**（擁有者）：只有改到同一個檔、或真的要用前一件結果的事才排先後。寫在 [04 的分工原則](handoff/04-lanes.md)第 8 條。
- **2026-12-07　憲法第 5 條恢復人工確認**：`make golden-update`、`make gen-tables`，以及它們底下的 `go run ./games/memory-rush/cmd/replay record`、`go generate`，在 `.claude/settings.json` 都是詢問（[CLAUDE.md](../CLAUDE.md)）。
- **2026-12-05　為了無人值守開發放行**本機 commit、加套件、改規格與協定、`make migrate*`，目前維持（[CLAUDE.md](../CLAUDE.md)）。

## 環境上踩到的事

- GitHub API 每小時 5,000 次，所有工具與代理共用同一份額度；用完時 `gh` 會失敗，改用 `git log`、`git ls-remote` 與讀檔。
- `release.yml` 的 tag 那一步回 GH013（見「等擁有者」第 2 項）。部署本身已經成功，這一步紅不代表沒上線。
- CI 的 `l0-static` 偶爾在下載 Go 模組時被 proxy.golang.org 回 `stream INTERNAL_ERROR`，重跑失敗的 job 即可。
- 推 GitHub 走 SSH；HTTPS 遠端網址在沒有存憑證的機器上會失敗。
- 搬目錄後 Python bot 的虛擬環境會失效（腳本寫死舊路徑），在 `games/memory-rush/bots/python` 跑一次 `uv sync --reinstall`。
- 某台 WSL 連本機 28080、29090 埠會卡住，L5 改用 `MR_L5_ADDR=127.0.0.1:38080 MR_L5_ADMIN=127.0.0.1:39090`，原因沒查。
