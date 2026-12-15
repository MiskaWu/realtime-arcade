# D 營運統計的回報總額：驗收條件

來源：協調線 2026-12-16 指派。老虎機第五款「霓虹蜂巢」有跨局收集條，一局的回報（這一局開出的贏分加上存進收集條的值）和玩家實際入帳不同；
決定 `payout_total` 維持實際入帳、帳本對帳不動，`arcadeops.v1.EconomyValues` 加 `optional int64 return_total`，沒帶等於 `payout_total`。
統計介面規格 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) §6、§6.1、§6.1.1、§9。擋的是老虎機第五款的驗收 H14，不擋預備站。

不在這裡：老虎機填這個欄位與它的契約測試（C 線）。

| # | 條件 | 檢查方式 |
|---|---|---|
| RT1 | 協定只做相容變更：`EconomyValues` 加 `optional int64 return_total = 7`，`buf breaking` 對 `origin/main` 通過；SPEC 寫明定義、合併規則（不帶的一方當成它的派彩再加）、母體與 R、σ² 的口徑 | `make proto-check`；SPEC §6、§6.1 |
| RT2 | 有預設值的欄位不用各款列來源：哪些欄位要列來源、哪些有預設值由 `platform/opsmetrics` 一處宣告，各款的 Describe 測試讀它；協定加了欄位而沒歸到兩種之一就紅；有預設值的欄位一定是 optional、預設來源存在且型別相同 | `TestSourceFields`；三款的 `TestDescribe` |
| RT3 | 回報沒帶等於派彩、帶了用帶的值（含 0） | `TestReturnOf` |
| RT4 | 後台的實際 RTP 與容許帶用回報；押注、派彩、莊家淨收照舊是實際入帳；帶了回報的列在實際值旁註明「以回報計」、算法寫「回報 ÷ 押注」；同一個（版本, 種類）一筆帶、一筆不帶照合併規則加；都沒帶的遊戲頁面和以前一樣 | `TestRTPByReturn`、`TestRTPWithoutReturnUnchanged` |
