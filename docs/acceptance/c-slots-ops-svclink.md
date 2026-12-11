# C 老虎機的統計改走 platform/svclink 與 platform/opsmetrics：驗收條件

來源：營運後台接真遊戲的說明第 1 項（老虎機）；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §2 營運後台範圍；[ADR-0006](../adr/0006-platform-to-game-link.md)；待補清單 `scripts/platform-modules.tsv` 的 `opsmetrics` 列（2026-12-18 起擋）。

規格：[game-rules.md](../../games/slots/docs/spec/game-rules.md) §17；[RULES.md](../../games/slots/RULES.md)「營運統計」。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 統計監聽只在給了 `MR_STATS_PORT` 時開；埠非數字、0、超出範圍、和公開埠相同，edge 網段不是 /24 或更窄的 IPv4 網段起點，缺專案，位子不是 a 或 b，缺營運金鑰，都拒絕啟動；只給營運金鑰沒給埠也拒絕 | `TestLoadStatsAndDrill`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| S2 | 統計監聽組不起來就不啟動：憑據檔讀不到、憑據不是本款的、找不到自己在 edge 網段的位址 | `TestStatsLinkFailsFast`（L3） |
| S3 | `Serve` 開起統計監聽、綁在 edge 網段裡自己的位址，營運後台查得到，`Describe` 的部署版本是設定給的；關機時一起關 | `TestServeOpensStatsLink`（L3） |
| S4 | 經真的 svclink 監聽：營運後台身分、範圍內的查詢通過，只看得到演練 bot；不帶 `player_kind = BOT` 是 403；沒有金鑰、金鑰錯是 401，上一把金鑰也收；GM 身分、別的專案、別把 CA 簽的憑證握手就失敗 | `TestStatsLink`（L3） |
| S5 | 營運後台範圍排除空演練編號（真人）的紀錄，排除在累加與列數上限之前：真人多到超過列數時，營運後台的 bot 查詢照樣通過 | `TestBackofficeExcludesEmptyDrill`、`TestBackofficeExclusionComesBeforeRowLimit`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| S6 | 自有的 HTTP 外殼刪掉（`internal/opsstats/http.go`）；一致性檢查到 2026-12-18 不再報老虎機的 `opsmetrics` 列 | `CONFORMANCE_TODAY=2026-12-18 bash scripts/check-game-conformance.sh` 的輸出沒有 slots 的 opsmetrics |
| S7 | bot 總帳對帳不變：直接呼叫統計的查詢（不受營運後台範圍限制），各種過濾逐位相等 | `TestBotTotalsMatchTheStats`（L3） |
