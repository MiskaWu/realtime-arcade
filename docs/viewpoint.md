# 觀點：AI 如何改變遊戲開發流程

> **草稿，待擁有者改寫。** 這一版由 AI 依 repo 內的證據起草，用第一人稱只是為了讀起來順；每個論點都連到檔案或結果檔，沒有證據的經歷與主張一律不寫。「待量」的意思是現在 repo 裡沒有數字，不估算。
> 規則：數字只引用結果檔或寫明怎麼數的；不寫倍數。純積分聲明：所有遊戲只用遊戲內積分，不儲值、不兌換、不碰現金。

## 先講結論

我用 AI 在一個 repo 裡做了三款不同形狀的博弈遊戲（即時射擊、牌桌、單次請求的老虎機），再加共用平台、營運後台與 GM 後台。我的觀點不是「AI 讓人變快」，而是：**AI 把產出變快之後，瓶頸移到了驗收、審查與錯誤不再發生的機制上。** 所以這個 repo 把力氣花在先訂驗收條件、讓沒看過實作的審查者把關、把每一類錯誤變成機器規則。

量到的幾個數字（出處都在結果檔，重跑方式寫在腳本開頭）：

- 規格到第一個可玩版本：搶記憶體 13.2 小時、百家樂 34.9 小時、老虎機 36.6 小時，見 [spec-hours.json](results/spec-hours.json)。這是作者時間的差，不是工作時間，三款的起點定義不完全相同，備註在檔內。
- 被門檻擋下的 PR：139 個 PR 中有 50 個被 CI 或審查擋下，另有 30 個關掉重切，見 [gate-stats.json](results/gate-stats.json)。限制：CI 紅含環境造成的失敗（其中 17 個發生時 main 本身也紅），審查結論是人工貼的，所以這個數字只是上限。

## 論點

### 1. AI 讓寫錯變快，所以要把驗收條件放在寫之前

AI 產出的速度不是瓶頸；沒有先訂的驗收條件，速度只會更快地產出錯誤。這個 repo 的做法是：開工前驗收條件就在 [docs/acceptance/](acceptance/README.md)（一項一檔，目前 102 項），PR 說明的「驗收條件」欄必須連到這些檔，且附上驗證指令的輸出，這由 [check-pr-evidence.sh](../scripts/check-pr-evidence.sh) 在 CI 檢查，憲法第 5、7 條是依據。

證據：被擋下的 PR 逐筆列在 [gate-stats.json](results/gate-stats.json)；每一筆是哪一條門檻擋的，要看該 PR 本身。我原本規劃過「故意違規的示範 PR」（改 proto 欄位編號、改 sim 不附測試、驗收欄留空），**沒有做成**，所以這裡不引用示範，只引用真實發生的。

### 2. 獨立審查抓得到作者看不見的問題

沒看過實作過程的審查者，會抓到作者自己的推理蓋住的缺口（憲法第 10 條）。證據有兩處：

