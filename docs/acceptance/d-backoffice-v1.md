# D 營運後台（唯讀公開頁第一版）：驗收條件

來源：[docs/handoff/05-session-prompts.md](../handoff/05-session-prompts.md)「D 營運後台」交付 4、5 的最小集（協調線 2026-12-09 指定：每款每版本的實際 RTP 對理論值與容許帶、押注、派彩、淨額、局數、同時在線），
[07](../handoff/07-acceptance-criteria.md) 的 F 節，[ADR-0002](../adr/0002-ops-backoffice.md) §8，統計介面規格 [platform/opsmetrics/SPEC.md](../../platform/opsmetrics/SPEC.md) 的 §4、§6.1、§6.4、§11。

範圍：`platform/backoffice` 的伺服器與頁面，資料只經各遊戲的 `GameStatsService`；各遊戲的統計端點還沒實作，用契約替身（`platform/backoffice/statsfake`）做頁面與測試。
不在這一版：DAU、新訪客、工作階段長度、重連與去同步、重複結算與帳本對帳差額、延遲 p99、部署與演練與 GM 操作的標記、對帳測試（F2，等演練線與各遊戲端點）、四種網路（F5）、uicheck（F6，ui-kit 元件程式還沒有）。

| # | 條件 | 檢查方式 |
|---|---|---|
| BO1 | 每款遊戲、每次公開的演練、每個（RTP 版本, 下注種類）顯示實際 RTP、理論值、理論值 ±3σ 的容許帶；帶外標「超出」，有效樣本數不到 10,000 標「樣本不足」不判定；σ² 或平方和缺少時不畫帶（SPEC §6.1.1） | `go test ./platform/backoffice/...` 的 `TestRTPBandVerdicts` |
| BO2 | 每次公開的演練顯示押注、派彩、莊家淨收（押注 − 派彩），標明是遊戲內虛擬積分；局數；同時在線的峰值與平均（SPEC §6.4） | `TestPageShowsDrillNumbers` |
| BO3 | 每個數字可點開看到來源：遊戲 `Describe` 給的欄位來源（說明、查詢原文），以及後台送出的查詢（F1） | `TestEveryNumberHasSourceAndLabel` |
| BO4 | 每個 bot 的數字旁標「模擬族群」（F3 第二部分，SPEC §3 顯示規則） | `TestEveryNumberHasSourceAndLabel` |
| BO5 | 公開頁不放真人資料：SPEC §11 的 L3 斷言逐條各有測試（開關預設關閉、補位 bot、開放前的演練、清單以外的版本、400 天前用過的編號、C 之後的資料、C 不晚於開放時刻、判斷出錯、設定錯誤、允許清單的格式、兩道縱深防禦、顯示查詢的範圍、只有真人押過的組合）（F4） | `TestPublicDefaultClosed`、`TestPublicNoHumanOrFillRows`、`TestPublicHumanWithDrillBotWhenClosed`、`TestPublicPreOpenDrillExcluded`、`TestPublicDrillWithUnlistedBuildExcluded`、`TestPublicDrillIDReused400DaysEarlier`、`TestPublicNothingAfterC`、`TestPublicCNotAfterOpen`、`TestPublicCTakesVersionQueryBoundary`、`TestPublicJudgmentErrors`、`TestConfigRejectsBadValues`、`TestPublicRecheckAfterPublished`、`TestPublicSecondJudgmentWithinRefresh`、`TestPublicDisplayQueriesWithinOpenAndC`、`TestPublicDescribeCombosOnlyFromDrillRows` |
| BO6 | 界線倒退：照 SPEC §4「取用端遇到倒退」標記並隱藏那款、重啟後仍在、人工清除；重疊的請求不互相比較 | `TestBoundaryRegressionExample`、`TestBoundaryRegressionHidesGame` |
| BO7 | 介面版本不符、判斷出錯、設定錯誤時那款不顯示任何數字，並寫出原因（SPEC §4 顯示狀態） | `TestGameStatusVersionMismatch`、`TestPublicJudgmentErrors` |
| BO8 | 訪客的輸入只能挑白名單裡的時間範圍；回應一律從快取給，訪客怎麼換參數都不會多打遊戲的查詢 | `TestVisitorCannotTriggerQueries` |
| BO9 | 唯讀與限流：只收 GET、HEAD；每個來源每分鐘有上限，超過回 429；回應帶安全標頭（不允許腳本與外部資源） | `TestServerReadOnlyAndHeaders`、`TestServerBeforeFirstRefresh`、`TestServerRateLimitPerVisitorBehindEdge`、`TestServerRateLimitIgnoresForgedHeaders` |
| BO10 | 頁面樣式只用平台設計符記（`art/styles/platform/tokens.json`），樣式表裡的值與符記檔一致 | `TestStyleUsesPlatformTokens` |
| BO11 | 手機直拿（390×844）、手機橫放（844×390）、桌面（1280×800）截圖，交 PR 前 ux-reviewer 審過一輪 | PR 附截圖與審查結論 |
| BO12 | 版面 B「三款並排」（擁有者 2026-12-10 拍板）：各款並排對照，每款一欄，列是狀態、RTP 判定、演練次數，以及這段時間各次演練加總的押注、派彩、莊家淨收、局數（相加）與同時在線峰值（取最高），加總數字一樣可點開來源；手機直拿改成一款一行，加總放到每款帳目開頭 | `TestLayoutComparesGamesSideBySide` |
| BO13 | 頁首大標：有超出時點名是哪幾款並連到第一列超出的；有暫停時寫誰暫停、其餘沒有超出；都在帶內時寫沒有超出；頁面上每個「#」連結都有對應的位置 | `TestLayoutAlertHeadline` |
| BO14 | 每列 RTP 有一條長條（實際值、理論值、容許帶），讀屏念得出數字；CSP 只准外部樣式表，頁面不寫內嵌樣式 | `TestLayoutNoInlineStyleAndBars` |
| BO15 | 頁首插圖與空狀態插圖用平台素材（讀屏略過）：圖由公開頁自己送（同源），內容與 `platform/web/ui-kit/assets/` 那份一致；樣式表引用的每張圖都送得出來 | `TestLayoutIllustrationSlots`、`TestIllustrationsServedFromUIKit`、`TestStyleIllustrations` |
| BO16 | 示範模式（協調線 2026-12-10：營運後台上正式站，接真數字前先用示範資料）：資料來自契約替身時，頁首在大標之前標「示範資料：以下數字由契約替身產生，不是實際營運數字」，分頁標題加「（示範資料）」，開頭那句不再說「只放演練 bot 玩出來的數字」；頁首大標以「示範：」開頭，每款帳目標題旁與頁尾聲明各標一次，不寫「每 30 秒更新」；資料來自真的統計端點時頁面不變。判斷跟著資料來源走，不靠進入點另外打開 | `TestDemoDataLabeled`、`TestLiveDataHasNoDemoLabel` |
| BO17 | 「樣本不足」那一列的說明和頁尾的定義用同一個門檻數字 | `TestInsufficientNoteMatchesDefinition` |
| BO18 | 部署進入點 `cmd/server`（協調線 2026-12-10）：監聽位址讀 `MR_ADDR`；根路徑 `/readyz`、`/healthz` 回 200；edge 剝掉 `/backoffice` 前綴後的請求與沒剝的請求都拿得到頁面與樣式表，頁面裡的連結帶 `/backoffice/`；示範資料三款都在、至少兩款公開中、有一列超出 | `TestEdgeHealthAtRoot`、`TestEdgeServesPageWithAndWithoutPrefix`、`TestListenAddr`、`TestSetupPublishesDemoNumbers`、`TestSetupIndependentCalls` |
| BO19 | 限流按訪客分開算（資安審查 2026-12-10）：只有連線來自受信任的代理（`MR_TRUSTED_PROXIES`、設定檔 `trusted_proxies`，單一的本機或私有位址）時才採用它覆寫的 `X-Real-IP`；edge 後面的不同訪客各自一桶；直連的來源偽造 `X-Real-IP`、`X-Forwarded-For` 換不了桶；`X-Real-IP` 缺少、重複或不是位址時退回連線位址；設定檔不認得的欄位拒收；IPv6 以 /64 算一個來源；兩個進入點真的把受信任的代理與限流設定接到公開頁 | `TestServerRateLimitPerVisitorBehindEdge`、`TestServerRateLimitIgnoresForgedHeaders`、`TestServerRateLimitBadRealIPFallsBackToPeer`、`TestParseTrustedProxies`、`TestConfigTrustedProxies`、`TestTrustedProxies`、`TestServerRateLimitIPv6Per64`、`TestAppWiresTrustedProxiesAndRate`、`TestAppLimitsPerVisitorBehindEdge` |
| A | 07 A 節：A1、A2、A6、A7 | CI；流程審查 |
