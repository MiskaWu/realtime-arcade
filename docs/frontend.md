# 前端規範（H5）

把 H5 遊戲前端的最佳實踐落成**可被檢查的規則**。版本見 [references.md](references.md) §2；同步語意見 [spec/netcode.md](../games/memory-rush/docs/spec/netcode.md)；畫面與素材見 [art-direction.md](../games/memory-rush/docs/art-direction.md)。
每條規則後面的【強制】標出由什麼機器檢查；沒有標的是慣例，由審查代理把關。

## 1. 目錄與分層

```text
games/memory-rush/web/src/
  gen/      protobuf-es 產生碼（勿手改）
  net/      WebSocket、proto 編解碼、HTTPS API、Ping 節奏、斷線判定與重連。唯一能 import gen/ 的地方
  state/    權威鏡像、預測子彈、雜湊、驗牌、路徑公式、時鐘估計與渲染延遲 D。純 TS，零 DOM、零 PixiJS、零時間來源
  view/     PixiJS 場景、實體顯示、特效、物件池
  ui/       HUD 與 DOM 覆蓋層（結算、驗牌、設定）
  app/      組裝：建立 net/state/view、主迴圈、錯誤回報、test hook
  shared/   型別、常數（由 game-rules 匯出，不重定義）
```

```mermaid
flowchart LR
    gen --> net
    net -->|領域事件（純物件）| state
    state -->|ReadonlyState| view
    state -->|ReadonlyState| ui
    view -->|Intent| app
    ui -->|Intent| app
    app --> net & state & view & ui
    shared -.-> net & state & view & ui
```

**依賴規則**【強制：dependency-cruiser，`games/memory-rush/web/.dependency-cruiser.cjs`，L0】

| 規則 | 說明 |
|---|---|
| `view-no-net`、`ui-no-net` | `view`／`ui` 不得 import `net` |
| `gen-only-in-net` | 只有 `net` 可 import `gen` 與 `@bufbuild/protobuf`；proto 型別在 `net` 內轉成領域型別 |
| `state-pure` | `state` 不得 import `pixi.js`、`view`、`ui`、`net`，也不得使用 `window`／`document`（ESLint `no-restricted-globals`） |
| `no-circular` | 禁止循環依賴 |
| `app-is-root` | 除 `app` 外，沒有任何層可以 import `app` |
| `no-escape-package` | 不得以相對路徑跨出本套件（例外：本遊戲的 `../shared/`、規則常數對照測試讀的 Go 原始碼）；遊戲之間互不依賴（憲法第 13 條） |

**多款遊戲時的分層**：每款遊戲是一個 pnpm 套件 `games/<id>/web/`（各自的 view、ui、app、遊戲 state、proto 與領域型別的轉換），workspace 根在 repo 根。
共用的 net（傳輸、重連、時鐘同步）、state 骨架（雜湊、預測回滾）、app 殼（主迴圈、錯誤回報、DPR）第二款遊戲時抽到 `platform/web/`，
抽取規則見 [ADR-0001](adr/0001-monorepo-platform.md)。在那之前，上面的目錄與規則只屬於搶記憶體。

## 2. TypeScript

`games/memory-rush/web/tsconfig.json` 開啟 `strict` 加上以下【強制：`tsc` 7，L0】：
`noUncheckedIndexedAccess`、`exactOptionalPropertyTypes`、`noImplicitOverride`、`noPropertyAccessFromIndexSignature`、`noFallthroughCasesInSwitch`、`verbatimModuleSyntax`、`isolatedModules`、`useUnknownInCatchVariables`。

注意 TypeScript 7 不含編譯器 API，ESLint 的型別資訊由 6.x 提供（[references.md](references.md) §2）；兩者都要在 CI 跑。

**ESLint**（`games/memory-rush/web/eslint.config.js`）【強制：L0，`--max-warnings 0`】

- `typescript-eslint` 的 `strictTypeChecked` + `stylisticTypeChecked`。
- 額外：`switch-exhaustiveness-check`（處理所有 `oneof` 與列舉）、`no-floating-promises`、`no-misused-promises`、`consistent-type-imports`、`no-non-null-assertion`、`no-explicit-any`。
- 禁止 `enum`（用 `as const` 物件）、禁止 `console`（用 `app/log.ts`）、`state/` 禁用 `Date`／`performance`／`Math.random`（`no-restricted-syntax`／`no-restricted-properties`）。
- 不得用 `// eslint-disable` 而不附理由（`eslint-comments/require-description`）；豁免政策見 [static-analysis.md](static-analysis.md) §6。

## 3. 型別安全的協定

