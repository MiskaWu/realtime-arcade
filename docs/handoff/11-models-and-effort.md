# 11 模型與思考等級、平行度、用量退路

可用模型：Claude Fable 5.2、Claude Opus 5.5、Claude Sonnet 5.5、Claude Haiku 5.5。等級：low、medium、high、xhigh、max。
這份對照表取代 `docs/ai-workflow.md` 現有的分工表與「開發途中不用 Fable」的規則；治理線要把該檔改成與本檔一致，並更新各代理定義檔的 `model` 與 `effort`。
用量：我沒有你方案的實際額度數字，以下是相對取捨【推論】；以 `/usage` 的實測為準。

## 原則

1. 錯了最貴、而且錯了很難發現的工作用最強的模型：數學、同步、帳本、核心路徑的審查、高風險裁決。
2. 審查者的模型不低於撰寫者；核心路徑盡量用與撰寫者不同的模型，降低相同盲點。
3. 有測試與 lint 兜底的模式化工作用較省的模型。
4. 機械工作（跑驗證、格式、改名、彙整）用最省的模型。
5. 等級先用表中的值；同一問題兩輪沒解決才升一級並記錄。`max` 只在人工介入時手動使用，不寫進設定。
6. 派子代理時明確指定模型與等級，不沿用預設。

## 對照表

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
| W 文件：觀點文 | Opus 5.5 | high | 論點品質直接給主管看 |
| lint 修正、格式、改名 | Haiku 5.5 | low | 機械性 |

### 設計與美術

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| UX：版面、狀態稿、符記 | Opus 5.5 | high | 設計判斷；要看圖 |
| UX：`ui-kit` 元件實作 | Sonnet 5.5 | medium | 依稿實作 |
| ART：提示詞、自檢、素材審查 | Opus 5.5 | medium | 要看圖比對風格；圖本身由 Codex 產生，走另一份額度 |
| `asset-reviewer` | Sonnet 5.5 | medium | 清單式檢查 |
| `design-reviewer` | Opus 5.5 | high | 逐畫面比對設計稿，要看圖 |

### 審查、驗證、裁決

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| PR 獨立審查：sim、帳本、結算、協定、platform、同步 | Fable 5.2 | high | 核心路徑；與撰寫者（Opus）不同模型 |
| PR 獨立審查：其餘程式 | Opus 5.5 | high | 不低於撰寫者 |
| PR 獨立審查：純文件、素材清單 | Sonnet 5.5 | high | 風險低 |
| 綜合審查 `general-reviewer`（只改文件或治理檢查的 PR；第二輪起沒有數學推導改動的差異複審） | 同 `code-reviewer`：核心路徑 Fable 5.2、其他程式 Opus 5.5、純文件 Sonnet 5.5 | high | 程式與架構兩份清單由一份審查做，省掉一份；派法見 `04`「審查流程」 |
| `architecture-reviewer`（設計評分表） | Opus 5.5 | high | 判斷模式與耦合 |
| `math-reviewer` | Fable 5.2 | high | 推導錯誤最難發現；第二輪起有數學推導改動時，由它做唯一一份差異複審 |
| `security-reviewer` | Opus 5.5 | high | 碰到帳本、種子、token、連線限制、workflow 與權限、對外 API、部署、依賴、信任邊界的文件時派；`scripts/` 全部派。第二輪起差異碰到這些路徑、或上一輪資安有必須修時也派（`04`「審查流程」） |
| 紅隊 | Opus 5.5 | xhigh | 要有創意地找破口。不用 Fable：它的安全防護可能拒絕攻擊性的測試請求【推論】 |
| `test-verifier` | Haiku 5.5 | low | 只執行腳本並原樣轉貼 |
| 裁決代理：一般 | Opus 5.5 | high | 要快、要一致 |
| 裁決代理：涉及數學、同步模型、架構邊界，或兩個選項很接近 | Fable 5.2 | high | 錯了最貴 |
| 每晚摘要：蒐集資料 | Haiku 5.5 | low | 機械性 |
| 每晚摘要：撰寫與套用閘門 | Sonnet 5.5 | medium | 要準確、不粉飾；數字來自腳本 |
| 查證：版本、API 欄位 | Haiku 5.5 | low | 查一個事實 |
| 查證：雲端限制、授權條款、工具行為 | Sonnet 5.5 | medium | 要讀文件並比對 |
| `perf-analyst` | Opus 5.5 | high | 沿用現行設定 |

