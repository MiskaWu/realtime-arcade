# AI 開發流程：模型與思考等級分工

本檔決定「哪種工作交給哪個模型、用什麼思考等級」。模型別名、等級與單價的事實見 [references.md](references.md) §5；代理定義在 [`.claude/agents/`](../.claude/agents/)；流程技能在 [`.claude/skills/`](../.claude/skills/)。

## 1. 原則

1. **預設偏省**。使用者的用量有限：模式化工作預設 Sonnet 5.5 + `medium`；只有「錯了最貴、而且錯了很難發現」的工作才往上升。官方對等級的說明：`medium` 適合範圍清楚的日常功能，`high` 適合驗證重要、邊界多的工作（references §5）。
2. **Fable 5.2 不在開發途中使用，先登記、最後統一處理**（使用者 2026-12-05 決定：擔心用量不夠）。原本要交給 Fable 的工作（改規則數學、改同步模型、兩輪修不掉的去同步），由 Opus 5.5 `xhigh` 做出暫行結論讓開發繼續，同時登記到 [fable-queue.md](fable-queue.md)；收尾時依剩餘用量由 Fable 5.2 `high` 逐項複核。派子代理時不得指定 `fable`。
3. **便宜的工作給便宜的模型**：lint 修正、格式化、執行驗證腳本這類機械工作用 Haiku 5.5。
4. **審查者獨立**：審查代理不看實作對話，只看 diff、規格與測試結果（憲法第 10 條）；審查用的模型不低於撰寫用的模型。
5. **等級是旋鈕不是身分**：先用表中等級；同一問題兩輪沒解決才升一級（`high` → `xhigh`），並記錄。`xhigh` 花費較高、收益不穩，要有升級理由才用。`max` 只能在當前 session 手動切換，不寫進設定。
6. **證據比模型重要**：任何等級的產出都要附指令與輸出（憲法第 7 條）。
7. **證據表由腳本產生，不由模型轉述**：驗證結果表由 `scripts/verify-report.sh` 依每條指令的結束碼產生（規格見 [verification.md](verification.md)「證據表」）；代理只負責執行並原樣轉貼。模型摘要測試輸出會漏報失敗，而這份表是合併的依據。

## 2. 分工表

| 工作 | 模型 | 等級 | 理由 |
|---|---|---|---|
| 架構與規格（規則數學、同步模型、協定破壞性決策） | Opus 5.5（暫行） | xhigh | 錯一次要重寫黃金重播、驗牌與前後端。依原則 2 先由 Opus 決定讓開發繼續，同時登記 Fable 待辦，收尾時由 Fable 5.2 `high` 複核 |
| 架構與規格（一般增修、治理文件） | Opus 5.5 | high | 有既有規格可對照，Opus 足夠 |
| monorepo 結構變更、平台抽取 | Opus 5.5 | high | 影響所有遊戲的邊界；有編譯器、depguard 與各遊戲 L0–L4 兜底 |
| sim 核心（Step、命中掃掠、帳本、PRF） | Opus 5.5 | high | 確定性與定點運算的錯很隱蔽，但有 L1/L2 把關；同一問題兩輪未解再升 `xhigh` |
| netcode（時鐘、預測/回滾、重連、雜湊） | Opus 5.5 | high | 狀態機多、邊界條件多 |
| 一般除錯（有重現步驟的 bug） | Opus 5.5 | high | 官方建議修既有程式的 bug 用 `high` |
| 疑難除錯（去同步、race、洩漏查不到根因） | Opus 5.5 | xhigh | `high` 兩輪未解才到這裡；再兩輪未解就登記 Fable 待辦（附重現種子與 trace），能繞過就先繞過，繞不過就回報人 |
| 一般功能（api、match、store、bot、Makefile） | Sonnet 5.5 | medium | 模式化工作，有測試與 lint 兜底 |
| 前端 UI（HUD、結算、驗牌畫面、特效） | Sonnet 5.5 | medium | 規格在 art-direction；靠 L4 與截圖驗收 |
| 前端 state/net 層 | Opus 5.5 | medium | 與 Go 逐位元一致的部分（雜湊、PRF、路徑） |
| 測試撰寫（從規格推導） | Sonnet 5.5 | high | 測試要從規格而非實作推導，需要讀懂規格的細節 |
| sim 性質測試、黃金情境設計 | Opus 5.5 | high | 決定什麼「該被證明」 |
| 程式審查（sim、room、proto） | Opus 5.5 | high | `code-reviewer` 代理；獨立情境 |
| 程式審查（其他） | Sonnet 5.5 | high | 同一代理以 `model` 參數覆寫 |
| 安全審查（token、限流、輸入驗證、依賴） | Opus 5.5 | high | `security-reviewer`。這個規模的 token、限流與輸入驗證 Opus 足夠。安全分類器各模型都有（Opus 5.5 含資安類，references §5），不是選模型的理由 |
| 效能分析（profile、壓測解讀） | Opus 5.5 | high | `perf-analyst`；要能從 pprof 推回設計 |
| 驗證執行（跑 L0–L5） | Haiku 5.5 | low | `test-verifier`；只執行 `scripts/verify-report.sh` 並原樣轉貼它產生的表（原則 7） |
| 文件（README 更新、註解、lessons 條目） | Sonnet 5.5 | low | 有範本 |
| 素材生成提示詞微調 | Sonnet 5.5 | medium | 依 art-direction §10 |
| 素材審查 | Sonnet 5.5 | medium | `asset-reviewer`；看圖並跑自動檢查 |
| lint 修正、格式、改名 | Haiku 5.5 | low | 機械性工作 |

