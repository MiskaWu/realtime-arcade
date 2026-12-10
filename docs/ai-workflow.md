# AI 開發流程：模型、思考等級與審查

本檔決定「哪種工作交給哪個模型、用什麼思考等級、審查怎麼跑」。內容依 [docs/handoff/11](handoff/11-models-and-effort.md)（2026-12-07 擁有者授權），取代 2026-12-05 的分工表與「開發途中不用 Fable」的規則。
模型別名、等級與單價的事實見 [references.md](references.md) §5；代理定義在 [`.claude/agents/`](../.claude/agents/)；流程技能在 [`.claude/skills/`](../.claude/skills/)。
可用模型：Fable 5.2、Opus 5.5、Sonnet 5.5、Haiku 5.5。等級：low、medium、high、xhigh、max。各方案的實際額度沒有公開數字，以下是相對取捨【推論】，以 `/usage` 的實測為準。

## 1. 原則

1. 錯了最貴、而且錯了很難發現的工作用最強的模型：數學、同步、帳本、核心路徑的審查、高風險裁決。
2. 審查者的模型不低於撰寫者；核心路徑盡量用與撰寫者不同的模型，降低相同盲點。
3. 有測試與 lint 兜底的模式化工作用較省的模型。
4. 機械工作（跑驗證、格式、改名、彙整）用最省的模型。
5. 等級先用表中的值；同一問題兩輪沒解決才升一級並記錄。`max` 只在人工介入時手動使用，不寫進設定。
6. 派子代理時明確指定模型與等級，不沿用預設。
7. 證據比模型重要：任何等級的產出都要附指令與輸出（憲法第 7 條）。驗證結果表由 `scripts/verify-report.sh` 依每條指令的結束碼產生（規格見 [verification.md](verification.md)「證據表」），代理只負責執行並原樣轉貼；模型摘要測試輸出會漏報失敗。

## 2. 分工表

### 實作

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| Z 協調與整合 | Opus 5.5 | high | 要判斷衝突與優先序；錯了影響所有線 |
| G0 治理（憲法、權限、審查 workflow） | Opus 5.5 | high | 文字已定稿，重點在強制手段接得對；workflow 有資安面 |
| F0 地基：腳本、Makefile、腳手架 | Sonnet 5.5 | medium | 模式化，有既有腳本可循 |
| F0 地基：品質門檻、弱網路套件、UI 檢查套件 | Sonnet 5.5 | high | 要查證工具行為，邊界多 |
| P 平台模組：抽取 | Opus 5.5 | high | 不能改變行為；有黃金重播兜底 |
| P 平台模組：帳本與冪等結算 | Opus 5.5 | xhigh | 積分正確性的核心 |
| C、H、S2：數學規格撰寫 | Opus 5.5 | xhigh | 之後由 Fable 複核 |
| C、H：sim、引擎、結算 | Opus 5.5 | high | 確定性與整數運算的錯很隱蔽，有 L1、L2 兜底 |
| C、H、S2：協定、伺服器其餘部分、bot | Sonnet 5.5 | high | 有規格與測試 |
| C、H、S2、FA：前端狀態與連線 | Opus 5.5 | medium | 與伺服器逐位元一致的部分 |
| C、H、S2、FA：前端畫面與 HUD | Sonnet 5.5 | medium | 依版面稿與符記；靠 UI 檢查驗收 |
| S2：只加資料與一個策略 | Sonnet 5.5 | high | 量產的常態工作，刻意用較省的模型來量邊際成本 |
| FA 捕魚修正與驗收 | Opus 5.5 | high | 同步與重連的狀態機多 |
| B 部署 | Opus 5.5 | high | 權限、秘密、排空；錯了影響其他租戶 |
| D 營運後台：介面與對帳 | Opus 5.5 | high | 介面定錯三款都要改 |
| D 營運後台：頁面與查詢 | Sonnet 5.5 | medium | 模式化 |
| M GM 後台 | Opus 5.5 | high | 權限與稽核 |
| E 演練：執行器與劇本 | Sonnet 5.5 | high | 有既有壓測工具可循 |
| E、K：結果解讀與瓶頸分析 | Opus 5.5 | high | 要從數字推回設計 |
| X EKS | Opus 5.5 | high | 不熟的環境，要查證 |
| W 文件：角色總覽、README 草稿 | Sonnet 5.5 | medium | 有範本 |
| W 文件：觀點文 | Opus 5.5 | high | 論點品質直接影響讀者判斷 |
| lint 修正、格式、改名 | Haiku 5.5 | low | 機械性 |

### 設計與美術

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| UX：版面、狀態稿、符記 | Opus 5.5 | high | 設計判斷；要看圖 |
| UX：`ui-kit` 元件實作 | Sonnet 5.5 | medium | 依稿實作 |
| ART：提示詞、自檢、素材審查 | Opus 5.5 | medium | 要看圖比對風格；圖本身由擁有者本機的 Codex 產生，走另一份額度 |
| `asset-reviewer` | Sonnet 5.5 | medium | 清單式檢查 |
| `design-reviewer` | Opus 5.5 | high | 逐畫面比對設計稿，要看圖 |

