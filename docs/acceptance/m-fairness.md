# M 搶記憶體改用 platform/fairness：驗收條件

來源：協調線 2026-12-11（共用亂數的換用說明，P 線）；`scripts/platform-modules.tsv` 的 fairness 列擋下日 2026-12-11。
平台模組本身的條件在 [p-fairness.md](p-fairness.md)；這份只管搶記憶體換過去之後結果不變。規則數值、`rules_version`、黃金重播、共用向量都不變。

| # | 條件 | 檢查方式 |
|---|---|---|
| MF1 | 搶記憶體沒有自己的亂數實作：`games/memory-rush/internal/sim/prf` 刪掉，原本 import 它的 17 個檔改 import `platform/fairness` | `go build ./...`；`CONFORMANCE_TODAY=2026-12-12 bash scripts/check-game-conformance.sh` 不再報搶記憶體的 fairness |
| MF2 | 共用向量（PRF、子彈、路徑、雜湊、行情與生成擲骰）照舊全過，`shared/testdata` 不改檔 | `TestVectorsPRF`、`TestVectorsBullet`、`TestVectorsPath`、`TestVectorsHash`、`TestVectorsMarketSpawnRoll`；`git status` |
| MF3 | 黃金重播不改檔就過 | `make verify-l2 GAME=memory-rush` |
| MF4 | bot 與無頭用戶端的禁用清單一條換一條：原本擋 `sim/prf`，改擋 `platform/fairness`（根套件精確比對加子套件），限制不放寬 | `.golangci.yml` 的 `botai-public-only`、`client-public-only`；`make lint-go`。這兩條規則的檔案樣式本來就對不到目錄底下直接的檔案，另案修 |
| MF5 | 其餘驗證層照舊 | `make verify-fast`、`make verify-l1 GAME=memory-rush`、`make verify-l3` |
