# H 百家樂改用 platform/fairness：驗收條件

來源：[ADR-0003](../adr/0003-platform-modules.md) 與 `scripts/platform-modules.tsv` 的 fairness 列（擋下日 2026-12-11：模組合併後，台北 12-12 起百家樂還留著 `internal/sim/prf` 會讓所有 PR 的 L0 conformance 失敗）。發牌的定義是 [game-rules §5](../../games/baccarat/docs/spec/game-rules.md#5-亂數發牌承諾與揭露)，規格本來就寫「沿用 platform/fairness」。

| # | 條件 | 檢查方式 |
|---|---|---|
| F1 | 百家樂的發牌、承諾、牌桌、演練 bot 全部改用 `platform/fairness`，`games/baccarat/internal/sim/prf` 刪除；兩份實作去掉註解後只差平台多一個百家樂用不到的 `PPM` | `grep -rn 'sim/prf' games/baccarat` 沒有結果 |
| F2 | 輸出逐位元不變：共用測試向量（承諾、PRF、6 個位置、補牌、勝方、三區回報）不改檔就全過；`git status` 沒有 `shared/testdata` 或黃金檔的變更（百家樂沒有宣告黃金重播） | `TestDealVectors` |
| F3 | 以 2026-12-12 的日期跑 conformance，百家樂不再報 fairness | `CONFORMANCE_TODAY=2026-12-12 bash scripts/check-game-conformance.sh` |
| F4 | 改用之後百家樂的 L1、L3 照樣全過（發牌、RTP 窮舉與收斂、牌桌、帳本、整合） | `make verify-l1 GAME=baccarat`、`make verify-l3` |
