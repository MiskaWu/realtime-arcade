# 平台介面設計稿

狀態：**稿**（UX 線，2026-12-08）。這個目錄只放設計文件與稿，不放程式；ui-kit 元件程式與 uicheck 之後另開交付項。稿與文件不一致時以文件為準。

## 怎麼看稿

- **不用登入**：[screens/](screens/) 有代表性截圖，用 Chromium 實際渲染 [drafts/](drafts/) 的原始檔產生。大廳一般狀態有四種尺寸（844×390、915×412、1280×720、1920×1080），844×390 另有斷線、錯誤、從遊戲回來，1920×1080 另有斷線；`kit-1280.png` 是共用元件表。
- **可點的稿**：<https://claude.ai/artifact/5LbJFakwuQTVCBd5yebM6v>（要有權限才開得到）。「平台」那一頁是大廳八種狀態、兩個尺寸，以及共用元件表；同一個 Artifact 也放了各遊戲的稿。
- **原始檔**：[drafts/](drafts/) 是稿的原始檔（Design canvas 格式）。`Lobby.dc.html` 是大廳元件（帶 `vw`、`vh`、`state` 參數），`Kit.dc.html` 是共用元件表，其他 `Lobby*.dc.html` 是各狀態的包裝稿。
  **原始檔不能直接用瀏覽器開**：要 Design canvas 的執行環境才渲染得出來。每個檔都引用執行環境的 `support.js`，它不在 repo。對稿請看 [screens/](screens/)。

## 檔案

| 檔案 | 內容 |
|---|---|
| [screens-and-states.md](screens-and-states.md) | 共通規則、連線四級與邊界、連線面板、聲明元件、降級提示條、對話框、大廳版面與八種狀態、ui-kit 元件清單與測試標記 |
| [art-direction.md](art-direction.md) | 平台美術規則書（定稿「夜場街機廊」，大廳是遊戲選單 B）：三款遊戲在大廳並列的規則、主視覺的亮度帶與疊字區、生圖與程式畫的分工、大廳怎麼放圖與動態、素材清單 |
| [tokens-proposal.md](tokens-proposal.md) | 平台設計符記提案：照抄已核准定稿，加上狀態色、遮罩、焦點、間距、層級、視窗組等新增項與對比實測 |
| [lobby-link.md](lobby-link.md) | 回大廳入口（定稿）：三款共用的「‹ 大廳」膠囊、什麼時候先問、大廳「剛剛玩的」亮起、防線 |
| [drafts/](drafts/)、[screens/](screens/) | 稿的原始檔與截圖 |

## 待辦

- 營運後台與 GM 後台的版面稿。
- 還沒畫成稿、只寫在規格裡的：大廳的「維護中」卡、連線面板在不穩／重連中／離線時的樣子。
- 各遊戲的版面稿放在各遊戲自己的 `docs/design/`。
- ui-kit 元件程式與 uicheck（照本目錄的元件清單與測試標記實作）。
- 符記提案核准後寫回 `art/styles/platform/tokens.json`（等風格線的 PR 合併後由 UX 線做）。
- 字型授權查證登記到 `docs/references.md`（請協調線處理）。
- 進入「不穩」的數值門檻（中等網路不得進入）由 FA 線寫進 netcode 新版。