## 3. 代理一覽

| 代理 | 模型／等級 | 工具 | 能改檔？ | 何時用 |
|---|---|---|---|---|
| `code-reviewer` | opus／high | Read, Grep, Glob, Bash | 否 | 每個 PR；`/review-independent` |
| `test-verifier` | haiku／low | Read, Grep, Glob, Bash | 否 | `/verify-pyramid`；收工前 |
| `perf-analyst` | opus／high | Read, Grep, Glob, Bash | 否 | `/perf-run`；L5 結果解讀 |
| `security-reviewer` | opus／high | Read, Grep, Glob, Bash | 否 | 動到 `api`、token、限流、依賴時 |
| `asset-reviewer` | sonnet／medium | Read, Glob, Bash | 否 | `/asset-review` |

所有代理都是唯讀（不給 Edit／Write）。Bash 的使用限制寫在代理提示詞中（只跑檢查與測試指令），並由 `.claude/settings.json` 的 deny 規則擋下 `git push`、`rm -rf` 等。代理 frontmatter 的 `model`、`effort` 會覆寫 session 的設定（references §5）。

## 4. 獨立審查怎麼做

1. 實作 session 完成後 `/review-independent [範圍]`；技能以 `context: fork` 在分叉情境執行 `code-reviewer`，看不到主對話歷史（2026-12-05 實測，見 references §5「子代理的模型」）。
2. 審查者拿到：`git diff main...HEAD`、相關規格章節、L0–L3 結果。拿不到：實作過程的對話與推理。
3. 審查清單第一項：有沒有證據、證據是否對應這次的 diff。其次：規格一致性、不變量、併發、錯誤處理、測試是否從規格推導。**跳過風格**（格式交給 linter）。
4. 輸出分「必須修／建議／疑問」三級；「必須修」為零才可合併。結論貼進 PR。

## 5. 一個典型交付項的流程

```mermaid
sequenceDiagram
    participant H as 人
    participant M as 主 session（Sonnet/Opus）
    participant V as test-verifier（Haiku）
    participant R as code-reviewer（Opus）
    H->>M: roadmap 的一個交付項
    M->>M: 讀規格 → 寫失敗測試 → 實作（hook 自動格式化/型別檢查）
    M->>V: /verify-pyramid
    V-->>M: 證據表（腳本產生，原樣轉貼）
    M->>R: /review-independent
    R-->>M: 必須修 / 建議 / 疑問
    M->>M: 修正；遇到一類 bug → /lesson；要 Fable 的 → 登記 fable-queue
    M-->>H: 摘要 + 證據 + 審查結論
    H->>H: 核准合併
```

## 6. 用量與速度取捨

官方 API 單價（每百萬 token，輸入／輸出，美元）：Fable 5.2 8／40、Opus 5.5 4／20、Sonnet 5.5 2／10、Haiku 5.5 0.1／0.5（references §5）。訂閱方案的額度怎麼扣沒有公開比例，以 `/usage` 為準；Fable 在部分方案改扣另外付費的用量點數，`/model` 選單會標示。

| 取捨 | 做法 |
|---|---|
| 省用量 | 一個 session 一個交付項，做完 `/clear`；大檔用 `Grep` 定位再讀片段；驗證交給 Haiku 代理執行腳本，只回傳腳本產生的表 |
| 省時間 | 可平行的審查（code + security）同時派出；L0 用 `verify-fast` 子集 |
| 升級時機 | 同一問題兩輪未解 → 升一級等級；再兩輪 → 登記 Fable 待辦、先做別的 |
| 降級時機 | 有清楚範本、已有測試兜底、錯了會被 L0/L1 立刻抓到的工作 |
| 用量見底 | 優先保留：sim 核心、netcode、審查。可延後：素材、文件潤飾、Python bot、驗牌二級、Fable 待辦複核 |

## 7. 規格階段的實際分工（已完成）

| 文件 | 模型 | 備註 |
|---|---|---|
| game-rules、netcode、protocol、proto、references、CONSTITUTION、AGENTS、CLAUDE | Fable 5.2 | 規則數學與同步模型 |
| README、frontend、backend、verification、static-analysis、lessons、art-direction、本檔、roadmap、設定檔草案、`.claude/` | Opus 5.5 | 因用量取捨由 Fable 切換 |

實作階段的實際使用紀錄填在 README「階段紀錄」。
