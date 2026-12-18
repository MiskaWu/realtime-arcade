# C 老虎機部署後的演練 bot：驗收條件

來源：協調線 2026-12-18 分派（擁有者：營運後台要串真的）。營運後台的老虎機那一區是空的：統計連線已經接上，但部署後沒有演練 bot 玩老虎機，公開頁只顯示演練 bot 的列（[ADR-0002](../adr/0002-ops-backoffice.md) §8）。
演練腳本是 [deploy/smoke/drill.sh](../../deploy/smoke/drill.sh)（驗收 [d-backoffice-real.md](d-backoffice-real.md) BR14）：對每一款遊戲的 bot 帶同一組參數，老虎機的 bot 原本不收 `--timeout`，一啟動就失敗。

規格：[game-rules.md](../../games/slots/docs/spec/game-rules.md) §9「第一版的記憶體儲存」、§17「演練登入」；[RULES.md](../../games/slots/RULES.md)「營運統計」。

不在這裡：依環境的設定表（`deploy/bundle`）的演練憑證列與 workflow 接秘密，由營運後台線加；在那之前這支 bot 不會在部署後跑。

| # | 條件 | 檢查方式 |
|---|---|---|
| DB1 | 老虎機的 bot 收得下演練腳本實際帶的全部參數，含每個 bot 玩完的期限；伺服器一直不回時到期限就放棄；0 或負的期限、0 個 bot、負的局數、演練參數不齊都在連線之前拒絕。測試從腳本讀參數，不另抄一份 | `TestPlayTakesTheDrillScriptFlags`、`TestPlayTimeout`、`TestPlayRejectsBadFlags` |
| DB2 | 演練登入沒指定款式時每一款都玩、每款 20 局，營運後台的每一款都有局數；一個 bot 只登入一次，統計裡是一位玩家。只在一個部署環境開放的款式，伺服器說沒開放就跳過；每個環境都開放的款式說沒開放是失敗；一款都沒玩到也是失敗。訪客照舊只玩預設款式一局（部署後檢查 L6） | `TestDrillPlaysEveryTitle`、`TestBotPlaysTitlesWithOneLogin`、`TestDrillSkipsOnlyTitlesNotOpenEverywhere`；L3 `TestDrillRunCoversEveryTitleAndLeavesHumansAlone` 以演練編號查統計，每一款都是 bot 數 × 20 局 |
| DB3 | 轉超過連發量的局數不會被以太頻繁關線（改之前第 11 局就斷）；照腳本的預設量（6 輪、每輪 4 個 bot），bot 刻意等的時間每輪不超過期限的四分之一、全部不超過 2 分鐘（那一步的工作上限是 20 分鐘，另兩款約 12 分鐘） | `TestBotPacesLongRuns`、`TestDrillFitsItsBudgets` |
| DB4 | 演練不動真人的帳戶與統計：演練前玩過的真人，每一款的餘額不變；演練中同時在玩的真人，每一局的餘額都和自己記的帳相同；真人的統計只有真人自己的局數 | L3 `TestDrillRunCoversEveryTitleAndLeavesHumansAlone`；同一款、同一個局號的情況是 `TestDrillNeverMeetsHumans`（[c-slots-drill-isolation.md](c-slots-drill-isolation.md)） |
| DB5 | 記憶體儲存到上限時先移除演練 bot，演練 bot 的寫入不會把真人移出儲存（移出等於積分與紀錄歸零）；真人之間照舊移除最久沒動的。改之前真人先玩、演練後玩時，被移除的是真人 | `TestDrillNeverEvictsHumans`、`TestMemoryEvictsTheIdlePlayer` |
| DB6 | 一次部署的演練最多用掉統計紀錄上限的二十分之一：紀錄滿了會丟掉最舊的、完整界線歸零，公開頁就沒有數字 | `TestDrillFitsItsBudgets` |
| DB7 | bot 逐局對帳用的贏分是基本局的每一筆、追加流程每一轉的每一筆，再加收集條滿格的付出（game-rules §9.1–§9.4），和伺服器的總贏分同一個定義；演練日的帳本用同一個加法。滿格那一局不誤報對帳錯誤（改之前第五款滿格、判獎沒有贏分、付出 152 的那一局，bot 報「贏 0」，L-1608）；伺服器的總贏分真的漏了付出或子局，照樣報 | `TestSum`、`TestPlayCountsMeterPaid`、`TestPlayCountsFreeSpins`、`TestBookWinIncludesSubsAndMeterPaid`；伺服器送出的局照同一個加法加起來等於總贏分：`TestRoundCarriesMeter`、`TestRoundCarriesFreeSpins`、`TestRoundCarriesValues` |
