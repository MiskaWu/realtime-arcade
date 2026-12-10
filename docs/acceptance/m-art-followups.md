# M 第一批素材後續修正：驗收條件

來源：#129（第一批 AI 素材與打擊回饋）快審留下、不擋合併的三條建議，協調線 2026-12-10 派工。規格是 [art-direction.md](../../games/memory-rush/docs/art-direction.md) §8 與 §12。

| # | 條件 | 檢查方式 |
|---|---|---|
| AF1 | `art/memory-rush/README.md` 的審查處理表寫成「全畫面閃光與命中閃白（同一目標）各自至少相隔 350 ms」，和 §8 一致 | 讀文件 |
| AF2 | 根目錄 `README.md`、`docs/frontend.md`、`games/memory-rush/docs/spec/netcode.md`、`games/memory-rush/docs/roadmap.md` 不再說搶記憶體的畫面是程式繪製的占位；寫明第一批換了什麼、還剩哪些（HUD、押注鈕、結算等）、哪些照 §12 本來就由程式繪製 | `grep -n 占位` 這幾份只剩描述做法或歷史的句子 |
| AF3 | 同一目標兩次命中閃白、兩次大獎全畫面閃光，各自用畫面時間（本地毫秒）算間隔，至少相隔 350 ms、任何 1 秒內最多 3 次；網路卡住後補畫的命中和下一發準時的命中，在畫面上相隔不到 350 ms 時不閃第二次；兩種閃光用同一個判斷式 | Vitest（`src/view/feel.test.ts`，含性質測試；實作前失敗）；L4 照常通過 |
| AF4 | 這一類錯誤記成教訓 | [L-903](../lessons/L-903.md) |
