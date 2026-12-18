# 搶記憶體 規章

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）。
本檔的數值原本寫在憲法第 2、3、4、5 條（2026-12-08 修憲時搬來，依擁有者 2026-12-07 的授權）。數值的唯一來源仍是規格與 `internal/sim/rules/rules.go`；本檔只指向它們，改數值先改規格。

## 基本資料

- 類型：即時多人（四人同房，伺服器權威的 tick 模擬）
- 規格：[game-rules.md](docs/spec/game-rules.md)、[netcode.md](docs/spec/netcode.md)、[protocol.md](docs/spec/protocol.md)　企劃書：[design-brief.md](docs/design-brief.md)　設計產物：[design/](docs/design/README.md)
- 使用的 platform 模組：`session`、`fairness`、`svclink`、`opsmetrics`（其餘照 ADR-0003 與 `scripts/platform-modules.tsv` 的期限改用）
- 協定套件：`memoryrush.v1`（`proto/memoryrush/v1/`）

## 憲法條文對應

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | 惡意用戶端送出非法角度、超速開火、偽造 `client_seq`，全數被拒且籌碼不變；被拒的輸入不留公開痕跡 | `TestMaliciousFiresAreRejectedWithoutSideEffects`、`TestRejectedInputsLeaveNoPublicTrace`、`TestFireValidation` |
| 第 2 條 | `internal/sim` 只允許純計算的標準庫套件（depguard `sim-pure`）；不出現浮點、`go` 敘述、`map` 走訪；同種子同輸入同雜湊以 `-count=20 -race` 執行；穩態 `Step` 零配置 | `.golangci.yml`、`scripts/check-sim-purity.sh`、`TestDeterminism`、`TestStepAllocs` |
| 第 3 條 | 籌碼守恆、餘額非負、每次命中的期望派彩恰為押注的 96%、行情不影響帳本；每局只結算一次：同一（座位、`client_seq`）在重複、亂序、重送（含重連後重送）下最多押注一次、恰好結清一次，同一局落庫只算第一次 | `TestLedgerConservation`、`TestRTPExhaustive`、`TestRTPConvergence`、`TestMarketIndependence`、`TestBulletsSettleInIDOrder`、`TestSettleOnceUnderDuplicateReorderAndRetry`、`TestRetriedFireAfterReconnectSettlesOnce`、`TestMemoryOpsContract`、`TestPostgresOpsContract` |
| 第 4 條 | `memoryrush.v1` 只做向後相容變更；產生碼不漂移 | `make proto-check`、`make gen-check` |
| 第 5 條 | 動到 sim 非測試檔要同時動到測試；黃金重播只能經 `make golden-update` 重寫；`rules_version` 與黃金檔表頭不一致時 L2 失敗 | `scripts/check-sim-tests.sh`、`make verify-l2` |
| 第 13 條 | 本遊戲的 `shared` 與協定產生碼不被其他遊戲 import | `.golangci.yml` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| 帳本不變量 | 任一 tick 結束時 `Σ chips + escrow + house = 4000`；`chips ≥ 0` | [game-rules §10 定理 1、2](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestLedgerConservation` |
| 理論 RTP | 每次命中的條件期望派彩 = 押注 × 96%，與玩家策略無關 | [game-rules §10 定理 3](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestRTPExhaustive`、`TestRTPConvergence` |
| 收斂容許誤差 | 4σ，σ 由 §10 的變異數表推導 | [game-rules §10](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestRTPConvergence` |
| 數學報告 | 每種目標的派彩機率、每次命中 RTP 與變異數（精確值，窮舉真正的結算函式）；每次命中模擬與整局模擬都在 ±4σ 內。憲法第 3 條「CI 產生數學報告，未過不得合併」：L1 重新產生，和提交的不同就失敗 | [math-report.md](docs/math-report.md)、[game-rules §10](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestReportUpToDate`、`TestExactMatchesSpec`、`TestSimulationsWithinTolerance`、`games/memory-rush/docs/math-report.md` |
| 三角函數表 | 角度單位 4096，表與 `shared/trig.json` 一致 | [game-rules §3](docs/spec/game-rules.md#3-座標時間與數值表示) | `TestTrigTablesMatchSharedJSON`、`TestTablesHash` |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 行情不得影響籌碼、命中與擊殺 | 行情是演出，不是帳本；換掉行情函式結果完全不變 | `TestMarketIndependence`、`.golangci.yml` |
| 每局只結算一次：同一（座位、`client_seq`）最多一筆押注、一個開火事件，有押注的恰好一筆結清（輸、派彩或退款）；重送不改變任何結果；同一局再落庫一次（內容不同也一樣）回重複、什麼都不留下 | 憲法第 3 條。結算鍵是（場次、座位、`client_seq`）（[game-rules §4、§10 定理 1、§15](docs/spec/game-rules.md)）；擋重送的是「`client_seq` 必須大於上一個」（過期序號拒絕），不是開火冷卻 | `TestSettleOnceUnderDuplicateReorderAndRetry`、`FuzzSettleOnce`、`TestRetriedFireAfterReconnectSettlesOnce`、`TestMemoryOpsContract`、`TestPostgresOpsContract`：L1 性質測試把每發開火延後 0–3 tick、15% 多送一份、偶爾把 20 tick 內送過的全部重送，每 tick 的狀態雜湊和只收第一份的同一局相同，多送的份數恰好等於多出的過期序號拒絕；L3 經真實連線斷線 2 秒、重連後重送同一個序號，回 STALE_SEQ，落庫的分錄裡這一發押注 1 筆、結清 1 筆；落庫契約（記憶體版與 PostgreSQL 版）同一局再寫一次回 ErrDuplicate，分錄、座位、排行榜與重播都是第一次的 |
| 玩家可以重算整局（驗牌） | 開局承諾種子、局終公開；竄改重播一定被發現 | `TestReplayDetectsTampering`、`TestVectorsPRF` |
| Go、TypeScript、Python 三種實作逐位元一致 | 前端預測與驗牌要和伺服器算出同一個結果 | `TestVectorsHash`、`TestVectorsPath`、`TestVectorsBullet` |

## 營運統計

介面以 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) 為準；做法的裁決是 [D-2026-12-10-M-01](../../docs/decisions/2026-12-10-M-01.md)，搶記憶體的對應寫在 [game-rules §15](docs/spec/game-rules.md)。
傳輸、營運金鑰、範圍檢查與同時查詢的名額用 `platform/svclink` 與 `platform/opsmetrics` 的外殼（ADR-0006）；本遊戲只實作外殼背後的查詢。
待遷移：查詢核心（驗證、分桶、過濾）和老虎機各一份（遊戲之間不得互相 import），`platform/opsmetrics` 提供共用版後改用；分錄寫在本遊戲自己的表，`platform/ledger` 有 PostgreSQL 轉接器並支援 SPEC §10 P 列的結算鍵與分錄種類後遷過去。
完整界線（SPEC §4）也是本遊戲自己的做法（下表「完整界線」三列，照 ADR-0004 草稿的租約加守門，表在本遊戲的遷移 `0004_ops_fence.sql`），共用機制就緒後遷過去。

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 統計端點只在統計監聽（svclink 雙向憑證）：只收 `backoffice.<專案>.internal`，別的身分與別把 CA 簽的憑證握手就失敗；要營運金鑰（目前與上一把）；公開埠上是 404 | SPEC §2、ADR-0006：後台以外的人連端點在不在都看不出來 | `TestStatsLink`、`TestStatsEndToEnd` |
| backoffice 範圍只收 `player_kind = BOT` 加演練的查詢形狀，其他 403；`drill_id` 為空的紀錄（補位 bot 與真人）在累加與列數上限之前排除 | SPEC §2：營運後台只看演練，不看真人與補位 bot | `TestStatsLink`、`TestBackofficeExcludesEmptyDrill`、`TestBackofficeExclusionComesBeforeRowLimit` |
| 有 `MR_STATS_PORT` 才開統計監聽，這時營運金鑰、edge 網段（私有位址的 /24 或更窄）、專案、位子都要給，埠號不和公開埠、管理埠相同（比數字：前面帶 0、服務名稱都換成埠號再比）；監聽綁在 edge 網段裡自己的位址；組不起來（憑據讀不到或是別款的、找不到 edge 位址、埠被占用）就不啟動，`Serve` 回錯誤前收掉連線池；都沒給時不開、啟動照常 | 設錯時寧可不啟動，不讓統計監聽對外；也不擋本機與測試 | `TestStatsListener`、`TestStatsLinkFailsFast`、`TestServeOpensStatsLink`、`TestServeClosesWhenStatsLinkCannotStart`、`TestStatsListenerIsOptional` |
| 上一列唯一的例外是憑據過期（`svclink.ErrExpired`：其他條件全部通過、只過了到期日）：伺服器照常啟動、照常收玩家，統計監聽與 GM 監聽都不開，記一筆 Error；還沒生效、或過期之外另有一處不對，照舊不啟動 | 設定錯在部署當下就會發現；過期是部署之後才發生，下一次重啟不能把玩家擋在外面 | `TestExpiredLinkStillServesPlayers`、`TestExpiredLinkOnlyExcusesExpiry` |
| 管理埠的主機只收 IP 字面值或 localhost；開埠之後再驗實際綁到的位址，不是本機或私有網段就不啟動 | 主機名與 `0:port` 這類縮寫綁到哪裡由解析器與作業系統決定，設定檢查驗不到 | `TestBindAddressGuards`、`TestServeChecksBoundAddresses` |
| 部署版本讀 `MR_BUILD_VERSION`（映像標籤）：統計的 `build_version`、`Describe`、`Welcome.server_build` 與重播檔共用；格式不合不啟動，沒給時用 git 版本 | 預備站後台只公開目前部署版本上的演練（裁決 D-2026-12-11-D-01），版本對不上就不公開 | `TestBuildVersion`、`TestServeOpensStatsLink` |
| 演練身分只由伺服器簽發：演練登入要演練憑證（`MR_DRILL_KEY`，比較方式與營運金鑰相同），失敗不分原因一律和不存在的路徑一樣回 404（整組標頭也相同）並計入上限（每個來源每分鐘 10 次；先扣一次再比對、對了才退回，同時送來的請求也不超過），到了上限也是 404；演練憑證和營運金鑰（各含上一把）相同就不啟動；憑證對了才看演練編號與族群的格式；bot 只把演練憑證送到 https 或本機；訪客永遠是真人 | SPEC §3：真人不能把自己標成 bot 躲出統計；沒有憑證的人探不出端點 | `TestDrillLogin`、`TestDrillKey`、`TestDrillLoginLimitHoldsUnderConcurrency`、`TestDrillLoginOnlyOverSafeTransport`、`TestLoginFunc` |
| 演練登入的玩家算成那個演練的 bot：玩家記著演練與族群（兩個一起給），統計讀場時跟著座位讀出來；訪客是真人、補位 bot 是 `fill`；演練的 bot 不上每日排行榜 | SPEC §3：後台分得出演練、族群、補位 bot 與真人；排行榜只有真人 | `TestDrillSeatsAreDrillBots`、`TestMemoryOpsContract`、`TestPostgresOpsContract` |
| 演練與真人不同房：演練工作階段與真人同時排隊永遠不同房（含只差一個座位就滿房、演練先到、真人先到、斷線重連）；真人一組、每個演練各一組，各自排隊與計時，排隊中的組也算進房間上限；全部演練合計（打著的房加排隊中的組）最多占房間上限的四分之一（至少 1 間），超過回 `BUSY` | SPEC §9、§11 開放的前提：真人不會和演練的 bot 同房，演練的數字也不混進真人 | `TestDrillNeverMeetsHumans`、`TestDrillLobbiesNeverMix`、`TestDrillDoesNotFillHumanRoom`、`TestPendingGroupsCountTowardRoomLimit`、`TestDrillRoomsCapped` |
| 完整界線的寫入側：每個執行個體在資料庫登記一列水位與 30 秒租約，每 5 秒續約、把水位推到「還在打的房間與還沒寫完的場最早的歸屬時刻」與資料庫的現在較早的一個（只進不退）；寫一場時在同一個交易裡先對自己的登記列取共享鎖，已被標成下線、或那一場最早的歸屬時刻早於水位就擋下：場照寫（重播、排行榜），營運紀錄不寫、統計不讀，交易提交後計 `mr_ops_fenced_total`；資料庫在連線於交易裡閒置 30 秒時結束它 | SPEC §4 性質 2：回報過界線之後，歸屬時刻早於它的寫入不會再生效；一場的歸屬時刻都不早於開局，所以開房時刻擋得住整場 | `TestCompleteUntilProperties`、`TestCompleteUntilWriteStalledInsideGuard`、`TestCompleteUntilWrongImplementationsFail`、`TestPoolSetsIdleInTransactionTimeout`、`TestFencedCountedAfterCommit` |
| 完整界線的讀取側：統計請求先把租約過期的登記標成下線（等守門的共享鎖，等鎖上限 1 秒，等不到這次就不標），再用一個短的可重複讀交易鎖住已發布的界線、取「未下線的最小水位」與資料庫的現在較早的一個、和已發布的值取大寫回並提交（序列化衝突重試 3 次，等鎖逾時回 `UNAVAILABLE`），之後另開唯讀的可重複讀交易讀資料，不拿鎖；記憶體儲存回 0（不提供界線） | SPEC §4 性質 1、3、4：歸屬時刻早於界線的場在發布前都已提交（水位要等寫入交易放掉共享鎖才推得過去），晚讀只多看到界線之後的資料，仍是同一個讀取點；發布的值不倒退，跨執行個體與重啟都算；讀資料不拿鎖，後台跑長查詢時換版，新行程的登記照樣完成 | `TestCompleteUntilProperties`、`TestCompleteUntilSameReadPoint`、`TestCompleteUntilWrongImplementationsFail`、`TestStatsEndToEnd`、`TestRegisterNotBlockedByLongStatsQuery` |
| 完整界線的接線：落庫版開機就登記、關機排空落庫之後標成下線；水位先問房間登錄表（最早的開房時刻）、再問落庫器（還沒寫完的場最早的歸屬時刻），房間先把結果交給落庫器才離開登錄表；開房與取水位時都清掉已離開登錄表的房間（記憶體儲存不取水位，記錄也不會一直長大）。SPEC §9 的帳本另外寫、作廢退款一直重試、在線取樣、重連寬限四種情境不適用：帳本與退款和局同一個交易寫，在線與工作階段不提供 | 正常關機不必等租約過期界線才前進；兩個來源之間沒有空檔 | `TestAppRegistersAndRetiresWriter`、`TestTrackedRoomsFloor`、`TestTrackedRoomsPruneOnStart`、`TestWriterFloorHoldsUntilSaved` |
| 完整界線的時鐘偏差：資料庫的現在是基準。行程時鐘比資料庫慢 X 秒時，登記（開機，或被標成下線後重新登記）之後約 X 秒內開的場被擋下；行程時鐘往回撥 J 秒時，之後約 J 秒內開的場同樣被擋下（照寫、統計不讀，看 `mr_ops_fenced_total`）。比資料庫快不擋，只是那些紀錄留在未完成的桶比較久。部署靠主機的時間同步，偏差應在 1 秒內【推論，未量】 | 水位取行程的時刻與資料庫的現在較早的一個、登記從資料庫的現在起算：寧可少算幾場，也不讓晚到的資料改到已完成的桶 | `TestSlowClockFencesOnlyFirstSeconds`、`TestCompleteUntilProperties`（時鐘差 5 秒、途中再往回撥 2 秒） |
| 範圍與列數的上限照 SPEC §4（本文與同時查詢的上限在外殼） | 後台查詢不拖垮遊戲 | `TestQueryRejectsBadShapes`、`TestQueryRejectsTooManyRows` |
| 查詢範圍兩端限在 0 到 2^53 毫秒，先限值域再相減與分桶 | 相減溢位會繞過範圍上限、讓分鐘桶配置失敗（game-rules §15） | `TestQueryRejectsBadShapes` |
| 結算與退款紀錄由房間從事件組出，分錄由 sim 的籌碼帳寫下，兩側和局紀錄同一個交易落庫；加總等於座位總帳 | SPEC §6.3：兩條程式路徑才算對帳；狀態雜湊與黃金重播不變 | `TestOutcomeCarriesOpsRecords`、`TestEveryMoveIsJournaled`、`TestJournalAgreesWithSeatTotals`、`TestMarketIndependence` |
| 金額、重複結算與帳本對帳照 SPEC §6.1–§6.3；歸屬與重複在整場上算完才套範圍與過濾 | 後台靠這些數字發現重複派彩與漏寫分錄（憲法第 3 條） | `TestQueryAmounts`、`TestDuplicateSettlements`、`TestLedgerReconciliation`、`TestOrphansUseTheirOwnTime`、`TestDuplicatesInPostgres` |
| 找場時一筆紀錄碰到範圍就讀整場，不用場的起訖裁剪、不先套維度過濾 | 裁決 M-01 第 6 點：否則場外的重複會漏掉 | `TestDuplicatesInPostgres`、`TestMemoryOpsContract`、`TestPostgresOpsContract` |
| 局數一場在每一列各算一次，歸到結束的時刻；下注玩家數真人與補位 bot 分開 | SPEC §6.4 | `TestRoundsAndPlayers`、`TestStatsEndToEnd` |
| 回應不帶玩家編號、場次編號 | SPEC §1：不洩漏玩家識別資訊 | `TestResponsesDoNotLeakIdentity`、`TestStatsEndToEnd` |
| 理論 RTP 與變異數從規則數值算出，並和從規格賠率表（§5、§7）推導的值、§10 的變異數表逐位相等；§10 的名稱和 §5 完全相等，每種目標剛好對到一列 | 數值只有一個來源（game-rules §10）；推導從規格讀，不從實作抄 | `TestDescribe`、`TestTheoryFromSpec` |

## GM 監聽（唯讀）

GM 後台的客服查一位玩家的局紀錄用，規格在 [protocol.md §9](docs/spec/protocol.md)，驗收條件在 [g-mr-gm-lookup](../../docs/acceptance/g-mr-gm-lookup.md)。
搶記憶體沒有跨局的積分（擁有者已拍板維持只查詢，ADR-0005 決策 11），所以只有讀取路由、不改資料庫的任何一列。
撤回：刪掉部署表裡 `memory-rush MR_GM_PORT` 與 GM 的 `MR_GM_MEMORY_RUSH_PORT` 這一對，下次部署就關，資料庫不用還原。

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 內部連線的憑據過期時，GM 監聽和統計監聽一起不開，伺服器照常啟動（條件同上面統計監聽那一列） | GM 查詢是輔助，不拖著遊戲停 | `TestExpiredLinkStillServesPlayers`、`TestExpiredLinkOnlyExcusesExpiry` |
| 有 `MR_GM_PORT` 而且 `MR_STAGE=next` 才開；`prod` 或沒設時不開、啟動時記警告寫明原因；`MR_STAGE` 其他值、每小時上限不是 1 到 3,600、埠號和公開埠、管理埠或統計監聽相同，伺服器不啟動 | ADR-0006 決策 5：只在預備站；漏設環境時是關，不是開 | `TestGMListener`、`TestGMOnlyOnItsOwnListener` |
| 只收 `gm.<專案>.internal` 的用戶端憑證（控制範圍），別的身分、別的專案、別把 CA 簽的憑證握手就失敗；只有 GET；公開埠與管理埠沒有 `/gm/v1/` 的路徑（404）；`Serve` 開監聽、綁在 edge 網段裡自己的位址，收到停機訊號時在排空房間之前關 | ADR-0006 決策 2、8、9：只有 GM 碰得到；只讀的監聽不必陪房間排空 | `TestGMLink`、`TestGMOnlyOnItsOwnListener`、`TestServeOpensGMLinkAndClosesItFirst` |
| 每次查詢在 `READ ONLY` 交易裡、帶 2 秒陳述式等待上限；查清單與明細前後各表的列數與內容雜湊相同；整個請求另有 2 秒總期限，包含向連線池借連線的等待 | 只讀是結構保證，不靠處理程式記得不寫；連線池被落庫佔滿時 GM 不會一直掛著 | `TestGMLookupIsReadOnly`、`TestGMLookupDeadlineCoversConnWait`、`TestDeadlineCoversWholeRequest` |
| 只回被查的那位玩家自己座位的資料；回應的鍵與型別和共用樣例逐欄相同，沒有名稱、建立時間、演練欄位、種子、其他座位；同局其他真人用別人的玩家編號查是 404 | ADR-0005 決策 11：能識別真人的資料一概不回 | `TestShapesMatchExamples`、`TestGMLink`、`TestMemoryGMContract`、`TestPostgresGMContract` |
| 上限由遊戲自己擋：台北日期含頭尾最多 7 天、`to` 不晚於今天、`from` 不早於 90 天前也不晚於 `to`、只給一個日期，都回 400；清單一頁 50 局、游標接得上不重不漏，偽造的游標只會縮小結果；明細超過 500 筆回 503 並記 Error；同時第 3 個查詢與每小時上限到頂回 503 `busy`，不合格的請求不扣每小時的次數 | ADR-0006 決策 6：不信 GM 已經檢查過 | `TestListRejects`、`TestListPagesWithCursor`、`TestDetail`、`TestConcurrentLimit`、`TestHourlyLimit`、`TestMemoryGMContract` |
| 局號與玩家編號只收小寫的 UUID：`.` 與 `..` 沒編碼時被路由器轉址、編碼過的回 400，都不碰資料庫 | 路徑參數不得被當成路徑片段解讀 | `TestDetailRejects`、`TestListRejects`、`TestGMLink` |
| 只查得到已落庫的局：進行中的局查不到，落庫之後查得到，明細是這個座位被接受的每一發；被統計守門擋下的局照樣查得到、明細是空的；bot 的座位查不到；演練玩家照樣查得到 | protocol.md §9「查得到哪些局」 | `TestGMFindsMatchOnlyAfterPersist`、`TestGMLookupFindsFencedMatch`、`TestPostgresGMContract` |
| 每次查詢記一筆 Info（路由、玩家編號、範圍或局號、筆數、耗時），不記回應的數字 | 遊戲這邊留得下誰的資料被查過；誰查的記在 GM 的稽核 | `TestLogsEachLookup` |
| 部署：只有預備站給 `MR_STAGE=next` 與 `MR_GM_PORT`，和 GM 的 `MR_GM_MEMORY_RUSH_PORT` 同值成對；正式包沒有任何一列 | ADR-0006 決策 5 的另外兩道 | `deploy/bundle/check.test.sh` |
| 清單走 `match_players_day_idx`，明細的結算與退款各走 `mr_settlements_key`、`mr_refunds_key`（查詢文字直接取自 `db/queries/gm.sql`） | 不加索引也查得快；結果存在 `perf/explain/` | `make explain` |

## 弱網路門檻

尚未強制：四種網路條件的共用套件（`tools/netsim`）由 F0 線交付，本遊戲的門檻數字由 FA 線填入。見 `scripts/conformance-pending.tsv`。

## 斷線時的行為

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| 對局中斷線後重連 | 保留座位與序號，從快照續傳 | 回到原座位，籌碼與子彈狀態不變 | `TestReconnectResumesSeatAndSequence` |
| 同一玩家開第二條連線 | 新連線取代舊連線 | 只剩一個畫面在操作 | `TestSecondConnectionReplacesFirst`、`TestSamePlayerTwiceKeepsOneSeat` |
| 配對中斷線再加入 | 已入座就回原座位，不另開房 | 同一間房、同一個座位 | `TestRejoinWhileSeatedReturnsSameSeat` |
| 用戶端讀太慢 | 佇列滿就踢掉，讓它以快照重連；其他人不受影響 | 被踢的人重連後回到局中 | `TestSlowConsumerIsKickedWithoutHurtingOthers` |
| 用戶端違反協定 | 只關掉違規的那條連線 | 其他玩家照常進行 | `TestProtocolViolationsCloseOnlyTheOffender` |
| 同一來源同時開太多連線，或一個區塊灌大量不送 `Hello` 的連線 | 每個來源最多 16 條；完成握手的來源數與還沒完成握手的連線有全站與區塊上限，連線總數最多 2,048 + 512 × 16 = 10,240 條，超量在升級之前回 429／503，還沒完成握手的滿了擠掉最舊的（[protocol §3、§5](docs/spec/protocol.md#5-訊息一覽與限制)，`platform/sourcelimit`）；訪客登入每來源每分鐘 10 次，IPv6 以 /64 為一個來源 | 被擋的人看到連線失敗並退避重連；別的來源照常進房 | `TestSourceLimitWithLiveConnections`、`TestWSPerSourceRejectedBeforeUpgrade`、`TestWSGoesThroughSourceLimit`、`TestGuestLimitIPv6Keyed64`、`TestConnLimits`、`TestConnLimitsKeepMemoryBound`、`TestSourceLimits` |

## UI 門檻

尚未強制：UI 檢查套件（`tools/uicheck`）由 F0 線交付，版面與狀態稿由 UX 線交付。見 `scripts/conformance-pending.tsv`。

## 數學複核紀錄

尚無獨立的數學複核紀錄檔；Fable 5.2 的複核列在 `scripts/conformance-pending.tsv`。
