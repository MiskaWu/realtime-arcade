# H 百家樂的玩家端驗算：驗收條件

來源：待補清單的 `verify-panel`（憲法第 2 條：可驗算）。規格是 [game-rules.md](../../games/baccarat/docs/spec/game-rules.md) §5.4「玩家怎麼驗算一局」與 §5.1、§5.2、§3、§4；畫面需求是 [design-brief.md](../../games/baccarat/docs/design-brief.md) 的第 7 項「本局承諾的雜湊與『驗算這局』入口」與「驗算結果」一列。

| # | 條件 | 檢查方式 |
|---|---|---|
| V1 | 瀏覽器照規格另寫一份承諾、`prf`、發牌、補牌與派彩，和 Go 的 sim 逐位元相同 | `games/baccarat/web/src/state/verify.test.ts`「共用向量」64 組（`games/baccarat/shared/testdata/deal_vectors.json`） |
| V2 | 驗算一局逐項檢查 §5.4 的四項（承諾、牌、補牌與勝方、自己每一注的回報），哪一項不對就指出哪裡；作廢的局驗承諾與本來會發的牌；發牌後才進桌時照樣驗、並說明承諾不是押注前拿到的 | 同檔「驗算一局（game-rules §5.4）」 |
| V3 | 解碼帶出驗算要用的欄位：快照與開局的承諾、結果與結算與作廢的種子、發牌的點數、每一注結算的注單編號 | `games/baccarat/web/src/net/codec.test.ts`「驗算要用的欄位」 |
| V4 | 每一則伺服器訊息都經過同一個入口更新驗算紀錄：從開局前就在桌上的一局四項都過；最近 60 局都留著、最舊的先丟；只有開放下注中拿到的承諾算「押注前」；重連時承諾照第一次收到的、快照帶來的注與牌補上；離線時結算的上一局，下一局的快照附的結果補進那一局、四項都過；別局的訊息不寫進這局，同一注重送不重複記 | `games/baccarat/web/src/state/rounds.test.ts` |
| V5 | 「驗算這局」的入口與面板：每一局都能打開，四項結果一眼看得出吻合或哪一項不吻合 | 未做：設計稿要先給擁有者挑（docs/ui-design.md），之後補畫面測試與截圖 |