- protobuf-es v2 產生 `games/memory-rush/web/src/gen/`；`net/codec.ts` 是唯一的 `fromBinary`／`toBinary` 呼叫點。
- `oneof` 以 `switch (msg.body.case)` 處理，`default` 分支用 `assertNever` 之外再**計數並忽略**（協定規則：未知成員不可當機，[protocol.md](../games/memory-rush/docs/spec/protocol.md) §2）。
- `uint64`／`int64` 欄位為 `bigint`；轉 `number` 前檢查 `≤ Number.MAX_SAFE_INTEGER`（規則保證行情中間值 < 2^53）。
- proto → 領域型別的轉換函式有單元測試，並以 fast-check 做「編碼 → 解碼 → 轉換」往返性質測試。
- 網址一律對服務根解析（[protocol.md](../games/memory-rush/docs/spec/protocol.md) §4「網址的基準」）：`app/main.ts` 把 `document.baseURI` 傳進 `GameDeps.serviceRoot`，`net/api.ts` 的 API 路徑寫成不以 `/` 開頭的相對參照，伺服器給的 `ws_url` 也對它解析；Vite 的 `base` 是 `'./'`。遊戲掛在 `/memory-rush/` 底下時，資產、API、WebSocket 才都留在前綴裡（L4 `prefix.spec.ts`）。

## 4. 單向資料流

```text
WebSocket bytes → net.decode → DomainEvent[] → state.apply(tick, events) → ReadonlyState
                                                                         → view.render(state, renderTick, alpha)
使用者輸入 → ui/view 產生 Intent{type:'fire', angle, bet} → app → state.predict() + net.send()
```

- `state` 只透過 `apply` 與 `predict`／`rollback` 改變；對外只暴露 `Readonly` 深唯讀型別。
- `view` 每幀讀 state、寫 PixiJS 物件，**不回寫 state**。
- 驗牌、雜湊與 test hook 都讀同一個 state，不另存一份。

## 5. 主迴圈：固定步長 + 插值

- 邏輯（套用事件、時鐘校正）不依賴畫面更新率；顯示以 `renderTick`（小數）直接代入路徑公式（[netcode.md](../games/memory-rush/docs/spec/netcode.md) §5），不必做插值緩衝。
- 本地純表現的東西（粒子、震動、數字滾動）用固定步長 `1/60 s` 累加器更新，渲染時以 `alpha` 內插，避免 120 Hz／60 Hz 螢幕手感不同。
- 單幀時間上限 100 ms（`Ticker.minFPS = 10`）；分頁從背景回來時 `renderTick` 直接跳到現在，不補播特效。
- 唯一的時間來源是 `app/clock.ts` 包裝的 `performance.now()`，測試時可注入假時鐘。

## 6. 物件池

- 子彈、目標顯示物件、命中特效、浮動數字、粒子全部走 `view/pool.ts` 的型別化物件池；預先配置（子彈 64、目標 160、特效 64、數字 48），不足時成長並計數 `pool_grow_total`。
- 物件歸還時重設 `visible=false`、`alpha`、`scale`、`tint`，**不 `destroy`**。
- 熱路徑（每幀）禁止建立陣列、閉包、物件字面量；以 Vitest 基準 + Chrome DevTools「Allocation sampling」確認（L5 記錄）。

## 7. PixiJS v8 效能規則

事實依據見 [references.md](references.md) §2「PixiJS v8 效能事實」。

| 規則 | 做法 |
|---|---|
| 合批 | 所有目標、子彈、砲台在同一張圖集；同一容器內不交錯 blend mode；加法混色特效集中在獨立的特效層 |
| 圖集 | `@assetpack/core` 打包；提供 `@1x`、`@0.5x`（低階手機）；單張 ≤ 2048² |
| Graphics | 只用於 art-direction §12 指定程式繪製的項目（子彈、圓環、灰煙、「?」角標，畫一次後轉成貼圖）與行情走線；目標、砲台、碎屑、火花、金幣一律用圖集的精靈 |
| 文字 | 分數、倒數、行情、浮動派彩一律 `BitmapText`；`Text` 只用在不常變的標題 |
| 濾鏡 | 不在每個實體上掛濾鏡；全畫面最多一個（Boss 登場時的色差），且可在設定中關閉 |
| 遮罩 | 只用矩形 scissor |
| 互動 | 場景容器 `interactiveChildren = false`；射擊輸入由舞台單一 pointer 監聽處理 |
| Ticker | 只有一個 `app.ticker` 回呼驅動全部；用 `deltaMS` 不用 `deltaTime` |
| 粒子 | 擊殺碎片與金幣用 `ParticleContainer`（官方標示實驗性，包一層介面以便替換）。`view/effects.ts` 包好介面、內部目前用一般 `Sprite` 池；換成 `ParticleContainer` 只動這個檔 |
| 圖層 | 背景（靜態，`cacheAsTexture`）→ 目標 → 子彈 → 特效（add）→ HUD |

