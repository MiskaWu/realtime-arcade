# M 搶記憶體收尾：介面遺漏與兩項資安小修：驗收條件

來源：協調線分派（2026-12-24，擁有者決定收尾、把遺漏的做完）。介面項來自 #69（PR #68 審查與 Fable 補審留下的「介面」四項與 Cmd 放開空白鍵）、版面稿 [layout-and-states.md](../../games/memory-rush/docs/design/layout-and-states.md) §2、§5.2、§5.5 與 [art-direction.md](../../games/memory-rush/docs/art-direction.md) §2；純積分聲明是 `scripts/conformance-pending.tsv` 的 points-only-notice（憲法第 12 條、[D-2026-12-08-G0-02](../decisions/2026-12-08-G0-02.md)），元件規格在 [platform/web/ui-kit/design/screens-and-states.md](../../platform/web/ui-kit/design/screens-and-states.md) §4；資安項是 #114 的 P-04、P-08。

| # | 條件 | 檢查方式 |
|---|---|---|
| MC1 | HUD 與結算、驗牌面板的底板不透明（art-direction §2）：底色的不透明度是 1 | `e2e/verify-seed.spec.ts`（讀計算後的底色；教訓 [L-920](../lessons/L-920.md)） |
| MC2 | 局時倒數有不透明底板（版面稿 §2「倒數（有底板）」）；Boss 的漲價紅脈動不調淡，脈動期間字的不透明度恆為 1、字對底板不低於 4.5:1 | `e2e/verify-seed.spec.ts`（Boss 階段取樣一秒） |
| MC3 | 每個畫面都有純積分聲明，短句「純積分，無儲值、無兌換」：大廳一行、遊戲中左上角膠囊（點開展開完整句，收合時讀屏也讀短句）、結算與驗牌一段完整句，放在固定在底部的動作列左邊，不用捲動就整句看得到、不和按鈕或底下的 HUD 交疊 | `e2e/notice.spec.ts`；`e2e/verify-seed.spec.ts`（結算與驗牌的聲明整句在視窗內）；`e2e/lobby-link.spec.ts`（結算畫面四種尺寸不重疊） |
| MC4 | `scripts/conformance-pending.tsv` 沒有 memory-rush 的 points-only-notice；conformance 照常通過 | `scripts/check-game-conformance.sh`（L0） |
| MC5 | 開局倒數（COUNTDOWN）在中央顯示「開局倒數」與大字 3、2、1，局時倒數這時收起；開局後中央的倒數收起。倒數從收到開局倒數的訊息起算（協定不帶截止時刻），倒數中途重連的人看到的數字會晚一點。矮的橫向手機上，開局倒數的大字與承諾不被行情列、庫存等元件蓋住。倒數長度取規則值（前端 `COUNTDOWN_TICKS` 和 rules.go 逐項比對） | `e2e/verify-seed.spec.ts`；`e2e/mobile.spec.ts`（iPhone、Pixel 橫向，量畫在最上層的元素）；`src/shared/rules.test.ts`；`src/shared/format.test.ts` |
| MC6 | 大廳的說明寫出「按住連射、拖曳瞄準」 | `e2e/notice.spec.ts`（同一個大廳畫面） |
| MC7 | 驗牌的「回結算」是主要外觀、在動作列最右；打開驗牌時焦點在驗牌的標題，回結算後焦點回到「我要驗牌」，不掉到頁面本身 | `e2e/verify-seed.spec.ts` |
| MC8 | 按著空白鍵連射時按下或放開 Cmd（Meta）：鍵盤的開火一律當成放開，之後收不到空白鍵的放開也會停火；要再開火就重新按空白鍵 | `e2e/hold-fire.spec.ts`（教訓 [L-921](../lessons/L-921.md)） |
| MC9 | `MR_ALLOWED_ORIGINS` 只收寫死的主機，含萬用字元（`*`、`?`、`[`、`]`、`\`）就拒絕啟動；收下的清單印在「伺服器啟動」的日誌（#114 P-08，教訓 [L-919](../lessons/L-919.md)） | `internal/config/config_test.go` 的 `TestAllowedOrigins` |
| MC10 | 超過訊息速率時規格與實作一致（#114 P-04）：伺服器先送 `Error{RATE_LIMITED}` 再以 4006 關線，用戶端退避後重連（protocol.md §5、§6）。搶記憶體本來就一致，不改程式 | `internal/app/scenarios_integration_test.go` 的 `TestProtocolViolationsCloseOnlyTheOffender`（L3，比對錯誤碼與關線碼） |
| MC11 | 部署後冒煙只在大廳裡找純積分聲明：大廳裡剛好一份且看得到才通過；大廳裡沒有就是未通過；有兩份以上或其他錯誤照實讓這一局失敗，不吞成「沒有」 | `make -C deploy smoke-local`（L6；`deploy/smoke/games/memory-rush.mjs`，教訓 [L-922](../lessons/L-922.md)） |
