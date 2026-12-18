# M 搶記憶體的統計監聽改走 svclink＋opsmetrics 外殼：驗收條件

來源：D 線給三條遊戲線的說明（2026-12-11，營運後台接真資料的第 1、2 項）；[ADR-0006](../adr/0006-platform-to-game-link.md)；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §2。
`scripts/platform-modules.tsv` 的 opsmetrics 列（拆掉 `internal/opsstats/http.go`）就是這一項。查詢本身（數字怎麼算）不變，條件在 [m-arcadeops-stats.md](m-arcadeops-stats.md)。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 有 `MR_STATS_PORT` 才開統計監聽；這時 `MR_OPS_KEY`、`MR_EDGE_NET`（/24 或更窄的 IPv4）、`MR_PROJECT`、`MR_SLOT`（a、b）都要給，埠號不和公開埠、管理埠相同（比數字：前面帶 0、服務名稱都換成埠號再比）。監聽是 `platform/svclink` 的伺服器，綁在 edge 網段裡自己的位址，憑據讀 `/run/secrets/svc`；憑據讀不到或是別款的、找不到 edge 位址都不啟動（憑據過期例外，見 [m-link-expired.md](m-link-expired.md)）。`MR_STATS_ADDR` 拆掉 | `TestStatsListener`、`TestStatsLinkFailsFast`、`TestServeOpensStatsLink`、`TestStatsListenerIsOptional` |
| S2 | backoffice 範圍：`drill_id` 為空的紀錄（補位 bot 與真人）在累加與列數上限之前排除；只有補位 bot 時回 0 列，不會因為它們超過列數上限而 400；分桶照樣回 | `TestBackofficeExcludesEmptyDrill`、`TestBackofficeExclusionComesBeforeRowLimit` |
| S3 | 起真的 svclink 監聽＋外殼、用測試 CA 發憑據：營運後台身分、範圍內的查詢通過；不帶 `player_kind = BOT` 是 403；沒有金鑰或金鑰錯是 401；GM 身分、別的專案的營運後台、別把 CA 簽的營運後台憑證握手失敗 | `TestStatsLink` |
| S4 | 自己的 HTTP 殼（`internal/opsstats/http.go` 與它的測試）、金鑰比較（`internal/keyring`）、錯誤型別拆掉，改用外殼的 `opsmetrics.Error` | `CONFORMANCE_TODAY=2026-12-18 bash scripts/check-game-conformance.sh` 不報搶記憶體的 opsmetrics |
| S5 | 部署版本讀 `MR_BUILD_VERSION`（映像標籤，預備站是 `sha-` 加 7 位十六進位）：統計的 `build_version` 維度、`Describe.build_version`、`Welcome.server_build` 與重播檔都用它；格式 `[A-Za-z0-9._-]{1,64}`，不合就不啟動；沒給時照舊用 git 版本（沒有就是 `dev`） | `TestBuildVersion`、`TestServeOpensStatsLink` |
