# 風格定稿（ART-S）

平台與搶記憶體兩組風格，擁有者 2026-12-08 於 easel 面板核准。之後的版面、設計符記與素材都以這裡為準；`tokens.json` 是色票與字級的初稿，由 UX 線依版面稿調整。

素材聲明：AI 生成，來源見下表。生成圖用於公開 repo 與作品集的授權條件待查證（`docs/handoff/09` §4），查證前維持這句聲明。

## 清單

| 檔案 | easel 素材 | 版本 | 尺寸 | 產生工具 | 日期 | 提示詞摘要 | 擁有者過目 |
|---|---|---|---|---|---|---|---|
| `platform/hero.png` | `style-platform-hero` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | 深色介面場景，三張遊戲磚（電路板、老虎機、牌桌）呈弧形，細網格與資料圖示，左側留白 | 已核准 |
| `platform/moodboard.png` | `style-platform-moodboard` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | 色票、背景三階、文字三階、字體方向（Aa、123）、霧面玻璃與卡片材質 | 已核准 |
| `platform/components.png` | `style-platform-components` | v2 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | 按鈕三態、卡片、環形量表；v2 把按鈕底色壓暗到 `#1F6FD1`，白字對比 4.94:1 | 已核准 |
| `memory-rush/hero.png` | `style-memrush-hero` | v2 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | 俯視電路板漁場、四個 I/O 埠砲台、五種目標物、漲價走線；v2 改回深藍綠板、降低背景對比、顯示卡改槍灰配銅色 | 已核准 |
| `memory-rush/moodboard.png` | `style-memrush-moodboard` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | art-direction §2 的八色與四座位色、像素與無襯線字體方向、防焊漆銅箔金手指材質、命中特效樣本 | 已核准 |
| `memory-rush/components.png` | `style-memrush-components` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-08 | 記憶體目標物、I/O 埠砲台、HUD 底板 | 已核准 |

## 用法與限制

- 這些是風格參考圖，不是遊戲素材：不進圖集、不直接貼進畫面。遊戲素材依 `art/requests/<遊戲>/` 的請求另外產生。
- 介面外框（按鈕、面板、量表）用程式依 `tokens.json` 繪製（`docs/handoff/09` §1）。
- 搶記憶體的銅色與漲價紅在場地底色上對比不足 4.5:1，只能當圖形；當文字一律放在 HUD 底板上，底板不透明。半透明的底板在底下經過亮的物件時會掉到 4.5:1 以下（實測見 `memory-rush/tokens.json` 的 `contrast`）。
- 圖與 `tokens.json` 不一致時，一律以 `tokens.json` 為準。例如搶記憶體主視覺的座位 3 環畫得比 `#AED581` 綠，Boss 下方的紅色虛線只是構圖，規則裡目標物不會攻擊。
- 平台按鈕的 hover 色在核准後由 `#2B7FE0` 改為 `#2575D6`：原值配白字只有 4.03:1，低於 4.5:1。`platform/components.png` 的 hover 按鈕仍是原色，以 `tokens.json` 為準。
- 搶記憶體砲台的造型以 `memory-rush/components.png` 為準（金屬外殼加金色砲管）；`memory-rush/hero.png` 的砲台只畫了裸露的埠，是構圖示意。
- 平台主視覺裡的老虎機磚與牌桌磚只是示意，不代表這兩款的風格。
- 老虎機與百家樂的風格等企劃書出來後再做。
