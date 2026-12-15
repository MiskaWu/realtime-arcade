# H 百家樂的玩家端驗算：驗收條件

來源：待補清單的 `verify-panel`（憲法第 2 條：可驗算）。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §5.4「玩家怎麼驗算一局」與 §5.1、§5.2、§3、§4；畫面需求是 [design-brief.md](../../games/baccarat/docs/design-brief.md) 的第 7 項「本局承諾的雜湊與『驗算這局』入口」與「驗算結果」一列。

| # | 條件 | 檢查方式 |
|---|---|---|
| V1 | 瀏覽器照規格另寫一份承諾、`prf`、發牌、補牌與派彩，和 Go 的 sim 逐位元相同 | `games/baccarat/web/src/state/verify.test.ts`「共用向量」64 組（`games/baccarat/shared/testdata/deal_vectors.json`） |
| V2 | 驗算一局逐項檢查 §5.4 的四項（承諾、牌、補牌與勝方、自己每一注的回報），哪一項不對就指出哪裡；作廢的局驗承諾與本來會發的牌；發牌後才進桌時照樣驗、並說明承諾不是押注前拿到的 | 同檔「驗算一局（game-rules §5.4）」 |
| V3 | 解碼帶出驗算要用的欄位：快照與開局的承諾、結果與結算與作廢的種子、發牌的點數、每一注結算的注單編號 | `games/baccarat/web/src/net/codec.test.ts`「驗算要用的欄位」 |
| V4 | 每一則伺服器訊息都經過同一個入口更新驗算紀錄：從開局前就在桌上的一局四項都過；最近 60 局都留著、最舊的先丟；只有開放下注中拿到的承諾算「押注前」；重連時承諾照第一次收到的、快照帶來的注與牌補上；離線時結算的上一局，下一局的快照附的結果補進那一局、四項都過；別局的訊息不寫進這局，同一注重送不重複記 | `games/baccarat/web/src/state/rounds.test.ts` |
| V5 | 「驗算這局」的入口與面板，照設計稿 [verify-drafts.html](../../games/baccarat/docs/design/verify-drafts.html) 的「A＋B 建議的混搭」（擁有者 2026-12-15 拍板三題都照建議）：右上的「紀錄」打開最近 60 局的清單，點一局打開；路單整條是一個按鈕，打開剛開完牌的那一局（珠在手機上只有 26 px，不到觸控目標 44 px，不能一顆一顆按）；按「驗算這一局」才在瀏覽器重算；先給一句整局的結論，四項（承諾、牌、勝負、派彩）各一行、算式收起；不符的排前面並列出差在哪，牌不符時上下兩排框出那張牌 | L4 `games/baccarat/web/e2e/verify.spec.ts`：照常玩完一局從「紀錄」打開看到「相符」；在瀏覽器和伺服器之間把發牌訊息換掉一張，從路單打開看到「不符」、兩排各框出一張、承諾仍相符。Vitest `games/baccarat/web/src/state/panel.test.ts`、`verify.test.ts`「面板要的欄位」 |
| V6 | 驗不完整的局要說清楚驗到哪裡：發牌後才進桌標「進桌後相符」並說押注前有沒有換過驗不到；有押注但自己的結算還沒收到標「結算未到」、派彩先不比對；結算裡多出自己沒押的注算不符；驗完之後這局又收到新的訊息，舊結果不算數、要再驗一次；還沒開牌的局不能驗並說明原因；頁面不是 https 開的（瀏覽器沒有 Web Crypto）說明要換 https；作廢的局只驗承諾，並列出本來會發的牌 | Vitest `panel.test.ts`、`verify.test.ts`、`rounds.test.ts`（只從自己的結算得知作廢也記成作廢） |
| V7 | 面板放在不縮放的那一層（和回大廳的膠囊一樣）：字至少 13 px、按鈕至少 44 px 高；開著時牌桌鎖住、Esc 或點面板外關閉，焦點回到打開它的按鈕；局號、種子這些從伺服器來的字一律當純文字放進畫面 | L4 `verify.spec.ts`（Esc 與焦點）；截圖 `games/baccarat/web/e2e/shots.spec.ts`（四種視窗尺寸加平板直拿，`pnpm exec playwright test -c playwright.shots.config.ts`） |
