# P 平台共用亂數（platform/fairness）：驗收條件

來源：[ADR-0003](../adr/0003-platform-modules.md)「現在就是模組」的 `platform/fairness` 列；演算法照搶記憶體 game-rules §6、百家樂 game-rules §5.1。
這一顆只交平台模組。搶記憶體、百家樂改用並刪掉各自的 `internal/sim/prf`，是各遊戲線之後的小 PR。

| # | 條件 | 檢查方式 |
|---|---|---|
| FA1 | `PRF`、`Uniform`、`PPM` 和搶記憶體現有的 40 筆向量逐筆相等 | `TestVectorsPRF` |
| FA2 | `Commit` 和百家樂 64 筆、搶記憶體 4 筆向量的承諾相等；百家樂 64 筆各 6 個 PRF（stream 1）相等 | `TestVectorsCommit` |
| FA3 | 和定義另寫的一份相等：PRF 是 SHA-256(seed ‖ stream ‖ counter 大端) 的前 8 位元組大端；`Uniform` 是 ⌊u × n / 2^64⌋ 且落在 [0, n)；`PPM` 是 `Uniform(u, 1_000_000)`；`Commit` 是 SHA-256(seed)。`n = 0`、`u = 0`、`u` 最大值的邊界 | `TestMatchesDefinition`、`TestUniformEdges` |
| FA4 | 改壞就會紅：counter 改小端、`PPM` 的分母、承諾的輸入、`Uniform` 的乘數各改一處，都有測試會紅 | 逐一改壞重跑，結果寫在 PR 的證據欄 |
| FA5 | 和三款現有的實作逐位元相同：搶記憶體與百家樂的 `prf`、老虎機 `fair` 的 `Stream.Uint64`，隨機輸入各 100 萬組比對（暫時的測試檔，不進版控） | 結果寫在 PR 的證據欄 |
| FA6 | 模組的規矩（ADR-0003）：README 寫保證、介面、使用者、不做什麼；對外介面不超過五個；只用標準函式庫；`platform/` 不 import 遊戲（測試向量是副本，不讀 `games/`）；`platform/README.md` 的模組表跟上 | README；`make lint-go`（depguard）；`scripts/check-game-conformance.sh` |
