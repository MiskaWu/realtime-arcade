# M 搶記憶體的完整界線（落庫版）：驗收條件

來源：D 線給三條遊戲線的說明（2026-12-11，營運後台接真資料的第 3 項）；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §4 的四條性質與過渡規則、§9「完整界線」。
做法照 [ADR-0004](../adr/0004-bet-lifecycle-and-completeness.md) 草稿的租約加守門，放在本遊戲自己的表（規章標「待遷移」）；用到的 PostgreSQL 行為登記在 [references.md](../references.md) 的「PostgreSQL 18 中本專案直接依賴的事實」。
本遊戲只有一條寫入路徑（局終的 `SaveMatch`，場、營運紀錄與帳本分錄同一個交易），沒有別的服務寫帳本，也不提供在線取樣與工作階段。

| # | 條件 | 檢查方式 |
|---|---|---|
| B1 | 落庫版回非 0 的完整界線，記憶體版回 0（過渡規則：不提供界線） | `TestStatsEndToEnd`、`TestQueryAmounts` |
| B2 | §9 的擾動情境：落庫卡住之後才寫進去；一場在寫入前停住、之後執行個體恢復；同樣停住、之後執行個體當掉；兩個執行個體同時寫、查詢輪流；執行個體重啟；兩個執行個體時鐘差 5 秒、途中再往回撥 2 秒；另加寫入在守門之後、提交之前停住超過租約。每一種都檢查重跑相同、不會有晚到的資料、不倒退，資料落定後該在的場都在，情境結束時界線不卡在原地 | `TestCompleteUntilProperties`、`TestCompleteUntilWriteStalledInsideGuard`（L3，PostgreSQL） |
| B3 | 同一個讀取點：寫入停住、界線停在它之前；在統計請求的每兩個內部步驟之間放行寫入並推進水位，回應的界線不越過那一場，或回應裡有那一場 | `TestCompleteUntilSameReadPoint` |
| B4 | 每條性質各有一個會讓它失敗的錯誤實作，在指定情境裡一定被抓到：界線取現在減固定延遲（重跑相同）；恢復後照原本的時刻補寫、被擋下的場改到新的時刻寫入（不會有晚到的資料）；先讀資料再另外算界線（同一個讀取點）；各自用本機時鐘、不記得回報過的值（不倒退） | `TestCompleteUntilWrongImplementationsFail`、`TestCompleteUntilSameReadPoint` |
| B5 | 被守門擋下的場照樣寫進場次表（重播與排行榜不受影響），營運紀錄不寫、統計不讀，計 `mr_ops_fenced_total`；升級前寫的場照常讀，升級後由舊版行程寫的場不讀 | `TestCompleteUntilProperties`（落定後的總額檢查）、遷移 `0004_ops_fence.sql` |
| B6 | 開機就登記，關機排空落庫之後標成下線；水位取還在登錄表的房間最早的開房時刻與落庫器還沒寫完的場最早的歸屬時刻 | `TestAppRegistersAndRetiresWriter`、`TestTrackedRoomsFloor`、`TestWriterFloorHoldsUntilSaved` |
| B7 | 不適用的 §9 情境寫明原因：帳本另外寫（本遊戲和局同一個交易）、作廢後退款一直重試（退款在局終和局一起寫）、在線取樣與重連寬限（不提供） | 規章 `RULES.md`「營運統計」 |
| B8 | #190 審查的三點：`MR_EDGE_NET` 要是私有位址；`Serve` 開不起統計監聽時收掉連線池；統計監聽中途停掉時後台顯示連不上是預期行為（寫在 backend.md） | `TestStatsListener`、`TestServeClosesWhenStatsLinkCannotStart` |
| B9 | 快審（第 3 項那張）的四點：被擋下的場在交易提交後才計數，寫到一半失敗、落庫器重試時不多算；統計請求只在發布界線的短交易拿鎖，讀資料期間新行程的登記照樣完成；規章寫明時鐘偏差造成的擋下範圍；記憶體儲存不取水位時，房間記錄也不會一直長大 | `TestFencedCountedAfterCommit`、`TestRegisterNotBlockedByLongStatsQuery`、`TestSlowClockFencesOnlyFirstSeconds`、`TestTrackedRoomsPruneOnStart` |
