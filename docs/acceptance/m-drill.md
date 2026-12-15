# M 搶記憶體的演練登入與「演練與真人不同房」：驗收條件

來源：D 線給三條遊戲線的說明（2026-12-11，營運後台接真資料的第 4、5 項）；[platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §3、§9、§11。
老虎機已有同一套（`games/slots/RULES.md` 的演練身分列）；搶記憶體多了多人配對，所以多一條分組配對。

| # | 條件 | 檢查方式 |
|---|---|---|
| D1 | 演練憑證讀 `MR_DRILL_KEY`（輪替時上一把在 `MR_DRILL_KEY_PREVIOUS`），每把至少 32 位元組，比較方式與營運金鑰相同；沒給就沒開演練登入 | `TestDrillKey` |
| D2 | `POST /v1/auth/drill?drill_id=&bot_cohort=` 帶對的憑證時，簽出帶演練與族群的 access token，玩家記著演練身分，配對時帶出演練；訪客登入永遠是真人（網址帶了演練參數也一樣） | `TestDrillLogin` |
| D3 | 失敗（沒帶、錯、不是 POST、沒開）一律和 `/v1/` 底下不存在的路徑逐位元相同、不建玩家，並計入每個來源每分鐘 10 次的上限（來源和訪客登入相同：IPv6 同一個 /64 裡換位址不會多出額度）；到了上限連正確的憑證也是 404，別的來源不受影響；憑證對了才看格式，不合是 400 | `TestDrillLogin` |
| D4 | 演練身分落庫（玩家表兩欄，一起給或都不給），統計讀場時跟著座位讀出：演練座位是那個演練、那個族群的 bot，訪客是真人，補位 bot 是 `fill`；backoffice 範圍只剩演練的列；演練的 bot 不上每日排行榜 | `TestMemoryOpsContract`、`TestPostgresOpsContract`、`TestDrillSeatsAreDrillBots` |
| D5 | bot 的 `play --drill-id --cohort` 用演練登入，憑證從環境變數 `MR_DRILL_KEY` 讀；兩個旗標要一起給；用戶端只把憑證送到 https 或本機，其他服務根連請求都不發 | `TestLoginFunc`、`TestDrillLoginOnlyOverSafeTransport` |
| D6 | 演練與真人不同房：真人一組、每個演練各一組，各自排隊與計時；用部署時的配對設定，演練工作階段與真人同時排隊（只差一個座位就滿房、演練先到、真人先到、同時湧入、斷線重連）重複 24 輪，永遠不同房；排隊中的組也算進房間上限 | `TestDrillNeverMeetsHumans`（L3，走登入與配對 API）、`TestDrillLobbiesNeverMix`（隨機交錯的性質測試）、`TestDrillDoesNotFillHumanRoom`、`TestDrillGroupsByDrillID`、`TestPendingGroupsCountTowardRoomLimit` |
| D7 | 資安快審（演練那張）的建議：演練憑證（含上一把）和營運金鑰（含上一把）相同就不啟動；失敗計次先扣一次再比對、對了才退回，同一個來源同時送很多個錯的憑證也只比對上限那麼多次，正確的登入不扣次；演練登入的 404 與不存在的路徑連整組標頭都相同；全部演練合計（打著的房加排隊中的組）最多占房間上限的四分之一（至少 1 間），超過回 `BUSY`，真人不受影響；`0003` 的約束先不驗舊列再另外驗 | `TestDrillKey`、`TestDrillLoginLimitHoldsUnderConcurrency`、`TestDrillLogin`、`TestDrillRoomsCapped`、遷移往返（`make migrate-check`） |
| D8 | 資安快審（#229）的建議：沒給演練登入的失敗上限時演練登入關著：連正確的憑證也和不存在的路徑逐位元相同、不建玩家，請求時不 panic；失敗上限照 D7 在同時送來的請求下也成立（`-race`） | `TestDrillLoginOffWithoutFailLimit`、`TestDrillLoginLimitHoldsUnderConcurrency` |