### 審查、驗證、裁決

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| PR 獨立審查：sim、帳本、結算、協定、platform、同步 | Fable 5.2 | high | 核心路徑；與撰寫者（Opus）不同模型 |
| PR 獨立審查：其餘程式 | Opus 5.5 | high | 不低於撰寫者 |
| PR 獨立審查：純文件、素材清單 | Sonnet 5.5 | high | 風險低 |
| `architecture-reviewer`（設計評分表） | Opus 5.5 | high | 判斷模式與耦合 |
| `math-reviewer` | Fable 5.2 | high | 推導錯誤最難發現 |
| `security-reviewer` | Opus 5.5 | high | token、權限、workflow |
| 紅隊 | Opus 5.5 | xhigh | 要有創意地找破口。不用 Fable：它的安全防護可能拒絕攻擊性的測試請求【推論】 |
| `test-verifier` | Haiku 5.5 | low | 只執行腳本並原樣轉貼 |
| 裁決代理（`judge`）：一般 | Opus 5.5 | high | 要快、要一致 |
| 裁決代理：涉及數學、同步模型、架構邊界，或兩個選項很接近 | Fable 5.2 | high | 錯了最貴；呼叫方以 `model: fable` 覆寫 |
| 每晚摘要：蒐集資料 | Haiku 5.5 | low | 機械性 |
| 每晚摘要：撰寫與套用閘門 | Sonnet 5.5 | medium | 要準確、不粉飾；數字來自腳本 |
| 查證：版本、API 欄位 | Haiku 5.5 | low | 查一個事實 |
| 查證：雲端限制、授權條款、工具行為 | Sonnet 5.5 | medium | 要讀文件並比對 |
| `perf-analyst` | Opus 5.5 | high | 要能從 pprof 推回設計 |

## 3. 代理一覽

| 代理 | 模型／等級 | 工具 | 何時用 |
|---|---|---|---|
| `code-reviewer` | opus／high（核心路徑由呼叫方覆寫為 fable，純文件覆寫為 sonnet） | Read, Grep, Glob, Bash | 程式 PR；`/review-independent` |
| `architecture-reviewer` | opus／high | Read, Grep, Glob, Bash | 程式 PR；設計評分表 |
| `general-reviewer`（綜合審查） | 同 `code-reviewer` 的覆寫規則 | 同上 | 只改文件或治理檢查的 PR、第二輪起的差異複審。沒有自己的定義檔：`scripts/review-prompt.sh` 把 `code-reviewer` 與 `architecture-reviewer` 兩份清單接在一起 |
| `security-reviewer` | opus／high | Read, Grep, Glob, Bash | 動到 `.github/`、`.claude/`、帳本、種子、api、token、連線限制、依賴、部署、信任邊界的文件，或 `scripts/` 時 |
| `math-reviewer` | fable／high | Read, Grep, Glob, Bash | 動到 sim、帳本、結算或規則規格時 |
| `design-reviewer` | opus／high | Read, Glob, Bash | 動到畫面、HUD、樣式或美術時 |
| `judge` | opus／high（見上表覆寫條件） | Read, Grep, Glob | 原本要等擁有者決定的事（docs/handoff/12），紀錄寫進 `docs/decisions/` |
| `test-verifier` | haiku／low | Read, Grep, Glob, Bash | `/verify-pyramid`；收工前 |
| `perf-analyst` | opus／high | Read, Grep, Glob, Bash | `/perf-run`；L5 結果解讀 |
| `asset-reviewer` | sonnet／medium | Read, Glob, Bash | `/asset-review` |

所有代理都是唯讀（不給 Edit／Write）。Bash 的使用限制寫在代理提示詞中，並由 `.claude/settings.json` 的 deny 規則擋下 `git push`、`rm -rf` 等。代理 frontmatter 的 `model`、`effort` 會覆寫 session 的設定（references §5）。

## 4. 審查組合

`scripts/review-plan.sh` 依變更檔決定一個 PR 要哪些審查者、各用什麼模型，審查 workflow 與本機退路共用同一份判斷。依風險派、只審重要的；必須修的四種、第二輪起只派一份差異複審、第三輪還不過交裁決，都照 [docs/handoff/04](handoff/04-lanes.md)「審查流程」。第一輪：

