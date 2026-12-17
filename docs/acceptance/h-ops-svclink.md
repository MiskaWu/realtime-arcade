# H 百家樂的統計監聽改走 svclink＋opsmetrics 外殼、讀部署版本：驗收條件

來源：D 線給三條遊戲線的說明（2026-12-11，營運後台接真資料的第 1、2 項）；[ADR-0006](../adr/0006-platform-to-game-link.md)；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §2。
`scripts/platform-modules.tsv` 的 opsmetrics 列（拆掉 `internal/opsstats/http.go`）就是這一項。查詢本身（數字怎麼算）不變，條件在 [h-arcadeops.md](h-arcadeops.md)。

| # | 條件 | 檢查方式 |
|---|---|---|
| B1 | 有 `MR_STATS_PORT` 才開統計監聽、才建統計紀錄；這時 `MR_OPS_KEY`、`MR_EDGE_NET`（/24 或更窄的 IPv4）、`MR_PROJECT`（能組成服務身分）、`MR_SLOT`（a、b）都要給，埠不和公開埠、管理埠相同（比埠號：前導零、服務名稱的寫法都算同一個埠）。監聽是 `platform/svclink` 的伺服器，綁在 edge 網段裡自己的位址，只收 `backoffice.<專案>.internal`、backoffice 範圍，憑據讀 `/run/secrets/svc`；憑據讀不到或是別款的、找不到 edge 位址都不開始服務，牌桌也不開；只有憑據過期例外，照常收玩家、監聽不開（[h-link-expired.md](h-link-expired.md)）。`MR_STATS_ADDR` 拆掉 | `TestStatsConfig`、`TestStatsLinkFailsFast`、`TestServeOpensStatsLink`、`TestStatsListenerIsOptional` |
| B2 | 起真的 svclink 監聽＋外殼、用測試 CA 發憑據：營運後台身分、範圍內的查詢通過；演練編號為空的紀錄（真人與補位 bot）在累加與列數上限之前排除，一萬多個補位 bot 依族群分組時回 0 列而不是超過上限的 400；不帶 `player_kind = BOT` 是 403；沒有金鑰或金鑰錯是 401；GM 身分、別的專案的營運後台、別把 CA 簽的營運後台憑證握手失敗；公開埠與管理埠沒有這兩個路徑 | `TestStatsLink`、`TestBackofficeExcludesEmptyDrill`、`TestServeOpensStatsLink` |
| B3 | 自己的 HTTP 殼（`internal/opsstats/http.go` 與它的測試）、金鑰比較（`internal/opsstats/keys.go`）、錯誤型別拆掉，改用外殼的 `opsmetrics.Error` | `CONFORMANCE_TODAY=2026-12-18 bash scripts/check-game-conformance.sh` 不報百家樂的 opsmetrics |
| B4 | 部署版本讀 `MR_BUILD_VERSION`（映像標籤，預備站是 `sha-` 加 7 位十六進位）：統計的 `build_version` 維度、`Describe.build_version` 與 `Welcome.server_build` 都用它；格式 `[A-Za-z0-9._-]{1,64}`，不合就不啟動；沒給時照舊用 git 版本（沒有就是 `dev`） | `TestBuildVersion`、`TestServeOpensStatsLink` |
