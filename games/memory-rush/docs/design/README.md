# 搶記憶體介面設計稿

狀態：**稿**（UX 線，2026-12-08）。

可點的稿（手機與桌機都能開）：<https://claude.ai/artifact/5LbJFakwuQTVCBd5yebM6v>，「搶記憶體」那一頁是現況問題對照、分區圖、遊戲中的十一種狀態（載入分三段，含房間沒開成、離線時結束的局）、右側座位、915×412 與 1920×1080 兩個尺寸，以及配對（七種狀態）與驗牌（五種狀態）。稿與文件不一致時以文件為準。

## 檔案

| 檔案 | 內容 |
|---|---|
| [layout-and-states.md](layout-and-states.md) | HUD 四角分區（解決 1P 名牌被庫存面板蓋住）、行情與庫存合併面板、字級、各畫面的一般／載入／網路不穩／重連中／斷線／錯誤／結果、測試標記、交給 FA 的事 |
| [theme-proposal.md](theme-proposal.md) | 本遊戲的 `game.*` 主題符記提案與對比實測 |
| [zones-check.mjs](zones-check.mjs) | 分區參考算法與檢查：`node games/memory-rush/docs/design/zones-check.mjs`，5 種視窗 × 左右座位 × 有無安全區共 14 組，全部不重疊、不超出安全區、面板與名牌裝得下內容才回 0 |

平台共用的連線面板、聲明元件、對話框見 [platform/web/ui-kit/design](../../../../platform/web/ui-kit/design/README.md)。相關裁決：[D-2026-12-08-ux-001](../../../../docs/decisions/2026-12-08-ux-001.md)。

## 待辦

- 正式素材與數字字體到位後重出一次稿（目前是占位）。
- 還沒畫成稿、只寫在規格裡的：左下面板展開（含估值）、Boss 階段、手機上在遊戲中展開的連線面板。
- FA 線依裁決改 `art-direction.md` 的 HUD 段落；實作時把 `zones-check.mjs` 的算法搬進前端並保留同一組檢查。
