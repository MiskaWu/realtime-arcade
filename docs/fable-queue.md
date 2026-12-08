# Fable 用量見底時的降級複核待辦

Fable 5.2 用量見底時，原本該由 Fable 做的核心路徑審查與數學複核，先改由 Opus 5.5 `xhigh` 做（降級複核），再登記在這裡等 Fable 補做。
規則見 [ai-workflow.md](ai-workflow.md) §5；2026-12-07 起取代「開發途中不用 Fable、最後統一處理」的舊做法。

## 怎麼登記

1. 降級複核照常走審查，PR 標示「降級複核」，結論貼進 PR。
2. 在「待處理」加一列。材料要足夠讓之後的 Fable 審查不看對話就能接手：PR 編號、commit、規格章節、重現種子或 trace。
3. **補做之前，該款遊戲不得上架**：`scripts/check-game-conformance.sh` 會把這裡的待處理項目視同該遊戲的待補項目（由 F0 線接上；接上前由協調線人工把關）。

## 什麼時候處理

Fable 用量恢復後由上而下處理，每項用 Fable 5.2 `high`。結論移到「已處理」；要改規格或程式的照一般流程做，`fix:` commit 的 `Lesson:` 行引用編號。

## 待處理

| 編號 | 登記日 | 遊戲 | 原本該由 Fable 做的事 | 降級複核（PR、模型、等級、結論） | 補做材料（commit、規格、種子、trace） |
|---|---|---|---|---|---|
| FQ-001 | 2026-12-08 | baccarat | 規格的 RTP 窮舉、各押注的機率與賠付、帳本不變量的數學複核 | 沒有做過：#4 合併後的補審只對照文件層與公開數字（Sonnet 5.5，high），#10、#17、#19 都沒有數學審查（#10、#17 在治理合併前，那時還沒有審查組合；#19 只改規章，不觸發數學審查） | `main` 的 `34f8ef7`；`games/baccarat/docs/spec/game-rules.md`、`games/baccarat/docs/spec/table.md`、`games/baccarat/RULES.md` |
| FQ-002 | 2026-12-08 | slots | 規格與第一款的賠付表、輪帶、RTP、種子與殘留通道的偏差上界（規格標「待數學複核」）的數學複核 | 沒有做過：#9、#16、#20、#24、#25 都沒有數學審查（#24、#25 是治理合併後漏派，見開發紀錄 7.11）；#26 的數學審查只看那次差異 | `main` 的 `34f8ef7`；`games/slots/docs/spec/game-rules.md`、`games/slots/docs/spec/engine.md`、`games/slots/docs/spec/titles/`、`games/slots/RULES.md` |

## 已處理

| 編號 | 處理日 | 結論 | 後續 commit |
|---|---|---|---|