- [2026-12-07 的交接文件](https://github.com/MiskaWu/realtime-arcade/blob/ba7a212e436d9349692e84684adfc03b551aa98f/docs/handoff.md)的 monorepo 驗收段：審查代理指出憲法第 13 條說「跨遊戲 import 都會被編譯器擋」，實際擋不到 `internal/` 外的共用目錄，於是補上 depguard 規則並用故意越界的暫存檔確認會擋。
- [gate-stats.json](results/gate-stats.json)：15 個 PR 的審查不通過，累計 25 輪；有的 PR 連續三輪不通過（例如 #62、#56、#45），第三輪還不過就交給[裁決紀錄](decisions/README.md)。

限制，必須直說：審查者與作者同屬 AI，可能有相同盲點；代理使用擁有者的 GitHub 身分，合併與上架的把關是流程規則加減速帶，不是技術隔離；審查 workflow 至今沒有成功啟動過，目前的審查是在本機派獨立 session 跑、結論手動貼回 PR，所以第 2 點的數字是人工整理的，不是機器產生的。

### 3. 錯誤要變成規則

同一類錯誤不該發生第二次。[lessons/](lessons/) 一條一檔，入口是 [lessons.md](lessons.md)；憲法第 11 條要求 `fix:` commit 帶 `Lesson:`，[check-lessons.sh](../scripts/check-lessons.sh) 核對。寫這句時（台北 2026-12-11）共 81 條，其中「已強制」36 條、「部分強制」41 條、「僅慣例」4 條，是數各檔的「狀態」欄得到的，會隨時間改變。

換句話說，將近一半的錯誤類別有完整的機器防線，另一半只擋得到一部分；[L-035](lessons/L-035.md) 把「部分強制」寫得很具體：守門被繞過的幾種寫法、擋不到的缺口追到哪張追蹤單。我認為誠實寫出缺口，比宣稱全部擋住更有用。

### 4. 用契約測試做語言與儲存遷移

把行為鎖在一組測試上，實作就可以換語言、換儲存。

- 語言：搶記憶體的 Go 伺服器與 TypeScript 前端共用同一批測試向量（[games/memory-rush/shared/testdata/](../games/memory-rush/shared/testdata/) 底下五份 `*_vectors.json`），Go 與 Vitest 各跑一次，見 [verification.md](verification.md)。
- 儲存：積分帳本有連接埠、記憶體轉接器與一組[契約測試](../platform/ledger/ledgertest)（[說明](../platform/ledger/README.md)）。**MongoDB 與 PostgreSQL 轉接器還沒有**，所以「同一組契約測試跑三個轉接器」目前只做到一個，待量。SQL Server 轉接器屬送審後的工作，不寫成已做。

### 5. 分層的憲法與規章如何讓量產不失控

全 repo 一份[憲法](../CONSTITUTION.md)（15 條，各條都寫「強制」欄指向機器手段或明說屬非確定性手段），每款遊戲一份規章（只能增加或收緊，例如[百家樂](../games/baccarat/RULES.md)、[老虎機](../games/slots/RULES.md)）。新增一款靠[腳手架](../scripts/new-game.sh)產生骨架，並在[待補清單](../scripts/conformance-pending.tsv)登記還缺的門檻；有待補項目的遊戲只能以試營運上架（憲法第 14 條）。

證據：老虎機與百家樂是在同一套憲法與腳手架下做的，各自從規格到可玩版本的時數見上方；兩款的樣本不足以談「邊際成本」，所以新增第二款時修改的引擎程式行數：**待量**；conformance 檢查擋下的 PR：**待量**（gate-stats 沒有按門檻種類分，不能由此推得）。

### 6. 程式品質靠機器門檻，不靠提醒

AI 容易用分支蔓延解決新情況；做法是把門檻寫進 lint 並把設計取向導向資料與策略。門檻與理由在 [static-analysis.md](static-analysis.md)，設計取向表在 [AGENTS.md](../AGENTS.md)。超標清單與豁免的到期日、突變測試分數與重複率的夜間結果：**待量**，repo 裡目前沒有可引用的結果檔。

### 7. 弱網路與斷線是上線前的驗收項，不是上線後的客訴

四種網路條件的[共用測試套件](../tools/netsim)已合併，各款接上進行中；演練時 bot 的總帳與伺服器的帳會由[演練工具](../tools/gameday)逐筆對帳。用租用雲端機器量到的容量與演練對帳結果：**待量**；共用主機上的數字不引用。

### 8. 誠實的限制

完整的一節在 [README](../README.md#已知限制)；這裡只列觀點層的三條：AI 角色沒有真實玩家資料、手感調校需要真人、生成素材的授權條件待查證。角色分工與各自的限制見 [roles.md](roles.md)。

## 對團隊的意思

如果把這套做法帶進團隊，我會要求的不是「用不用 AI」，而是三件事：驗收條件先於實作、審查者不看實作過程、每一類錯誤都有人負責把它變成機器規則（做不到的寫明缺口）。這三件事在這個 repo 裡各有一個可以點開看的實例（論點 1–3），也各有還沒做到的地方（見上面的「待量」與限制）。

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

## 草稿狀態

- 待擁有者改寫的地方：第一人稱的語氣、「對團隊的意思」的取捨、哪些限制要放到前面。
- 還在「待量」的項目：帳本的另兩個轉接器、新增第二款的引擎改動行數、conformance 擋下的 PR、品質門檻的夜間結果、租用機器的容量與對帳；有結果檔後逐項換成連結與數字。
- 工具對照表只有三列抽驗過，其餘 5 列只經一次摘要（見表前說明），請協調線處理。
