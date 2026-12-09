# 觀點：AI 如何改變遊戲開發流程（大綱，正文待量測）

狀態：**只有大綱**。正文等各工作線有量測結果後，由 Opus 5.5（high）撰寫。
規則：每個論點只能指向 repo 裡量到的數字或被擋下的 PR；不寫倍數；沒量到的寫「待量」，不估算。純積分聲明：所有遊戲只用遊戲內積分，不儲值、不兌換、不碰現金。

「待量」的意思是：該論點的證據來自還沒合併的工作線，現在沒有數字。

## 論點

### 1. AI 讓寫錯變快，所以要把驗收條件放在寫之前

- 主張：AI 產出速度不是瓶頸；沒有先訂的驗收條件，速度只會更快地產出錯誤。
- 要引用：被擋下的示範 PR（治理線合併後故意違規的三個：改 proto 欄位編號、改 sim 不附測試、驗收與證據欄留空）。連結：待量。
- 要引用：PR 範本的「驗收條件」欄非空檢查（`scripts/check-pr-evidence.sh`，已在 repo）。示範 PR 結果：待量。

### 2. 獨立審查抓得到作者看不見的問題

- 主張：沒看過實作過程的審查者，會抓到作者自己的推理蓋住的缺口。
- 已有的證據：[handoff.md](handoff.md) 的 monorepo 驗收段記載，審查代理找出憲法第 13 條的說法與實際強制手段不符（必須修 1 項），並用故意越界的暫存檔確認新規則會擋。
- 要引用：審查 workflow 上線後，各 PR 的「必須修」數量與被擋下的 PR 連結：待量。
- 要說明的限制：審查者與作者同屬 AI，可能有相同盲點；代理使用擁有者的 GitHub 身分，合併與上架的把關是流程規則加減速帶，不是技術隔離。

### 3. 錯誤要變成規則

- 主張：同一類錯誤不該發生第二次；每一類都要有機器防線。
- 已有的證據：[lessons/](lessons/) 一條一檔記錄了一類一類的錯誤（入口見 [lessons.md](lessons.md)；寫這句時編號到 L-017，數字會變，正文以當時為準），憲法第 11 條要求 `fix:` commit 帶 `Lesson:`。
- 要引用：記錄的錯誤中有幾條已有機器強制手段（由 `scripts/check-lessons.sh` 核對）：待量。

### 4. 用契約測試做語言與儲存遷移

- 主張：把行為鎖在一組測試上，實作可以換語言、換儲存，而不改行為。
- 已有的證據（語言）：搶記憶體的 Go 伺服器與 TypeScript 前端共用同一批測試向量（`games/memory-rush/shared/testdata/*_vectors.json`），Go 與 Vitest 各跑一次，見 [verification.md](verification.md)。
- 要引用（儲存）：積分帳本的連接埠加三個轉接器（記憶體、MongoDB、PostgreSQL）跑同一組契約測試：待量（帳本模組尚未合併）。
- 刻意不寫：SQL Server 轉接器屬送審後的工作，不寫成已做。

### 5. 分層的憲法與規章如何讓量產不失控

- 主張：全 repo 一份憲法，每款遊戲一份規章（只能增加或收緊），新增一款只需要通過 conformance 檢查，不需要修憲。
- 要引用：憲法條數與各條的機器強制手段（治理線合併後定稿）：待量（寫正文時才量，不在這裡寫死條數）。
- 要引用：新增一款遊戲從第一個規格 PR 到可玩 tag 的小時數（第二款老虎機是第一個樣本）：待量。
- 要引用：新增第二款時修改的引擎程式行數（資料不算）：待量。
- 要引用：conformance 檢查擋下的 PR：待量。

### 6. 程式品質靠機器門檻，不靠提醒

- 主張：AI 會用分支蔓延解決新情況；門檻要擋住它，設計取向要把它導向資料與策略。
- 要引用：品質門檻上線時量到的超標清單與豁免數量（附理由與到期日）：待量。
- 要引用：突變測試分數與重複率的夜間結果：待量。

### 7. 弱網路與斷線是上線前的驗收項，不是上線後的客訴

- 要引用：四種網路條件下的結果（誤判重連、去同步、輸入遺失、恢復時間）：待量。
- 要引用：用租用的雲端機器量到的容量與營運演練對帳結果；共用主機上的數字不引用：待量。

### 8. 誠實的限制

