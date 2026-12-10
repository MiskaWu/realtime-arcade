---
name: new-game
description: 新增一款遊戲：用 make new-game 產生骨架，補上規章、企劃書與設計產物，跑到 conformance 通過。要開一款新遊戲時使用。
argument-hint: "<遊戲 id，小寫連字號，例如 slots>"
disable-model-invocation: true
---

新遊戲：$ARGUMENTS。定義見 AGENTS.md「Monorepo 規則」：`make new-game` 產生骨架 + `games/<id>/RULES.md` + 企劃書 + 設計產物 + 通過 `scripts/check-game-conformance.sh`。

1. 先確認 `make new-game` 存在（`make -n new-game ID=$ARGUMENTS KIND=table`；參數是 `ID=`、`KIND=`，不是 `GAME=`）。不存在代表 F0 線還沒合併：停下來回報，不手刻骨架。
2. 跑 `make new-game ID=$ARGUMENTS KIND=<realtime|request|table>`（參數名是 `ID=`、`KIND=`，不是 `GAME=`；期限可用 `DUE=YYYY-MM-DD` 指定，預設七天後），再跑 `make verify-fast`，空遊戲的 L0 要全綠。產生器會同時在 `scripts/conformance-pending.tsv` 登記這款遊戲第 14 條還缺的項目（`placeholder`、`design-brief`、`design-artifacts`、`weak-network`、`ui-check`、`points-only-notice`、`stats-interface`、`math-review`、`math-report`、`settle-once`），裁決指向 [D-2026-12-08-F0-01](../../../docs/decisions/2026-12-08-F0-01.md)；有待補項目的遊戲只能以試營運進 `release/manifest.json`（寫成 `{"id": "<id>", "stage": "trial"}`，憲法第 14 條）。
3. 補 `games/$ARGUMENTS/RULES.md`：範本的測試欄寫反引號的 `` `待建` ``（佔位，不是參照）。憲法條文對應（至少第 1、2、3 條）、數值、不變量，每寫好一條就把 `待建` 換成存在的測試或 make 目標，並刪掉待補清單裡對應的列；全部換完後刪掉 `placeholder` 那一列。規章裡有佔位卻沒有 `placeholder` 列、或佔位都換完了列還在，`scripts/check-game-conformance.sh` 都會失敗。還沒有測試的項目不要寫成假的參照，維持 `待建` 並留在待補清單；要新增待補列（例如範本沒有的項目）要附一份裁決紀錄（`docs/decisions/`）。格式參考 `games/memory-rush/RULES.md`。
   只先寫規格、還沒有程式（`games/$ARGUMENTS/` 只有 `RULES.md` 與 `docs/`、沒有 `proto/<id>/`）時，待補清單登記一列 `spec-stage`，期間只查規章存在、不得上架；第一個帶程式碼的 PR 刪掉這一列、把還缺的項目逐項列出並附自己的裁決（[D-2026-12-08-G0-02](../../../docs/decisions/2026-12-08-G0-02.md)）。
4. 企劃書與設計產物照 `docs/ui-design.md` 的流程（UX 線建立）；UI 的 PR 要等它們都在。
5. 跑 `make check-governance`，貼指令與輸出。待補清單上有這款遊戲時，它只能以試營運進 `release/manifest.json`；規格階段（有 `spec-stage` 列）不得進。
