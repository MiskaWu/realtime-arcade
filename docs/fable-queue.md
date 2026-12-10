# Fable 用量見底時的降級複核待辦

Fable 5.2 用量見底時，原本該由 Fable 做的核心路徑審查與數學複核，先改由 Opus 5.5 `xhigh` 做（降級複核），再登記在這裡等 Fable 補做。
規則見 [ai-workflow.md](ai-workflow.md) §5；2026-12-07 起取代「開發途中不用 Fable、最後統一處理」的舊做法。

## 怎麼登記

1. 降級複核照常走審查，PR 標示「降級複核」，結論貼進 PR。
2. 在「待處理」加一列。材料要足夠讓之後的 Fable 審查不看對話就能接手：PR 編號、commit、規格章節、重現種子或 trace。
3. **補做之前，該款遊戲只能以試營運上架**：`scripts/check-game-conformance.sh` 把這裡的待處理項目視同該遊戲的待補項目，上架清單要標 `stage: trial`（[D-2026-12-10-Z-03](decisions/2026-12-10-Z-03.md)）。
4. 該做的 Fable 審查完全漏派（連降級複核都沒有）時也登記在這裡，第五欄寫「沒有做過」與漏派的原因，同樣擋上架。

## 什麼時候處理

Fable 用量恢復後由上而下處理，每項用 Fable 5.2 `high`。結論移到「已處理」；要改規格或程式的照一般流程做，`fix:` commit 的 `Lesson:` 行引用編號。

## 待處理

| 編號 | 登記日 | 遊戲 | 原本該由 Fable 做的事 | 降級複核（PR、模型、等級、結論） | 補做材料（commit、規格、種子、trace） |
|---|---|---|---|---|---|
| FQ-003 | 2026-12-08 | platform | `platform/opsmetrics` 統計介面與 `platform/ledger` 帳本、結算語意的核心路徑審查（完整界線的四條性質是否撐得住對帳與公開頁；押注生命週期的機制在正式版 ADR-0004 寫成後一併審） | PR #18 各輪留言；第六輪程式審查 Fable 5.2 `high` 不通過、架構審查 Opus 5.5 `high` 不通過，裁決 [Z-01](decisions/2026-12-08-Z-01.md) 拆分，機制移出成 ADR-0004 草稿；拆分後的版本在 PR #55 審查中 | v2 `1ed5c62`（機制原文）、PR #55（拆分後）；`platform/opsmetrics/SPEC.md` §4、§6.3、§9、§10；`docs/adr/0004-bet-lifecycle-and-completeness.md` |
| FQ-004 | 2026-12-10 | slots | #29 種子期改版的數學複核（FQ-002 兩項必須修的修法）：(1) 定理 4 偏離四類的上界與次數定稿；(2) 第二類每個冷卻時間最多幾局判成不符（#56 第三輪建議 1：原本的「兩次之間隔著一次放行」有反例，現在只寫「每個種子期最多一局」）；(3) 第三輪必須修 1～5 的修法守不守得住：Welcome 不帶「最後一局」、`next_nonce` = n + 1 要以同一局號重送拿回結果、結算核對加線注與總押注、被清掉的局標成已放棄、重送只在 §2.2 第 3 步定義；(4) D-2026-12-09-C-05 在新模型的寫法（核對表第 10 列「伺服器另開了一期」），以及 §2.4 第一版缺口的 61%／20%；(5) 第一款 §10 蒙地卡羅一百萬局分不出相鄰版本，要不要連同 engine.md §7 的通則提高 | 還沒做。這個分支的審查照 [ai-workflow.md](ai-workflow.md) 不指定 Fable，由協調線派 Opus 5.5 `xhigh`（降級複核），結論貼進 PR；#56 第一、二輪的 Fable 數學複核是對舊的頭，第三輪只有資安審查（Opus 5.5）不通過 | 分支 `s2/math-fix`（取代 PR #56 `c/slots-math-fix`，頭 a2b7478）；`games/slots/docs/spec/game-rules.md` §2.1～§2.4、§6 定理 4、§9 第 7 步、§11.3 的 `VERSION_CHANGED`；`games/slots/docs/spec/titles/neon-orchard.md` §10；`games/slots/RULES.md` 種子期各列；第三輪審查彙整在 PR #56 的留言；追蹤單 #29 |
| FQ-005 | 2026-12-11 | memory-rush | 搶記憶體的數學複核（待補清單 `memory-rush／math-review`，從沒做過）：(1) game-rules §10 定理 1–4 的論證是否成立，特別是定理 3 翻新貨「真假在擊殺前不影響任何可觀察量、條件機率恆為 0.8」——真假由目標決定（`prf(FAKE, target_id)`），同一隻翻新貨可被多發命中；(2) 「未命中全額退還、不進分母」下，玩家能不能靠選擇命中時機或目標改變自己的 RTP（定理 3 說與策略無關）；(3) `uniform` 偏差上界與 ppm 門檻的整數化；(4) 數學報告的窮舉、每次命中模擬與整局模擬的做法和 4σ 容許範圍是否恰當；(5) 單局 RTP 的離散程度（報告：200 局第 10–90 百分位約 83%–109%）要不要寫進規格或玩家說明 | 沒有做過：工作線依 2026-12-11 的審查規則不自己派審查，數學報告分支交協調線；結論是「通過」的紀錄寫進 `games/memory-rush/docs/math-review/` 後，conformance 會要求刪掉 `math-review` 那一列 | 分支 `mr/math-report`（基準 `main` fafd5ab）；`games/memory-rush/docs/spec/game-rules.md` §5、§6、§7、§10；`games/memory-rush/docs/math-report.md` 與產生器 `games/memory-rush/internal/mathreport/`；`games/memory-rush/internal/sim/combat/combat.go` 的 `Settle`；`games/memory-rush/internal/sim/rtp_test.go`（窮舉與收斂）；重跑：`go run ./games/memory-rush/cmd/mathreport` |

## 已處理

| 編號 | 處理日 | 結論 | 後續 commit |
|---|---|---|---|
| FQ-001（baccarat，2026-12-08 登記：規格從沒做過數學審查） | 2026-12-08 | Fable 5.2 `high` 對 `main` 34f8ef7 補做，不通過：數字全部重算相符；必須修 1 項，§7.1 定理沒把作廢退回算進去，要補「只對已結算的注」與「作廢與牌獨立」兩個前提。全文與建議見追蹤單 #28，轉 H 線 | #31 修正並合併（2026-12-08 15:02），第三輪 Fable 數學複審通過，#28 已關閉。百家樂仍有規章待辦表的規格階段列擋著上架 |
| FQ-002（slots，2026-12-08 登記：規格從沒做過數學審查） | 2026-12-08 | Fable 5.2 `high` 對 `main` 34f8ef7 補做，不通過：賠付表、輪帶、RTP、測試向量全部重算相符；必須修 2 項都在定理 4：版本切換能挑時機截斷已啟用的種子期、「連續不符 2 次」限不住伺服器看到的 `client_seed` 個數。全文、算出的上界與建議見追蹤單 #29，轉 C 線，修法走自主決策 | 待 #29 的 PR（原 #56，改由 `s2/math-fix` 重切；重跑的複核登記為 FQ-004）；#29 關閉前老虎機不上架（另有規章待辦表的規格階段列擋著） |