| 變更範圍 | 審查者 |
|---|---|
| 程式 PR | `code-reviewer`（核心路徑 Fable、其他程式 Opus）、`architecture-reviewer`（Opus） |
| 只改文件，或只改治理與檢查（`scripts/`、`Makefile`、`*.mk`、`.claude/`） | 一份 `general-reviewer`（核心路徑 Fable、其他程式 Opus、純文件 Sonnet） |
| `.github/`、`.claude/`、帳本、種子、api、token、連線限制、依賴、部署、信任邊界的文件（交接 02、03、憲法），以及 `scripts/` | 加 `security-reviewer`（`scripts/` 全部加） |
| sim、帳本、結算、規則規格 | 加 `math-reviewer` |
| 前端 view／ui、美術、樣式 | 加 `design-reviewer` |

第二輪起（`review-plan.sh <清單> <輪次> <上一輪有必須修的審查者，逗號分隔，沒有寫 ->`，清單是上一輪之後的差異）只派一份：差異有數學推導的路徑用 `math-reviewer`，否則用 `general-reviewer`，都要看整個差異；差異碰到資安路徑、或上一輪資安有必須修時另加 `security-reviewer`。審查 workflow 不帶輪次，每次更新都照第一輪派。

每位審查者輸出「必須修／建議／疑問」三級；全部的「必須修」為 0 才可合併（`scripts/review-gate.sh`）。審查者只拿 PR 編號與固定範本 [`.github/review/prompt.md`](../.github/review/prompt.md)，自己讀差異、規格與 CI 結果，拿不到實作過程的對話（憲法第 10 條）。跳過風格，格式交給 linter。

## 5. 用量見底時的退路

| 情況 | 處置 |
|---|---|
| Fable 見底 | 核心路徑的審查與數學複核改用 Opus 5.5 `xhigh`，在 PR 標示「降級複核」，並登記到 [fable-queue.md](fable-queue.md) 待 Fable 補做；補做前該款遊戲只能以試營運上架（[D-2026-12-10-Z-03](decisions/2026-12-10-Z-03.md)） |
| Opus 見底 | 暫停核心路徑的新工作（sim、帳本、結算、同步、部署）；其餘實作改 Sonnet 5.5 `high`；審查不得低於撰寫者，所以核心路徑的 PR 排隊不合併 |
| Sonnet 見底 | 模式化工作改由 Opus `medium`（若還有）或暫停；Haiku 只做機械工作 |
| 整體用量到本週六成 | `xhigh` 全部降為 `high`；停掉 X、M；不開新遊戲 |
| 整體用量到本週八成 | 只做必做項目與已開 PR 的收尾 |

協調線每天向擁有者要一次 `/usage` 的數字；拿不到就在摘要寫「未取得」。
省用量的日常做法照舊：一個 session 一個交付項，做完 `/clear`；大檔用 `Grep` 定位再讀片段；驗證交給 Haiku 代理執行腳本，只回傳腳本產生的表。

## 6. 審查的執行方式與退路

**主要做法**：審查在 GitHub Actions 的 [`.github/workflows/review.yml`](../.github/workflows/review.yml) 執行，用訂閱的憑證（官方文件 code.claude.com/docs/en/github-actions，references §5）。

- 擁有者在本機執行 `claude setup-token`，把憑證存成 repo 秘密 `CLAUDE_CODE_OAUTH_TOKEN`；workflow 以 `claude_code_oauth_token` 傳入，需要 `id-token: write`。
- 憑證綁定執行 `setup-token` 的人；方案變動後若 action 失敗，重新產生憑證。審查的用量算進每晚閘門的用量數字。
- 只用官方 `anthropics/claude-code-action`，釘 commit SHA（登記在 references §4）；不用任何第三方分支或包裝。
- 只在 PR 開啟、更新、轉為待審時觸發，帶 `--max-turns` 與 job 逾時。
- 觸發事件是 `pull_request_target`：workflow 與審查範本都用基準分支的版本，PR 的檔案只 checkout 到 `pr-head/` 供閱讀，不執行任何 PR 分支的程式；PR 來自 fork 時不執行，草稿不執行。
- 憑證只存在 GitHub 秘密，只給審查 workflow 使用，不寫進 repo、不貼進對話。
- 不採用 API 金鑰（按量計費），只列為備用選項，預設不設定。

**退路（流程規則，不是技術保證）**：workflow 故障或用量吃緊時，由全新情境的本機子代理審查。提示用 `scripts/review-prompt.sh fallback <角色> <PR>` 產生，只給 PR 編號與檢查清單，工具只讀不改。結論貼成 PR 留言，第一行標示「流程審查，非 workflow」；README 也要如實說明哪些 PR 走了退路。

## 7. 規格階段的實際分工（已完成）

| 文件 | 模型 | 備註 |
|---|---|---|
| game-rules、netcode、protocol、proto、references、CONSTITUTION、AGENTS、CLAUDE | Fable 5.2 | 規則數學與同步模型 |
| README、frontend、backend、verification、static-analysis、lessons、art-direction、本檔、roadmap、設定檔草案、`.claude/` | Opus 5.5 | 因用量取捨由 Fable 切換 |

實作階段的實際使用紀錄填在 README「階段紀錄」。
