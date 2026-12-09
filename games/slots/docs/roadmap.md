# 老虎機路線圖（引擎與第一款）

交付項依序、各自成 PR；一個交付項對應一個 session（[CLAUDE.md](../../../CLAUDE.md)）。
驗收條件 B1–B18 是全 repo 共用的驗收清單，還沒進 repo（落地後連到 `docs/acceptance/`，由專案擁有者處理）；回報一律附指令與輸出（憲法第 7 條）。整份路線圖的門檻：B1–B17 全過、`make verify GAME=slots` 全綠、conformance 通過。

| # | 交付項 | 對應驗收條件 | 前提 | 狀態 |
|---|---|---|---|---|
| 1 | 企劃書、規格、規章：[design-brief.md](design-brief.md)、[spec/](spec/)、[../RULES.md](../RULES.md)；送數學複核，結論存 `docs/math-review/` | B1、B4 | 無 | 文件完成；數字已重算相符，**種子期的兩項待解**（issue #29） |
| 2 | 引擎 `games/slots/internal/{engine,sim,mech/lines}`：資料格式、結構驗證 V1–V12、機制介面與註冊表、純函式的一局計算、版本雜湊 | B2（載入時 RTP 精確相等） | 第 1 項的規格（[D-2026-12-09-C-01](../../../docs/decisions/2026-12-09-C-01.md)：不等複核） | 完成 |
| 3 | 數學報告產生器：理論 RTP、賠付組合表、全窮舉、蒙地卡羅、低波動門檻；CI 重新產生並比對 | B2、B3 | 第 2 項 | 完成 |
| 4 | 第一款資料 `games/slots/titles/neon-orchard/`：照抄規格；版本雜湊等於 [neon-orchard §11.1](spec/titles/neon-orchard.md) | B2、B4 | 第 2、3 項 | 完成；上架前要通過數學複核 |
| 5 | 結算套件 `games/slots/internal/settle`：`platform/ledger`（MongoDB 轉接器）、局紀錄唯一索引、帶條件的原子更新、序號連續、未確認的局、加總守恆的性質測試；附 explain 輸出 | B5、B6 | 第 2 項；`platform/ledger`（帳本模組，未就緒用介面替身） | 最小版完成（[D-2026-12-09-C-02](../../../docs/decisions/2026-12-09-C-02.md)）：記憶體儲存、只開一個版本；`platform/ledger` 與 MongoDB 未接 |
| 6 | 協定 `proto/slots/v1`；登入 `platform/session`；連線 `platform/wsconn` 與 `platform/web/net`；L3 重送與惡意用戶端 | B6、B7 | 第 5 項；buf 與產生碼設定（專案擁有者） | 最小版完成：登入、連線、Session 取代、L3 重送與惡意用戶端；`platform/session`、`platform/wsconn` 未交付，先複製並標記待遷移 |
| 7 | 前端：依介面設計的版面與符記；轉輪遮延遲、確認中、只重送同一局號、降級時停用旋轉；說明、紀錄、驗算面板；素材請求檔 | B12、B13 | 第 6 項；Design 產物與符記（介面設計）；美術風格（未核准用占位） | 最小版完成：設計稿甲、轉輪遮延遲、確認中、只重送同一局號、斷線時停用旋轉、說明；紀錄頁、驗算面板、換種子未做（待補 `history`） |
| 8 | bot（Go）：自己記總帳以便對帳；arcadeops 統計端點 | B15 的前提 | 第 6 項；`proto/arcadeops`（平台模組） | 完成：`games/slots/cmd/bot play`，每局用自己記的帳核對伺服器回的餘額，部署後檢查用它；`--drill-id`、`--cohort` 走演練登入。arcadeops v1 統計端點在獨立的統計監聽埠（[game-rules §17](spec/game-rules.md)），bot 總帳與統計逐位相等（L3）。待遷移：完整界線、工作階段與在線取樣、下注確認延遲、用戶端回報 |
| 9 | 測試：B2–B13 全部到位，含四種網路條件（含換種子遇到 `RATE_LIMITED`）、各斷線時機、UI 檢查 | B8–B13 | 第 7 項；`tools/netsim` | 未開始 |

不在本路線圖的條件：B14（預備環境冒煙）、B15（營運後台與演練）、B16（紅隊與突變測試）、B17（時數腳本；起點記在 [企劃書 §12](design-brief.md)）、B18（擁有者試玩）。

## 第一版的範圍

issue #29 關閉前，第 5–7 項照 [D-2026-12-09-C-01](../../../docs/decisions/2026-12-09-C-01.md) 縮小：

- 只開一個版本組合，不做版本切換；種子核對不符就停下來顯示原因，不自動重試、不自動換種子。用戶端狀態機第一版逐列的做法與依據見 [game-rules §2.4](spec/game-rules.md#24-第一版的範圍)。
- 帳本與局紀錄先用記憶體儲存，換版或重啟後積分重來；登入與連線從搶記憶體複製，標記待遷移到 `platform/`。
- 做換種子（待補 `history`）時，種子警示與「這一期不是在這個瀏覽器啟用的」標示的出口都改成「在這個瀏覽器換一次種子」，不只是重新整理；[D-2026-12-09-C-05](../../../docs/decisions/2026-12-09-C-05.md) 留下的「看過警示、重新整理後只標示」到那時才算補完。
- 每個對外頁面從第一個前端 PR 起就有純積分聲明。

## 上架前的數學複核

- `math-reviewer` 的結論是「通過」，或「必須修」全部處理完並重新複核。
- 結論檔記下被複核的三個版本雜湊，與 [neon-orchard §11.1](spec/titles/neon-orchard.md) 相同。
- 之後若改了輪帶、賠付表或線，雜湊會變，要重新複核才能上架。

## 落後時

照專案擁有者排的砍除順序處理，不降低驗收條件的門檻；缺的項目留在待補清單，清單上還有老虎機就不上架。
