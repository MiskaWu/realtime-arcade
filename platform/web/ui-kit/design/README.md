# 平台介面設計稿

狀態：**稿**（UX 線，2026-12-08）。這個目錄只放設計文件，不放程式；ui-kit 元件程式與 uicheck 之後另開交付項。

可點的稿（手機與桌機都能開）：<https://claude.ai/artifact/5LbJFakwuQTVCBd5yebM6v>，「平台」那一頁是大廳八種狀態、915×412 與 1920×1080 兩個尺寸，以及共用元件表，「搶記憶體」那一頁見 [games/memory-rush/docs/design](../../../../games/memory-rush/docs/design/README.md)。稿與文件不一致時以文件為準。

## 檔案

| 檔案 | 內容 |
|---|---|
| [screens-and-states.md](screens-and-states.md) | 共通規則、連線四級、連線面板、聲明元件、降級提示條、對話框、大廳版面與八種狀態、ui-kit 元件清單與測試標記 |
| [tokens-proposal.md](tokens-proposal.md) | 平台設計符記提案：照抄已核准定稿，加上狀態色、遮罩、焦點、間距、層級、視窗組等新增項與對比實測 |

相關裁決：[D-2026-12-08-ux-001](../../../../docs/decisions/2026-12-08-ux-001.md)（HUD 四角分區、HUD 改走 DOM）。

## 待辦

- 營運後台與 GM 後台的版面稿。
- 還沒畫成稿、只寫在規格裡的：大廳的「維護中」卡、連線面板在不穩／重連中／離線時的樣子。
- 老虎機、百家樂的版面稿（各遊戲自己的 `docs/design/`）。
- ui-kit 元件程式與 uicheck（照本目錄的元件清單與測試標記實作）。
- 符記提案核准後寫回 `art/styles/platform/tokens.json`（等風格線的 PR 合併後由 UX 線做）。
- 字型授權查證登記到 `docs/references.md`（請協調線處理）。
