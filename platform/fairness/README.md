# platform/fairness　計數器式 PRF 與開局承諾

[ADR-0003](../../docs/adr/0003-platform-modules.md) 列出的亂數模組。從搶記憶體的 `internal/sim/prf` 原封不動搬來；百家樂的 `internal/sim/prf` 是同一份的複製（少一個 `PPM`）。

## 保證

輸出和搬之前逐位元相同。兩款換過來之後，黃金重播、共用測試向量與玩家端的驗算都不用改：

- `testdata/` 放兩款現有向量的副本（來源見 [testdata/README.md](testdata/README.md)），`TestVectorsPRF`、`TestVectorsCommit` 逐筆比對。
- `TestMatchesDefinition` 從下面的定義另寫一份（大整數算 `Uniform`），固定種子加一個隨機種子各比 2,000 組。

改任何一行都會改到兩款的黃金重播與玩家端驗算：要走規格變更（`/spec-change`），同時改遊戲的規格、前端驗算與向量。

## 介面

| 名稱 | 做什麼 |
|---|---|
| `Seed` | 一局的種子，32 位元組 |
| `PRF(seed, stream, counter) uint64` | 大端 uint64( SHA-256( seed ‖ stream ‖ counter[8 位元組，大端] ) 的前 8 位元組 )。每一次抽樣只由這三個值決定 |
| `Uniform(u, n) uint64` | (u × n) 的高 64 位元，即 [0, n) 的抽樣；`n = 0` 時是 0 |
| `PPM(u) uint64` | `Uniform(u, 1_000_000)`，百萬分之一為單位的機率門檻 |
| `Commit(seed) [32]byte` | 開局承諾 SHA-256(seed)。開局前公開承諾，局後揭露種子，任何人都能重算比對 |

規格的出處：搶記憶體 `games/memory-rush/docs/spec/game-rules.md` §6、百家樂 `games/baccarat/docs/spec/game-rules.md` §5.1。

## 使用者

| 使用者 | 狀態 |
|---|---|
| 搶記憶體 | 還留著自己的 `internal/sim/prf`，另開小 PR 改用 |
| 百家樂 | 還留著自己的 `internal/sim/prf`，另開小 PR 改用 |
| 老虎機 | 選用：`internal/fair` 的 `Stream.Uint64` 是同一條公式（以一期的金鑰當種子、`stream` 固定 1、`counter = nonce × 2^16 + draw`），可以改成呼叫 `PRF`；承諾與金鑰是老虎機自己的格式，留在遊戲 |

期限記在 `scripts/platform-modules.tsv`，由 `scripts/check-game-conformance.sh` 檢查（老虎機沒有 `internal/sim/prf`，不受那一列約束）。

## 不做什麼

- **揭露**：兩款都沒有獨立的揭露函式，揭露就是局後把種子送出去，驗算是重算 `Commit` 比對；什麼時候揭露、怎麼送，是各遊戲的協定。沒有既有實作可搬，這裡先不做。
- 不產生種子：種子由遊戲用 `crypto/rand` 產生。
- 不做帶標籤或帶版本的承諾（例如老虎機把版本雜湊與 `rules_version` 一起承諾）：那是遊戲自己的格式。
- 不做前端（TypeScript）的版本：各遊戲的前端驗算各自實作，用同一份共用向量釘住。
