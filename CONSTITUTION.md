# 專案憲法

這裡只放**不可違反**的原則。每一條都有「為什麼」與「如何被機器強制」；沒有機器強制手段的原則不寫進來，改放 [AGENTS.md](AGENTS.md) 當作慣例。
修憲程序在最後一節。

強制手段的分級（依 Claude Code 官方文件的區分，見 [docs/references.md](docs/references.md) §5）：

- **確定性**：linter、測試、CI、Claude Code 的 hook 與 deny 規則——不管誰寫、不管模型怎麼想，都會執行。
- **非確定性**：CLAUDE.md、skill、審查代理——模型通常會照做，但不保證。只當第二道防線。

## 第 1 條　伺服器權威

所有判定（開火成立、命中、擲骰、派彩、行情、分數）只在伺服器發生；用戶端只送意圖。

- **為什麼**：用戶端在玩家手上，任何放在用戶端的判定都可以被改。
- **強制**：協定中不存在可由用戶端宣告結果的訊息（`buf lint` + 審查清單）；L3 以惡意 bot 送出非法角度、超速開火、偽造 `client_seq`，斷言全數被拒且籌碼不變。

## 第 2 條　sim 是純函式

`internal/sim` 零 I/O、零時鐘、零 goroutine、零浮點、零全域可變狀態；輸出只由 `(seed, 輸入序列)` 決定。

- **為什麼**：可重播、可驗牌、可做黃金回歸、可編成 WebAssembly 在瀏覽器重跑，全都建立在這一條上。
- **強制**：depguard 白名單（只允許少數純計算的標準庫套件）；`scripts/check-sim-purity.sh` 搜尋 `float32`、`float64`、`go ` 敘述、`map` 走訪；L1「同種子同輸入同雜湊」測試以 `-count=20 -race` 執行；`testing.AllocsPerRun` 鎖定穩態 `Step` 的配置次數。

## 第 3 條　籌碼守恆、餘額非負、RTP 可測

任何 tick 結束時 `Σ chips + escrow + house = 4000`；`chips ≥ 0`；每次命中的期望派彩為押注的 96%。行情不得影響這本帳。

- **為什麼**：這是博弈類遊戲的底線，也是本作品要展示的數學嚴謹度。論證見 [docs/spec/game-rules.md](docs/spec/game-rules.md) §10。
- **強制**：L1 性質測試（每 tick 檢查不變量）、擲骰函式的窮舉測試（對 10^6 個可能的擲骰值逐一加總，結果必須恰為 96%）、統計收斂測試（容許誤差由變異數推導）；depguard 禁止 `sim/ledger`、`sim/combat` import `sim/market`。

## 第 4 條　協定只做向後相容變更

`memoryrush.v1` 內不得有破壞性變更；不相容就開 `v2`。

- **為什麼**：H5 用戶端有快取、有多語言實作（Go／TypeScript／Python），舊版一定會存在。
- **強制**：CI 的 `buf breaking`（`FILE` 類別，對 `main` 比較）；產生碼漂移檢查（`make proto` 後 `git diff --exit-code`）。

## 第 5 條　規格先於實作，測試先於實作

改行為之前先改規格；寫實作之前先寫會失敗的測試。規則數值只有一個來源（game-rules.md）。

- **為什麼**：AI 寫程式很快，寫錯也很快。規格與測試是唯一能讓「快」不變成「快速累積錯誤」的東西。
- **強制**：CI 檢查「動到 `internal/sim/` 非測試檔的變更，同一個 PR 必須動到 `_test.go` 或 `testdata/`」；黃金重播檔受 Claude Code deny 規則保護，只能經 `make golden-update` 更新且該指令需人工確認；`rules_version` 與黃金檔表頭不一致時 L2 直接失敗。

## 第 6 條　沒有驗證就不合併

每個變更必須通過它所觸及範圍對應的驗證層（L0–L4 為合併門檻）。「看起來對」不算。

- **為什麼**：見第 5 條。
- **強制**：CI 必要檢查；Claude Code 的 `Stop` hook 在收工前執行 `make verify-fast`，失敗就把輸出丟回去讓它繼續修；`main` 分支保護（上線 GitHub 後設定，見 roadmap）。

## 第 7 條　AI 產出必附證據

宣稱「完成」「通過」「變快了」時，必須附上執行的指令與其輸出（或截圖、profile 檔路徑）。

- **為什麼**：官方最佳實務明講：只說「測試都過了」資訊量很低；無人看著的 session，證據是唯一依據。
- **強制**：PR 範本的「證據」欄為必填（CI 檢查非空）；`/verify-pyramid` skill 的輸出格式固定為指令＋結果表；審查代理的清單第一項就是「有沒有證據、證據是否對應這次的 diff」。

## 第 8 條　效能數字必附量測環境

任何效能數字都要同時記錄：硬體、作業系統、Go 版本、commit、指令、負載參數、量測時間。沒量過的寫 TBD，不寫估計值冒充。

- **為什麼**：沒有環境的數字無法重現，也無法在面試中被追問。
- **強制**：壓測腳本自動輸出 `perf/results/<日期>-<commit>.json`，內含環境欄位；README 指標表由腳本從該 JSON 產生，CI 檢查表格與最新結果檔一致；Markdown 檢查禁止在 `README.md` 指標表中出現沒有對應結果檔的數字。

## 第 9 條　版本與外部事實必附來源

工具版本、API 行為、外部事實都要有來源連結，集中在 [docs/references.md](docs/references.md)；查不到就標「未查證」。

- **為什麼**：模型的記憶會過期。本專案在撰寫規格時就查到好幾處與記憶不同的現況（例如 TypeScript 7 不含編譯器 API、`goroutineleak` 已正式可用）。
- **強制**：CI 檢查設定檔中的釘選版本與 `docs/references.md` 一致（`scripts/check-versions.sh`）；依賴更新 PR 必須同時改該檔。

## 第 10 條　審查者獨立於撰寫者

程式審查由沒有看過實作過程的獨立代理執行，且不能修改檔案。

- **為什麼**：看過推理過程的審查者會被同一套推理說服。
- **強制**：審查代理的工具只有 `Read, Grep, Glob, Bash`（唯讀指令），由 Claude Code 強制；`/review-independent` 以分叉情境執行；PR 範本要求貼上審查代理的結論。

## 第 11 條　錯誤要變成規則

每遇到一類 bug，就記錄到 [docs/lessons.md](docs/lessons.md)，並盡可能補成 lint 規則、測試或 CI 檢查。

- **為什麼**：同一類錯誤犯第二次，是流程的錯。
- **強制**：修 bug 的 commit（`fix:` 開頭）必須在訊息中引用 `Lesson: L-xxx` 或註明 `Lesson: none（理由）`，由 commit-msg hook 檢查；CI 檢查 lessons.md 中狀態為「已強制」的條目所指向的規則或測試確實存在。

## 第 12 條　無金流、無品牌、無真人

純積分遊戲：不得加入儲值、兌換、廣告變現或任何金流。素材不得出現真實品牌名稱、商標或真實人物。

- **為什麼**：這是作品集，不是營運產品；也避免侵權。
- **強制**：依賴白名單（gomodguard／knip 檢查不得引入金流 SDK）；素材審查清單與 `asset-reviewer` 代理；README 聲明。

## 修憲程序

1. 提出修正案：說明要改哪一條、為什麼、替代的強制手段是什麼。
2. 由專案擁有者（人）核准；AI 不得自行修憲。`CONSTITUTION.md` 受 Claude Code `ask` 規則保護，編輯前一定會詢問。
3. 同一個 commit 內更新對應的機器強制手段。
