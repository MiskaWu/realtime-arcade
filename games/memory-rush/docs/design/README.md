# 搶記憶體介面設計稿

狀態：**稿**（UX 線，2026-12-08）。稿與文件不一致時以文件為準。

## 怎麼看稿

- **不用登入**：[screens/](screens/) 有代表性截圖，用 Chromium 實際渲染 [drafts/](drafts/) 的原始檔產生。
  - 四種尺寸（844×390、915×412、1280×720、1920×1080）各有遊戲中（`normal-*`）與斷線（`offline-*`）。
  - 844×390 另有網路不穩、重連中、等待玩家、結算、離線期間結束、分區圖（左下座位、右下座位加 47 px 瀏海）、配對中、驗牌不符。
- **可點的稿**：<https://claude.ai/artifact/5LbJFakwuQTVCBd5yebM6v>（要有權限才開得到）。「搶記憶體」那一頁是現況問題對照、分區圖、遊戲中的十一種狀態、右側座位、兩個尺寸，以及配對（七種狀態）與驗牌（五種狀態）。
- **原始檔**：[drafts/](drafts/) 是稿的原始檔（Design canvas 格式）。`MrGame.dc.html`（遊戲中與結算，帶 `vw`、`vh`、`state` 等參數）與 `MrFlow.dc.html`（配對與驗牌）是元件，其他 `Mr*.dc.html` 是各狀態的包裝稿。`Main.dc.html` 是 Artifact 的首頁，`canvas.json` 是整個 Artifact 的排版，平台的稿在 [platform/web/ui-kit/design/drafts](../../../../platform/web/ui-kit/design/drafts/)，兩邊合起來發佈。
  **原始檔不能直接用瀏覽器開**：要 Design canvas 的執行環境才渲染得出來。每個檔都引用執行環境的 `support.js`，`Main.dc.html` 另引用一張現況截圖，這兩樣都不在 repo。對稿請看 [screens/](screens/)。

## 檔案

| 檔案 | 內容 |
|---|---|
| [layout-and-states.md](layout-and-states.md) | HUD 四角分區（解決 1P 名牌被庫存面板蓋住）、名牌與低角度射擊的取捨、行情與庫存合併面板、字級、各畫面的一般／載入／網路不穩／重連中／斷線／錯誤／結果、三級連線的邊界、測試標記、交給 FA 的事 |
| [theme-proposal.md](theme-proposal.md) | 本遊戲的 `game.*` 主題符記提案與對比實測；也是兩支檢查腳本的唯一數字來源 |
| [zones-check.mjs](zones-check.mjs) | 分區參考算法與檢查：`node games/memory-rush/docs/design/zones-check.mjs`。正組 14 組（5 種視窗 × 左右座位 × 有無安全區）全部不重疊、不超出安全區、內容裝得下，而且三個對照組都被抓到，才回 0 |
| [contrast-check.mjs](contrast-check.mjs) | HUD 對比檢查：`node games/memory-rush/docs/design/contrast-check.mjs`。每一對取底板疊在 11 種場地物件（含命中閃白）上的最差值；85% 半透明底板當對照組 |
| [selftest.sh](selftest.sh) | 兩支檢查的自我測試：`bash games/memory-rush/docs/design/selftest.sh`。在複本上跑 11 個情況（含空白與符號連結的路徑、對照組失效、檢查 0 組、判斷不了是否直接執行、底板改回半透明），確認檢查不會假綠 |
| [drafts/](drafts/)、[screens/](screens/) | 稿的原始檔與截圖 |

平台共用的連線面板、聲明元件、對話框見 [platform/web/ui-kit/design](../../../../platform/web/ui-kit/design/README.md)。相關裁決：[D-2026-12-08-ux-001](../../../../docs/decisions/2026-12-08-ux-001.md)。

## 待辦

- 正式素材與數字字體到位後重出一次稿（目前是占位）。
- 還沒畫成稿、只寫在規格裡的：左下面板展開（含估值）、Boss 階段、手機上在遊戲中展開的連線面板、等待逾時後名牌變離線的那一刻。
- 比 844×390 更矮的視窗（Safari 工具列吃掉高度時）要另一套分區，等 FA 線實機量測後再定（見 layout-and-states.md §2）。
- FA 線依裁決改 `art-direction.md` 的 HUD 段落；實作時把 `zones-check.mjs` 與 `contrast-check.mjs` 的算法搬進前端並保留同一組檢查（含對照組）。
- 兩支檢查還沒接進 `make verify-l0`（共用檔，請協調線在合併後接）。
