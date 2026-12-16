# S2 老虎機第四款「霓虹冰川」（連消掉落＋倍數軌）：驗收條件

來源：[`engine.md`](../../games/slots/docs/spec/engine.md) §5.7、§12、[設計 README](../../games/slots/docs/design/new-mechanics/README.md)（決定 1–3、R-02、R-04）；款式規格 `games/slots/docs/spec/titles/neon-glacier.md` 與裁決紀錄在款式資料那張補上。

拆成幾個 PR 交付：引擎（機制與規格）、款式資料與數學、前端、e2e。每列寫明在哪一張驗；同一列跨 PR 時，後一張補齊。

| # | 條件 | 檢查方式 |
|---|---|---|
| G1 | 規格先行：引擎規格 §5.7、§12 與本檔跟引擎程式同一張合併；款式規格、企劃書、玩家規則（game-rules §9.3、§12.6、§16）與裁決紀錄跟款式資料同一張合併；美術規則書的第四款欄位要有生圖挑過的色票，跟素材同一張（前端 PR） | 引擎 PR、款式 PR、前端 PR；L0（`check-decisions`、`check-doc-tests`） |
| G2 | `cascade` 照 engine.md §5.7：中獎格子消除、剩下的往下靠、頂往前挪消掉的格數（取餘數）、新格子是輪帶上從新的頂起連續幾格；第 `k` 次掉落的贏分乘 `ladder[min(k, len−1)]`；掉到 `max_drops` 那一次照樣付錢、不再消除；不抽亂數（名目抽樣 0）；每次掉落記一個子局：頂、盤面、乘過倍數的贏分 | 引擎 PR；單元測試 `TestStepsMatchPrototype`、`TestStopsAtCap`、`TestJudgeMarksHits`、`TestStepSeesStopsAndStrips` |
| G3 | 與原型逐位相等：原型輪帶 30^5 組的掉落次數分布、基本局中獎組合數、掉落後的贏分總和、掉落後還有贏分的最大總贏分，與原型 JS 每一組開到停的窮舉相等；整局 RTP 19,253,263/20,250,000 由載入時的 V12 核對；8 組停點（掉落 0 到 6 次）的逐步結果相同 | 引擎 PR；`TestCensusMatchesPrototype`、`TestStepsMatchPrototype` |
| G4 | V8：倍數軌空的、第一格不是 1、有 0、超過 1,000、超過 16 格；`max_drops` 不在 1–100；參數多一個欄位或少了上限；判獎機制標不出中獎格子；停點組合超過 2^27；第 1 次掉落後還有贏分的組合一局超過 ⌊2^53 ÷ 1,000⌋ 倍；各一份被拒，另有一份合規只差 RTP 的對照 | 引擎 PR；`TestCompileRejects`、`TestLoaderRejectsBadParams`、`TestBindNeedsJudge`、`TestEnumerationLimits` |
| G5 | 期望值的兩種算法互相驗證：剪枝窮舉（判獎機制宣告的前 `m` 輪決定掉落次數）與逐一開獎（每一組照開獎的路徑開到停）在隨機小款式（3、4 輪，含 `m` 退成輪數的）統計逐項相等、期望值加總相等；「平均倍數 × 平均贏分」不等於精確值（R-04） | 引擎 PR；`TestCensusMatchesSpins`、`TestMeanProductIsNotExact` |
| G6 | 載入成本：5 輪各 30 格的輪帶窮舉一次單核 1 秒內；第四款資料進來後，`-race` 的整合測試總時間另行回報 | 引擎 PR（`BenchmarkCensus`）；款式 PR（L3 的時間） |
| G7 | 款式資料與數學報告：第四款 `rtp96` 的宣告 RTP 精確等於理論值（V12）；數學報告列 RTP、命中頻率、掉落次數分布、碰到上限的組合數（R-02）、最大贏分、變異數；蒙地卡羅在容許範圍內 | 款式 PR；L1（`mathreport`：`TestNeonGlacierExhaustive`、`TestNeonGlacierConvergence`、`TestCascadeCrossCheckBites`、`TestReportsUpToDate`）；引擎 `TestNeonGlacierDeclaredRTP` |
| G8 | 測試向量：`K`、承諾、版本雜湊與標準文字逐位元組相等；幾個 nonce 的停點、盤面、每次掉落的頂、盤面與贏分、抽樣次數與款式規格相同 | 款式 PR；`TestNeonGlacierVersionHash`、`TestNeonGlacierVectors` |
| G9 | 數學複核：照 `docs/math-review/` 的做法複核，紀錄寫下被複核的版本雜湊 | 款式 PR；協調線派機率快審（#297 的審查，紀錄 `games/slots/docs/math-review/neon-glacier-2026-12-16.md`）；L0 |
| G10 | 紀錄頁：展開一局時依序列出基本局、每一次掉落（消除的格子、倍數、贏分）、總贏分 | 前端 PR；L1（`historyCopy.test.ts` 的「連消的明細（第四款 G10）」、`cascade.test.ts` 的規格 §10 nonce 17／387）；L4（`games/slots/web/e2e/staging/cascade.spec.ts`「按「旋轉」到連消」：紀錄頁兩次掉落、贏分明細加起來是總贏分） |
| G11 | 驗算面板：用基本局的停點照 §5.7 重算每一次掉落；與紀錄相同時通過；改動任一個子局的盤面或贏分，顯示「驗算失敗」並標出第幾次掉落 | 前端 PR；L1（`verify.test.ts` 的「neon-glacier 的測試向量（連消，engine.md §5.7）」與「整局驗算：連消」：規格 §10 四個 nonce 逐位相同；改第 3 次掉落的盤面、第 5 次掉落的贏分、少記一次掉落各標出位置） |
| G12 | 未完成局：連消播放途中斷線，重連後依 Welcome 帶回的局直接顯示結果並送 Ack | 前端 PR；L3（共用的未完成局測試）；L4（`cascade.spec.ts`「連消播到一半重新整理」：呈現同一個結果、送確認，再整理一次不再呈現）。**還沒做到「直接顯示」**：重新整理後這個瀏覽器認得自己送出的局，照一般的局從基本局整段重播（第三款的鎖定重轉也一樣），game-rules §12.5、§12.6 要的是直接顯示最後的盤面與總贏分；修正另開（共用的未完成局處理），修好時 L4 加「整理後不出現快停」 |
| G13 | 營運統計：押注、派彩、局數含第四款；`Describe` 的 `theoretical_rtps` 列出 `neon-glacier`／`rtp96`，RTP 等於宣告值、σ² 等於數學報告的精確值 | 款式 PR；L3（`TestDescribeMatchesTitleData` 在預備環境逐一核對每一款的 RTP 與變異數） |
| G14 | e2e：在預備站的設定下打開第四款，實際按「轉」直到連消（固定的測試種子讓連消落在前幾局），看到消除、掉落與倍數，結束後贏分與紀錄頁一致 | `games/slots/web/e2e/staging/cascade.spec.ts`（L4，預備站設定、桌機與 Pixel 7 橫放、直拿三種）：固定種子的序號 1 基本局加兩次掉落共 24；播放中的版面（L-1601）；播放中按「略過全部」 |
| G15 | 畫面：主鈕在右下、次要動作在它左邊且較弱（播放中主鈕是「快停」、左邊是「略過全部」）；倍數軌看得到目前是第幾格，每一次掉落的贏分寫成「贏分 × 倍數」；線注鍵停用並寫原因；減少動態時不碎開不掉落、直接淡入；844×390、390×844、1280×720 三種尺寸的截圖；`ux-reviewer` 審過一次，擋交付的修完 | 前端 PR；`cascadeCopy.test.ts`、`cascadeHelp.test.ts`；截圖與審查紀錄 |
| G16 | 素材：方向用 easel 出 2–5 版並排挑選（提案時的四版關鍵畫面）；符號與背景照選定的方向生成，`slots.py check` 與 `asset-review` 通過；對外名稱、符號、字串只用通用詞 | 前端 PR；`/asset-review`；L0（公開字串掃描） |
| G17 | 上架：只上預備站（款式資料不寫 `stages`）；GM 的款式清單一列 `slots-neon-glacier`；版本雜湊釘住一列 | 款式 PR；L0（`check-gm-titles`）；L3（`TestStagingOnlyTitles`）；`TestVersionsArePinned` |
| A | 07 A 節：A1～A8 適用（有畫面） | CI；流程審查 |