## 用量見底時的退路

| 情況 | 處置 |
|---|---|
| Fable 見底 | 核心路徑的審查與數學複核改用 Opus 5.5 `xhigh`，在 PR 標示「降級複核」，並登記到 `docs/fable-queue.md` 待 Fable 補做；補做前該款遊戲只能以試營運上架（2026-12-10 擁有者決定，D-2026-12-10-Z-03） |
| Opus 見底 | 暫停核心路徑的新工作（sim、帳本、結算、同步、部署）；其餘實作改 Sonnet 5.5 `high`；審查不得低於撰寫者，所以核心路徑的 PR 排隊不合併 |
| Sonnet 見底 | 模式化工作改由 Opus `medium`（若還有）或暫停；Haiku 只做機械工作 |
| 整體用量到本週六成 | `xhigh` 全部降為 `high`；停掉 X、M；不開新遊戲 |
| 整體用量到本週八成 | 只做必做項目與已開 PR 的收尾 |

協調線每天向擁有者要一次 `/usage` 的數字；拿不到就在摘要寫「未取得」。

## 審查的執行方式與憑證

**主要做法（已查證官方文件 code.claude.com/docs/en/github-actions）**：審查在 GitHub Actions 執行，用訂閱的憑證。

- 在本機執行 `claude setup-token` 產生憑證，存成 repo 秘密 `CLAUDE_CODE_OAUTH_TOKEN`。
- workflow 以 `claude_code_oauth_token: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}` 傳入，並需要 `id-token: write` 權限。
- 它用的是你的 Claude 訂閱用量，不走 API 計費。
- 注意：憑證綁定執行 `setup-token` 的那個人（單人 repo 沒問題）；有回報指出方案升級後 action 會失敗，方案有變動就重新產生憑證。
- 審查的用量會算進每晚閘門的用量數字。
- **合規界線（寫死）**：只用官方 `anthropics/claude-code-action`（釘 commit SHA），不得用任何第三方分支或包裝；只在 PR 開啟與更新時觸發，帶 `--max-turns` 與 job 逾時，維持一般個人用量。憑證只存在 GitHub 秘密，不寫進 repo、不貼進對話；GitHub 不會把秘密交給 fork 來的 PR。

**退路（只是流程規則，不是技術保證）**：workflow 故障或用量吃緊時，由一個全新的本機子代理審查。固定的審查範本只給它 PR 編號與檢查清單，它自己讀差異；工具只讀不改。這種審查要在 PR 留言標示「流程審查，非 workflow」，README 也要如實說明。

**不採用**：API 金鑰。你希望盡量不用按量計費的 API，所以只列為備用選項，預設不設定。

不論哪種做法：workflow 使用基準分支的版本，不執行 PR 分支的程式；PR 來自 fork 時不執行；憑證只給審查 workflow 使用。

## 要同步修改的檔案（治理線）

- `docs/ai-workflow.md`：原則、分工表、代理一覽、用量取捨，全部改成本檔的內容；第 1 節第 2 條作廢。
- `.claude/agents/*.md`：`model`、`effort` 照本表；新增 `math-reviewer`、`architecture-reviewer`、`design-reviewer`、`judge`。
- `CLAUDE.md`：刪掉「開發途中不用 Fable」，改指向 `docs/ai-workflow.md`。
- `docs/fable-queue.md`：改為「Fable 見底時的降級複核待辦」。
