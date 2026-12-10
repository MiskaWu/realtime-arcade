# 一個人加 AI 扮演了哪些角色

這份是誠實的角色清單：一個人（專案擁有者）加數個 AI 模型，在這個 repo 裡各自頂了哪些專業、留下什麼、受什麼門檻管、以及真實團隊的專職做得更好的地方。

讀法：

- 「產出」欄有連結的，是已經在 repo 裡的檔案；寫「規劃中」的，是還沒合併的工作，合併後才補連結，**不能當成已完成**。
- 「誰做的」欄寫的是 repo 現有文件記載的分工。AI 模型寫模型名；「人」指專案擁有者。
- 「門檻」欄寫的是擋住壞東西的機制。沒有機器門檻的，直接寫沒有。
- 本頁只談角色，不談成效；數字與被擋下的 PR 在 [viewpoint.md](viewpoint.md)（草稿，待量的項目在文末列出）。

純積分聲明：所有遊戲只用遊戲內積分，不儲值、不兌換、不碰現金。

## 角色表

| 專業 | repo 裡的產出 | 誰做的 | 門檻 | 真實團隊的專職會做得更好的地方 |
|---|---|---|---|---|
| 遊戲企劃與數值 | [game-rules.md](../games/memory-rush/docs/spec/game-rules.md)（規則、RTP 證明）。老虎機、百家樂的企劃書與規格：規劃中 | AI 起草（記載見下方「待確認」）；方向與取捨由人拍板 | RTP 理論值以窮舉或解析驗證；數學規格另交獨立複核 | 數值設計師有真實玩家資料與市場經驗，知道哪種手感留得住人；AI 只有規格推導，沒有玩家行為資料 |
| 伺服器工程 | `games/memory-rush/internal/`（確定性模擬、房間、配對、API、落庫，見 [backend.md](backend.md)） | Claude Opus 5.5（Claude Code，無人值守） | L0–L4 驗證金字塔、黃金重播、憲法第 2、5 條的機器檢查（[verification.md](verification.md)） | 資深伺服器工程師對線上事故與容量的直覺；這裡的壓測只在單機量過（[handoff.md](handoff.md) 的壓測段） |
| 網路同步 | [netcode.md](../games/memory-rush/docs/spec/netcode.md)、[protocol.md](../games/memory-rush/docs/spec/protocol.md) | AI 起草規格（記載見下方「待確認」）；實作 Claude Opus 5.5 | Go 與 TypeScript 共用測試向量；前端與伺服器每秒雜湊對照 | 真實手機與真實網路上的調校；目前沒有真人在弱網路上試玩的手感資料（延後項目） |
| H5 前端 | `games/memory-rush/web/`（預測、回滾、驗牌）、[frontend.md](frontend.md) | 前端與 Playwright 規格交給 Opus 子代理（見 README 階段紀錄） | ESLint、tsc、Vitest、Playwright | 畫面目前是程式繪製的占位；前端美術與動畫手感，專職人員明顯更好 |
| 資料庫與帳本 | `games/memory-rush/db/migrations/`；積分帳本模組（`platform/ledger`）：規劃中 | Claude Opus 5.5 | 帳本不變量性質測試（規劃中，見 viewpoint 大綱） | 專職 DBA 對正式環境的備份、遷移演練與容量規劃 |
| 測試與品質 | [verification.md](verification.md)、[static-analysis.md](static-analysis.md)、[lessons.md](lessons.md) | Claude Opus 5.5；驗證腳本只執行並轉貼，由 `test-verifier` 代理負責 | 憲法第 7 條：宣稱完成必附指令與輸出；`check-lessons.sh` | 專職 QA 會做探索式測試與真機相容性測試；這裡的測試都是從規格推導的自動測試 |
| 獨立審查 | [`.claude/agents/`](../.claude/agents/)（`code-reviewer`、`security-reviewer` 等定義） | 審查代理（Claude Opus 5.5，high）；人不審每一行 | 審查者沒看過實作過程、不改檔；「必須修」為 0 才算過 | 審查者與作者同屬 AI，可能有相同盲點；真實團隊的人類審查者帶來不同的經驗與直覺 |
| 資安 | `security-reviewer` 代理；token、限流、輸入驗證等見 [backend.md](backend.md) | Claude Opus 5.5 | 驗證金字塔的惡意輸入測試；金鑰掃描（`scripts/check-no-secrets.sh`） | 專職資安人員的滲透測試與威脅建模經驗；這裡沒有外部滲透測試 |
| UI／UX 設計 | 版面稿、狀態稿、設計符記：規劃中 | 規劃：Claude 設計能力出稿，人核准 | 規劃：UI 檢查（重疊、觸控目標、無障礙）進 CI | 專職設計師的品味、使用者研究、品牌一致性；AI 出的稿需要人看過 |
| 美術 | [art-direction.md](../games/memory-rush/docs/art-direction.md)（方向）；素材：延後，目前為程式繪製占位 | 規劃：AI 生圖（easel），風格由人在面板核准 | `asset-reviewer` 代理依自審清單檢查；風格核准只能由人按 | 專職美術的風格統一、原創性與授權清晰度；AI 生成素材的授權條件仍待查證 |
| 部署與維運 | 部署包、workflow：規劃中 | 規劃：Claude Opus 5.5 | 規劃：部署只經 CI 的短效身分、正式環境需人按核准 | 專職 SRE 的值班、事故處理與容量經驗；這裡沒有值班 |
| 營運分析 | 營運後台（唯讀）：規劃中 | 規劃：Claude Opus 5.5 與 Sonnet 5.5 | 規劃：每個數字可點開看來源 | 營運分析師懂真實玩家分群與留存；後台的玩家資料目前會標示為「模擬族群」 |
| 技術主管與專案管理 | [CONSTITUTION.md](../CONSTITUTION.md)、[AGENTS.md](../AGENTS.md)、[handoff.md](handoff.md) | 人（取捨、拍板、試玩、核准上架）；協調代理負責整合 | 憲法修改需人核准；上架需人試玩後核准（規劃，尚未建立） | 真實團隊有多個人互相挑戰決定；這裡的決定最終集中在一個人身上 |
| 技術文件 | README、本頁、[adr/](adr/) | 文件線（Claude Sonnet 5.5）起草；觀點文目前只有大綱，正文由 Opus 5.5 撰寫：規劃中 | 連結存在檢查；首屏不得有 TBD | 專職技術寫手對讀者的判斷更準；這裡的文件由寫的人和 AI 自己校對 |

## 待確認

- 「搶記憶體」規格階段的撰寫分工：README「這個專案是怎麼做出來的」與 [ai-workflow.md](ai-workflow.md) 第 7 節對「誰寫了哪些文件」說法相反，詳見 [handoff.md](handoff.md)「等擁有者」的「三個問題」。本頁在上表只寫「AI 起草」，沒有指名模型；等擁有者確認哪份正確，再由協調線補上。

## 這個分工的限制

- 所有 AI 角色使用擁有者的 GitHub 身分。規劃中的把關（合併由獨立審查代理與 CI、上架由擁有者試玩後核准）都屬流程規則加減速帶，不是技術隔離；目前審查是手動派出的審查代理，還沒有 workflow。
- 人只做四件事：拍板方向、核准風格、試玩、核准上架。其餘都由 AI 角色在機器門檻之內完成；沒有機器門檻的地方，品質靠審查代理（目前為手動派出），那是非確定性的第二道防線。