## 8. 資源載入

- 首屏只載入 UI 圖集與字型子集（< 300 KB gzip，TBD 實測）；遊戲圖集在配對等待時預載（`Assets.backgroundLoad`）。
- 字型以 `font-display: swap`；`BitmapText` 字型在建置時預先產生（數字、符號、常用中文子集）。
- Vite `build.target` 設為 `es2022`；JS 分塊：`pixi`、`gen`、`app`；以 `rollup-plugin-visualizer`（未查證版本）產生報表。
- 預算【強制：L0 `scripts/check-bundle-size.mjs`，由 `make web-build-check` 呼叫】：首次載入 JS（index.html 直接載入與 modulepreload 的分塊）gzip -9 合計 240,000 B，超過 10% 失敗。2026-12-05 第一次量測 232,313 B：pixi 165 KB、app 45 KB、protobuf 22 KB。同一支腳本也擋 `index.html` 裡以 `/` 開頭的資產路徑（每款遊戲掛在 `/<遊戲 id>/` 底下，[protocol.md](../games/memory-rush/docs/spec/protocol.md) §4「網址的基準」；測試 `scripts/check-bundle-size.test.sh`）。

## 9. 錯誤回報

- `window.onerror`、`unhandledrejection`、PixiJS context lost 一律進 `app/report.ts`：記錄 `{build, tick, seat, message, stack}`，去重後每分鐘最多 5 筆，只記在本地並計數（測試鉤子 `errorCount()`，L4 斷言為 0），不送出。2026-12-05 決定 v1 不開 `POST /v1/client-errors`：沒有落庫與告警時，伺服器端收下的錯誤沒人看，卻多一個不需登入、內容由用戶端決定的公開入口；要加時列進 protocol.md 並沿用訪客登入的每 IP 限流（[roadmap.md](../games/memory-rush/docs/roadmap.md)「之後」）。
- 不送 token、名稱、種子以外的對局資訊；不含個資。
- 開發模式在畫面右上顯示錯誤計數與去同步計數。

## 10. DPR 與行動版

- `resolution = min(devicePixelRatio, 2)`；低階裝置（首 3 秒平均 FPS < 45）自動降到 1 並切 `@0.5x` 圖集。
- 邏輯場地 1600×900 以 letterbox 等比縮放；直式手機顯示「請轉橫向」並暫停輸入，不改版面。
- 觸控與滑鼠：按下就開火、按住連射、拖曳瞄準、放開就停（[art-direction.md](../games/memory-rush/docs/art-direction.md) §8）；`touch-action: none`；按鈕最小 44×44 CSS px。
- `visibilitychange` 隱藏時停止渲染但保持 WebSocket；回來時依 §5 跳到現在。
- 支援 `prefers-reduced-motion`：關閉畫面震動與閃爍（見 [art-direction.md](../games/memory-rush/docs/art-direction.md) §8）。

## 11. 測試 hook

依 [netcode.md](../games/memory-rush/docs/spec/netcode.md) §12 實作 `window.__MR_TEST__`，只在 `VITE_TEST_HOOK=1` 建置時存在：

- 實作放在 `app/test-hook.ts`，以 `if (import.meta.env.VITE_TEST_HOOK === '1')` 動態 import，正式建置會被 tree-shake。`VITE_TEST_HOOK` 的型別宣告在 `src/vite-env.d.ts`。
- 測試建置另有 `?gallery=1`：靜態排出全部素材（圖集的目標、砲台與特效影格，加上程式繪製的項目；固定位置、無亂數），供 L4 截圖比對。
- 【強制：L0】`dist/` 中搜尋 `__MR_TEST__` 必須為 0 筆。
- 讀取型成員回傳深拷貝的純 JSON，Playwright 不會意外改到狀態。

## 12. 測試分工

| 對象 | 工具 | 層 |
|---|---|---|
| `state/`（路徑公式、雜湊、PRF、驗牌、預測/回滾） | Vitest + fast-check；與 Go 共用 `games/memory-rush/shared/testdata/*.json` 向量 | L1 |
| `net/`（編解碼、時鐘同步、重連退避） | Vitest + 假 WebSocket + 假時鐘 | L1 |
| 端到端（四瀏覽器同房、去同步 = 0、驗牌通過） | Playwright | L4 |
| 效能（FPS、長任務、記憶體） | Playwright + CDP `Performance.getMetrics` | L5 |

`view/` 只有純函式寫單元測試：`feel.ts` 的時間曲線、`frames.ts` 的圖集格子名稱、`keepout.ts` 的讓位；其餘 `scene.ts` 接 PixiJS 的接線不寫，以 L4 截圖比對（`?gallery=1` 的素材畫面，容許差 1%）與 FPS 指標把關。
