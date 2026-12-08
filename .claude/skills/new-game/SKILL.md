---
name: new-game
description: 新增一款遊戲：用 make new-game 產生骨架，補上規章、企劃書與設計產物，跑到 conformance 通過。要開一款新遊戲時使用。
argument-hint: "<遊戲 id，小寫連字號，例如 slots>"
disable-model-invocation: true
---

新遊戲：$ARGUMENTS。定義見 AGENTS.md「Monorepo 規則」：`make new-game` 產生骨架 + `games/<id>/RULES.md` + 企劃書 + 設計產物 + 通過 `scripts/check-game-conformance.sh`。

1. 先確認 `make new-game` 存在（`make -n new-game GAME=$ARGUMENTS`）。不存在代表 F0 線還沒合併：停下來回報，不手刻骨架。
2. 跑 `make new-game GAME=$ARGUMENTS`（參數以 `make help` 為準），再跑 `make verify-fast`，空遊戲的 L0 要全綠。
3. 照 `games/memory-rush/RULES.md` 的格式寫 `games/$ARGUMENTS/RULES.md`：憲法條文對應（至少第 1、2、3 條）、數值、不變量，每條指向一個存在的測試或 make 目標。還沒有測試的項目不寫進表，改列進 `scripts/conformance-pending.tsv`，並附一份裁決紀錄（`docs/decisions/`）。
   只先寫規格、還沒有程式（`games/$ARGUMENTS/` 只有 `RULES.md` 與 `docs/`、沒有 `proto/<id>/`）時，待補清單登記一列 `spec-stage`，期間只查規章存在、不得上架；第一個帶程式碼的 PR 刪掉這一列、把還缺的項目逐項列出並附自己的裁決（[D-2026-12-08-G0-02](../../../docs/decisions/2026-12-08-G0-02.md)）。
4. 企劃書與設計產物照 `docs/ui-design.md` 的流程（UX 線建立）；UI 的 PR 要等它們都在。
5. 跑 `make check-governance`，貼指令與輸出。待補清單上有這款遊戲時，它不得進 `release/manifest.json`。
