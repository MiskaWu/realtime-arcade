# Z README 照 12-16 的主線更新：驗收條件

來源：擁有者 2026-12-16「我們已經有做一個作品也專案 完成的部分 也可以記得更新」。作品頁照 README 的說法與數字引用 repo，README 停在 12-11 正式站上線時的現況；之後合了約 70 張 PR（GM 正式登入與雙人核准、營運後台接百家樂真實統計、老虎機第三款、svclink、來源限流、一輪審查）。

範圍：README 的試玩表、門檻進度表、C1–C7 的格子、數字表、可查的統計、已知限制；`scripts/gate-stats.sh` 的抓取上限與它的測試；`docs/results/gate-stats.json` 重跑。只寫 repo 查得到的事實，不加新主張。

| # | 條件 | 檢查方式 |
|---|---|---|
| R1 | README 新增或改寫的每一條事實主張，都在 repo 的程式、規格、裁決紀錄或已合併的 PR 找得到根據；查不到的不寫 | 獨立審查逐條對照 |
| R2 | 只在預備環境的東西寫明「預備環境」，不寫成正式站已有；正式站仍是 v1.0.1、兩個後台是示範 | 對照 `title.yaml` 的 `stages`、`platform/backoffice/sites/next.yaml`、`deploy/bundle/vars.tsv` |
| R3 | 門檻進度表每一格和 `scripts/conformance-pending.tsv` 的列一一對應 | 對照待補清單 |
| R4 | C2 對各款數學複核的說法和 `math-review/` 與 `docs/fable-queue.md` 一致 | 對照 |
| R5 | 數字表與可查的統計每個數字都出自同一次 `scripts/gate-stats.sh` 產生的 `docs/results/gate-stats.json`，現查時間是台北時間 | 對照 totals 與 `fetched_at` |
| R6 | `gate-stats.sh` 抓到的筆數到上限仍拒絕寫結果；上限可用 `GATE_STATS_LIMIT` 調、非正整數就拒絕；測試涵蓋到上限、調高、0 與非數字 | `bash scripts/gate-stats.test.sh` |
| R7 | 同日第二次（第五款合併後）：README 寫「霓虹蜂巢」在預備環境，只在它的款式檔沒寫 `stages`（只開預備環境）、前端已合併（#312）、合併後預備環境部署成功時才寫；第五款的數學複核在 `math-review/` 有結論為通過的紀錄 | 對照 `games/slots/titles/neon-hive/title.yaml`、`games/slots/docs/math-review/neon-hive-2026-12-16.md`、主線的部署紀錄 |
| R8 | 同日第三次（第四款前端合併後）：README 寫「霓虹冰川」在預備環境，只在它的款式檔沒寫 `stages`、前端已合併（#322）、合併後預備環境部署成功時才寫；連消的說法照 game-rules §12.6 與款式檔的 `ladder`（倍數軌 ×1、×2、×3、×5、×8，到 ×8 為止）；第四款的數學複核在 `math-review/` 有結論為通過的紀錄 | 對照 `games/slots/titles/neon-glacier/title.yaml`、`games/slots/docs/math-review/neon-glacier-2026-12-16.md`、主線的部署紀錄 |
| R9 | 同日第四次（兩個後台接上後）：營運後台寫「預備環境接上三款真實統計」只在 `platform/backoffice/sites/next.yaml` 三款都 `enabled: true`、#326 合併後預備環境部署成功時才寫；GM 寫「調整記進百家樂與老虎機」照 `platform/gm/internal/app/games.yaml` 與 #302 合併後的部署；搶記憶體只接查詢、沒有跨局積分照擁有者 12-16 拍板「維持只查詢」與 games.yaml 的 note；查詢監聽未開照 `docs/acceptance/g-mr-gm-lookup.md` ML16 | 對照兩份設定檔、驗收 ML16、主線的部署紀錄 |
| R10 | v1.1.0 上線後（2026-12-17）：README 寫五款老虎機在正式站、GM 正式站是示範身分，只在 v1.1.0 的發布流程（run 49829287231）deploy-prod 與 l6-prod 都成功、三款資料檔 `stages: [next, prod]` 時才寫；營運後台寫正式站放示範資料、不接統計連線，依據 D-2026-12-15-D-01；不再出現「下一次發布」「只開在預備環境」 | `grep` 這兩句為 0；`bash scripts/check-readme-front.sh` |
| A | 07 A 節：A1、A2 | CI |