- 已知限制的完整一節放在 README；這裡只列觀點層的三條：AI 角色沒有真實玩家資料、手感調校需要真人、生成素材的授權條件待查證。
- 角色分工與各自的限制見 [roles.md](roles.md)。

## 工具對照

每一列都附官方文件網址，出處已登記在 [references.md](references.md)。查證日 2026-12-08：內容先由網頁擷取工具摘要取得；其中最關鍵的三項（claude-code-action 的訂閱權杖輸入名稱與 `id-token: write`、deployment environments 的必要審核者人數與一人核准即可、`buf breaking --against` 可指到 git 分支）已另外再讀一次頁面抽驗，三項都成立。其餘列只經一次摘要，尚未抽驗。

| 工作環節 | 用的工具 | 官方文件說了什麼（查證過的事實） | 出處 |
|---|---|---|---|
| 分工給專門代理 | Claude Code 子代理定義檔 | frontmatter 有 `model` 與 `effort` 欄位；`effort` 可填 low、medium、high、xhigh、max，可用等級依模型而定 | <https://code.claude.com/docs/en/sub-agents> |
| 收工前自動檢查 | Claude Code hooks | 有 `PostToolUse` 與 `Stop` 事件；`Stop` 的 hook 以 exit 2 結束時，Claude 不會停下，訊息成為繼續的理由 | <https://code.claude.com/docs/en/hooks> |
| 危險動作先問 | Claude Code 權限規則 | 有 allow、ask、deny 三種規則；評估順序為 deny、ask、allow，第一個符合的決定結果，所以 deny 優先 | <https://code.claude.com/docs/en/permissions> |
| 可重複的流程 | Claude Code skills | skill 是含 `SKILL.md` 的目錄；Claude 認為相關時會自己用，也可用 `/skill-name` 叫；自訂 slash command 已併入 skills | <https://code.claude.com/docs/en/skills> |
| PR 上的獨立審查 | `anthropics/claude-code-action`（GitHub Actions） | 訂閱權杖的輸入是 `claude_code_oauth_token`；範例 job 帶 `id-token: write`；`claude_args` 可傳 `--max-turns` 控制成本 | <https://code.claude.com/docs/en/github-actions> |
| 合併前必須綠燈 | GitHub rulesets | 有「合併前必須通過 status checks」的規則，可限定只接受特定 GitHub App 的檢查 | <https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets> |
| 綠燈後自動合併 | GitHub auto-merge | 需先在 repo 啟用；PR 要處於「尚未能立即合併」的狀態；操作者需 write 權限；可選 squash | <https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/automatically-merging-a-pull-request> |
| 上架前人工核准 | GitHub deployment environments | 可設定必要審核者（最多 6 位，一人核准即可）；核准前 job 不會執行 | <https://docs.github.com/en/actions/managing-workflow-runs-and-deployments/managing-deployments/managing-environments-for-deployment> |
| 協定不破壞舊用戶端 | `buf breaking` | 把目前的 schema 與較早版本比對，回報破壞性變更；基準以 `--against` 指定，可指到 git 分支 | <https://buf.build/docs/breaking/> |
| 畫面測試與錄影 | Playwright | 設定項 `use.video` 與 `use.trace` 有 `on`、`off`、`retain-on-failure` 等值 | <https://playwright.dev/docs/test-use-options> |
| 無障礙檢查 | `@axe-core/playwright` | 官方無障礙測試頁的範例依賴此套件的 `AxeBuilder` | <https://playwright.dev/docs/accessibility-testing> |
| 部署不留長效金鑰 | GitHub OIDC 加 `aws-actions/configure-aws-credentials` | OIDC 讓 workflow 存取 AWS 時不必把 AWS 憑證存成長效的 GitHub secrets | <https://docs.github.com/en/actions/security-for-github-actions/security-hardening-your-deployments/configuring-openid-connect-in-amazon-web-services> |

### 刻意沒有寫進對照表的

- 生成美術的工具（easel、Codex）、設計稿的 Design 產物：這次沒有查到可引用的公開官方文件，所以不寫。有出處再補。
- 各模型的能力與用量比較：沒有可重現的量測，不寫。
- GitHub 分支保護（舊制）專頁：只查證了 rulesets，不寫分支保護。

## 待辦（寫正文之前）

1. 等治理線、地基線、平台線、老虎機線合併，逐項把「待量」換成連結與數字。
2. 請協調線抽驗尚未抽驗的 5 列。
3. 全文一頁；不寫倍數。
