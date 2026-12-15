# 驗收：百家樂的演練登入與演練桌（營運後台配合第 4、5 項）

H 線，2026-12-11。依據：`platform/opsmetrics/SPEC.md` §3「bot 身分只能由演練憑證取得」、§2 演練憑證的輪替；D 線說明第 4 項（`MR_DRILL_KEY`、失敗回 404 並計入上限、訪客永遠是真人、bot 帶 `--drill-id`/`--cohort`、演練憑證只送到 https 或本機，照老虎機的 `TestDrillLogin`）。第 5 項：§9「演練與真人不同房」（§11 逐款開放的條件），R1–R3。

| 編號 | 條件 | 驗證 |
|---|---|---|
| D1 | 演練 bot 的玩家編號 `bot.<演練>.<族群>.<UUID>` 帶得回演練與族群；同一次演練、同一族群的兩個 bot 是不同玩家；演練編號或族群不合 `^[a-z0-9-]{1,40}$` 就不簽 | `TestNewPlayerRoundTrips`、`TestNewPlayerRejectsBadIDs` |
| D2 | 訪客的玩家編號與任何不合格式的字串一律是真人 | `TestGuestsAreHuman` |
| D3 | `MR_DRILL_KEY`（輪替時另給 `MR_DRILL_KEY_PREVIOUS`）每把至少 32 位元組；只給上一把、太短都不啟動；錯誤訊息與日誌欄位不帶憑證；沒給就不開演練登入；和營運金鑰（含上一把）、登入密鑰（`MR_JWT_SECRET`）相同就不啟動 | `TestDrillConfig` |
| D4 | 統計的玩家維度從玩家編號讀：演練 bot 帶演練與族群，訪客是真人 | `TestPlayersFromID` |
| D5 | `POST /v1/auth/drill`：目前與上一把都收；憑證缺少、錯誤、不是 Bearer、沒開演練登入，回應都和不存在的路徑一模一樣（404）；憑證對了，演練編號或族群不合格式回 400；同一個來源（IPv6 是一個 /64）失敗 10 次之後連正確的憑證也是同樣的 404、沒有 Retry-After；別的來源不受影響；成功不計入；同一個來源同時送很多個錯的憑證，拿去比對的也不超過上限（先扣一次再比對、對了才退回，L-809）。失敗上限用 `platform/sourcelimit` 的 `Rate`，由 app 建立（`api.NewDrillFails`）放進設定，不另寫一份；表最多 1 萬個來源，表滿時擠掉哪一筆照模組的規則（先擠已經回滿的）。被擋的來源在灌表時可能被擠掉而解封，不另外防：要擠掉它得先帶進一萬個以上的新來源，每個新來源本來就各有 10 次 | `TestDrillLogin`、`TestNewDrillFails`、`TestDrillLoginUsesConfiguredFails`、`TestDrillLoginLimitHoldsUnderConcurrency` |
| D6 | bot：`--drill-id` 與 `--cohort` 要一起給，演練憑證只從環境變數 `MR_DRILL_KEY` 讀；請求帶 Authorization、演練編號與族群；服務根不是 https 也不是本機時，送出任何請求之前就拒絕；演練登入不跟轉址（收到轉址當登入失敗，憑證不送到轉址目標） | `TestDrillFlags`、`TestDrillLoginRequest`、`TestDrillKeyOnlyOverHTTPSOrLoopback`、`TestDrillLoginNoRedirect` |
| D7 | 真人與三組演練 bot（`d1/a`、`d1/b`、`d2/a`）同時玩，統計依玩家種類、演練與族群分組，每一列都等於那一組自己記的押注與派彩 | `TestDrillBotsSplitInStats`（L3） |
| R1 | 有演練憑證時有兩張桌：真人只進真人桌、演練 bot 只進演練桌。真人桌坐到只差一個座位，一位真人和四個演練 bot 同時排隊進桌，重複 10 輪，真人每輪都坐得下真人桌、演練 bot 都在演練桌；演練 bot 的憑證拿到真人桌、訪客的憑證拿到演練桌，Hello 之後以 4001 關線、不入座 | `TestDrillNeverMeetsHumans`（L3） |
| R2 | 沒給演練憑證就只有真人桌：`/v1/ws/drill` 和不存在的路徑一樣 404 | `TestNoDrillTableWithoutKeys`（L3）、`TestDrillWSRoute` |
| R3 | 演練登入回應的 `ws_url` 是演練桌 `v1/ws/drill`、訪客的是 `v1/ws`；演練桌的連線和真人桌一樣先過每來源的連線上限；有演練憑證卻沒有演練桌時演練登入不開（404） | `TestDrillLogin`、`TestDrillWSRoute` |
