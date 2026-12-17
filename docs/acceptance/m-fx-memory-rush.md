# M 搶記憶體演出（第一張 PR：只做畫面）：驗收條件

來源：擁有者 2026-12-17「演出不錯 補上去」，選 B 標準、Boss 擊破另用 C 的滿版；協調線的 brief（決定、共通原則、做法）。
規格在 [art-direction](../../games/memory-rush/docs/art-direction.md) §5、§6、§6.1、§8、§12 與 [netcode §5](../../games/memory-rush/docs/spec/netcode.md)。
只動前端與這款遊戲的規格文件；規則數值、`internal/sim`、`internal/room`、proto、黃金重播、RTP、結算都不變。音效另開一張 PR。

| # | 條件 | 檢查方式 |
|---|---|---|
| F1 | 開砲有火光與後座；子彈用開火者的座位色；別人的子彈、尾跡與火光 60% | 程式審查（`games/memory-rush/web/src/view/scene.ts`）；L4 截圖 |
| F2 | 命中閃白：一般目標同一隻兩次至少隔 350 ms、Boss 至少隔 500 ms 且只疊 35% 白；間隔以畫面時間算 | Vitest（`games/memory-rush/web/src/view/feel.test.ts`「命中閃白」「Boss 的命中閃白」） |
| F3 | 擊破分五級，只看目標倍率；金幣枚數、圓環、倍率字、座位提示、滿版照分級表，表在 `state/celebrate.ts`、規格 §6.1 | Vitest（`games/memory-rush/web/src/state/celebrate.test.ts`、`games/memory-rush/web/src/view/show.test.ts`） |
| F4 | 金幣帶拖尾飛向擊殺者的名牌；名牌在每枚金幣到時加一份，最後一枚到時等於派彩；名牌同時亮起；局末擠進 1800 tick；HUD、名牌、金幣同一條時間線；金幣還在飛就把派彩花掉時，籌碼顯示 0、不顯示負數（自己與別人的座位都是），HUD 籌碼、分數、名牌用同一個值，能不能開火仍看能花的籌碼 | Vitest（`mirror.test.ts`「畫面時刻的籌碼與庫存」含性質測試，`show.test.ts`「金幣路徑」，`feel.test.ts`「名牌亮起與座位提示」） |
| F5 | Boss 警告依規則寫死的進場時刻預排（每次進場前 40 tick 到後 10 tick），不等 Boss 進場的事件；上下邊緣警告條與背景壓暗 30% | Vitest（`feel.test.ts`「Boss 警告」、`mirror.test.ts`「Boss 進場」）；L4（`games/memory-rush/web/e2e/fx.spec.ts`） |
| F6 | 自己打下 Boss：背景壓暗約 2 秒（只暗一次）、中央大字倍率與派彩、金幣噴泉、小震；開頭 1 秒內按開火（點擊或空白鍵）照常開火、不收掉，1 秒後的下一次按開火才在 150 ms 內收掉壓暗與大字（協調線 2026-12-17 裁決，取代 brief 的「隨時可略過」）；金幣與加分照時間線不變 | Vitest（`feel.test.ts`「自己打下 Boss 的滿版」「震動」）；L4（`fx.spec.ts`「略過」） |
| F7 | 別人的擊破淡一點（60%、字 70%）；別人的大獎（≥ 30 倍，含 Boss）只在他的名牌旁提示，不壓暗、不震、不出中央大字 | Vitest（`show.test.ts`「擊破演出計畫」）；L4（`fx.spec.ts`「別人的大獎」） |
| F8 | 翻新貨假貨、到期退還不慶祝（沒有金幣、亮起、倍率字）；結算畫面照舊只有表格 | Vitest（`show.test.ts`「擊破演出計畫」、`mirror.test.ts`「畫面時刻的籌碼與庫存」） |
| F9 | 重連、分頁回來、新的一局不補播：特效、金幣、亮起、壓暗、提示全部收掉 | 程式審查（`scene.ts` 的 `clearShows`；`game.ts` 整個換成快照時（重連、去同步）叫 `onResume`）；L4（`fx.spec.ts`「分頁回來不補播」） |
| F10 | 減少動態：不震、沒有粒子（火花、碎屑、圓環、金幣）、文字不彈跳，只淡入淡出；加分時間線不變 | Vitest（`show.test.ts`「擊破演出計畫」）；L4（`fx.spec.ts`「減少動態」） |
| F11 | 閃光量測：同一區域（場地四等分之一、Boss 本體、一般目標本體）任何 1 秒內亮暗反轉不超過 6 次（3 次閃光），量法寫在 art-direction §8 | L4（`fx.spec.ts`「閃光量測」） |
| F12 | L4 全過（已知 macOS 沒有 gallery 基準圖那一條除外）；附桌面與手機截圖 | `make verify-l4`；PR 附圖 |
