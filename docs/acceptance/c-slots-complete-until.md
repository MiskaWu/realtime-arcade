# C 老虎機的完整界線（記憶體儲存的過渡規則）：驗收條件

來源：營運後台接真遊戲的說明第 3 項（老虎機）；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §4「完整到哪裡」與記憶體儲存的過渡規則（裁決 D-2026-12-11-D-02）、§9「完整界線」的黑箱測試。

規格：[game-rules.md](../../games/slots/docs/spec/game-rules.md) §17；[RULES.md](../../games/slots/RULES.md)「營運統計」。

老虎機是記憶體儲存：四條性質只要求同一次啟動之內成立，重啟或換位子後資料從零開始、界線重新起算（取用端靠統計監聽回應的開機編號分辨；開機編號由 svclink 自動帶，這要等 #194 合併：在那之前 main 的 svclink 不帶，取用端分不出重啟，這張要排在 #194 之後合）。每條性質的檢查都只經寫入路徑（取局的時刻並占住、寫入、放開）與統計查詢觀察，並附一個會被抓到的錯誤實作（L-017）。

| # | 條件 | 檢查方式 |
|---|---|---|
| C1 | 重跑相同：有一局取了時刻就停住、之後的局照常結算時，回報的界線之前的桶，那一局寫進去、再過幾分鐘重跑都相同。錯誤實作「界線取現在減一分鐘」被抓到 | `TestCompleteUntil/重跑相同`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C2 | 不會有晚到的資料：回報過界線之後，時鐘往回撥到界線之前再結算一局，那一局的時刻不早於界線，已完成的桶重跑不變。錯誤實作「局的時刻直接取時鐘」被抓到 | `TestCompleteUntil/不會有晚到的資料`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C3 | 同一個讀取點：在查詢的內部步驟之間讓停住的局寫進去，回應的界線不晚於那一局，或回應裡有它；重跑相同。錯誤實作「先讀資料、再另外讀界線」被抓到 | `TestCompleteUntil/同一個讀取點`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C4 | 不倒退：循序查詢的非 0 界線不遞減，途中時鐘往回撥 2 秒、跨過分鐘也一樣。錯誤實作「每次照時鐘重算、不記得回報過的」被抓到 | `TestCompleteUntil/不倒退`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C5 | 沒有還沒寫完的局時，界線是現在往前對齊到分鐘；有的話停在最早那一局所在分鐘的開頭，放開後往前走 | `TestCompleteUntilStopsAtTheEarliestHeldSpin`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C6 | 統計紀錄到了上限丟過紀錄之後，這次啟動不再提供界線（回 0） | `TestNoCompleteUntilAfterDrop`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C7 | 結算一局的時刻取自統計紀錄的 Stamp，寫入時占著、統計紀錄收下這一局的那一刻也還占著（錯誤實作「在寫入之前就放開」被抓到）、回傳前放開，被拒與重送也放開；沒給 Stamp 不能建立結算服務 | `TestSpinStampsAndHoldsUntilWritten`（單元測試：verify-fast 與 L3 的 `go test ./...` 都跑） |
| C8 | 組起來的伺服器：bot 轉完之後查得到非 0 的界線，不晚於現在 | `TestBotTotalsMatchTheStats`（L3） |
| C9 | `RULES.md` 有一行寫明「記憶體儲存，界線只對單一執行個體成立，重啟從零重算（SPEC §4 記憶體儲存的過渡規則）」，標「待遷移」 | `scripts/check-game-conformance.sh`（規章的測試名都存在） |
