# C 老虎機的演出：驗收條件

來源：[game-rules](../../games/slots/docs/spec/game-rules.md) §12.2（醞釀）、§12.3（分級、略過、減少動態、閃光）、§16；
擁有者 2026-12-17 看過演出樣稿後拍板「演出不錯 補上去」（老虎機 C 滿版、照倍數分級；角色切入先做霓虹晶洞；贏分不超過押注不慶祝；保留快停）。
寫於 2026-12-17 17:25（台北），在測試與實作之前。

範圍：五款共用的分級演出、慶祝的略過、醞釀、第三款的晶洞守衛切入、減少動態與閃光。
不在範圍：音效（另一張 PR）、其餘四款的主題角色（擁有者看過晶洞守衛再畫）、RTP、機率、結算與協定（都不動）。

| # | 條件 | 檢查方式 |
|---|---|---|
| F1 | 贏分 ≤ 總押注不慶祝：等於總押注也寫「回收 N」、不亮中獎框、不跑分、沒有看板；結果文案、補看的局與連消的標籤用同一個判斷 | L1（`web/src/shared/tiers.test.ts`、`web/src/ui/copy.test.ts`、`web/src/ui/cascadeCopy.test.ts`、`web/src/ui/fxPlan.test.ts`）；L4（`web/e2e/fx.spec.ts`） |
| F2 | 分級照 §12.3 的表：每款的大獎、巨獎、頂級門檻；中獎級跑分 1.5 秒、沒有看板；大獎 3.6、巨獎 6、頂級 10 秒；跨過門檻的那一刻看板升級 | L1（`shared/tiers.test.ts`、`ui/fxPlan.test.ts`）；L4（`e2e/staging/fx-geode.spec.ts`） |
| F3 | 呈現資料的門檻和規格表相同、遞增，頂級小於每個版本的最大贏分（數學報告） | L1（`shared/tiers.test.ts`） |
| F4 | 略過：大獎以上才有；第一下跳到總贏分與最後那一級，第二下收掉；慶祝中按旋轉直接收掉並開始下一局；跑完停 3 秒自己收掉；略過不改積分 | L1（`ui/fxPlan.test.ts`）；L4（`e2e/fx.spec.ts`、`e2e/staging/fx-geode.spec.ts`） |
| F5 | 醞釀：只用第 1 到第 4 輪的盤面與輪帶判斷，第 5 輪不管停在哪裡判斷與停輪時刻都一樣；補不滿不醞釀；只有晶洞款有；減少動態時不醞釀 | L1（`ui/tease.test.ts`、`ui/reels.test.ts`） |
| F6 | 晶洞守衛只在第三款、巨獎以上出現；其他款與大獎沒有 | L1（`ui/fxPlan.test.ts`、`shared/tiers.test.ts`）；L4（`e2e/staging/fx-geode.spec.ts`） |
| F7 | 減少動態：不震、不噴晶屑、不跑分，只淡入淡出 | L1（`ui/fxPlan.test.ts`）；L4（`e2e/fx.spec.ts`） |
| F8 | 補看的局與接回的局不慶祝 | L1（`ui/copy.test.ts`）；畫面層只在照常演出的局開始慶祝（`ui/view.ts` 的 showResult） |
| F9 | 閃光：同一塊畫面一秒內明暗大幅反轉不超過 3 次，交 PR 前量一次並寫出怎麼量 | 人工（PR 內文的量法與數字） |
| F10 | 晶洞守衛的素材照美術流程：需求檔、source、WebP、`slots.py check`、素材審查 | `art/tools/slots.py check`；`/asset-review` |
| F11 | 三種視窗尺寸的慶祝截圖（大獎、巨獎的守衛切入、頂級、回收） | L4 截圖（PR 附） |
