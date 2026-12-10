# 風格定稿（ART-S）

平台、搶記憶體、百家樂、老虎機四組風格。平台與搶記憶體由擁有者 2026-12-08 於 easel 面板核准；百家樂（深夜絨布）與老虎機（霓虹燈管）由擁有者 2026-12-09 從三版風格稿中選定。之後的版面、設計符記與素材都以這裡為準；平台與搶記憶體的 `tokens.json` 是色票與字級的初稿，由 UX 線依版面稿調整，百家樂與老虎機的是定稿，前端照抄。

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
| `baccarat/hero.png` | `bac-dir-a-felt` | v2 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 左右對決版面：閒藍、莊紅、和綠三塊絨布加黃銅鑲邊、暖色聚光、黃銅倒數環、黏土籌碼；v2 只把兩顆次要按鈕改成左右並排 | 已選定（擁有者選 v1；檔案是只改按鈕排列的 v2） |
| `baccarat/moodboard.png` | `bac-style-moodboard` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 十格色票、絨布與黃銅材質、四枚籌碼、牌背與牌面、字體與倒數環 | 自動接受，待擁有者過目 |
| `baccarat/components.png` | `bac-style-components` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 押注區三態（一般、贏、壓暗）、籌碼選中與停用、倒數環一般與快截止、按鈕四態 | 自動接受，待擁有者過目 |
| `slots/hero.png` | `slots-dir-a-tubes-orchard` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 霓虹果園：深色磚牆、洋紅加青色雙霓虹管框、霓虹管描邊的水果符號、中獎連線、右欄三塊面板、藍色圓形主鈕 | 已選定 |
| `slots/hero-quarry.png` | `slots-dir-a-tubes-quarry` | v2 | 1671×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 霓虹礦坑：岩壁坑道、青色加琥珀雙框、霓虹管寶石與 AKQJ；v2 把上列、右欄、主鈕改成與果園同款，背景壓暗 | 已選定（擁有者選 v1；檔案是改成與果園同款的 v2） |
| `slots/moodboard.png` | `slots-style-moodboard` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 兩款各一列色票、霓虹管材質（磚牆／岩壁）、符號樣本；共用的轉輪格與兩色主鈕 | 自動接受，待擁有者過目 |
| `slots/components.png` | `slots-style-components` | v1 | 1672×941 | easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證） | 2026-12-09 | 轉輪格三態、兩款框角、主鈕各狀態、資訊面板與押注鍵 | 自動接受，待擁有者過目 |

## 用法與限制

- 這些是風格參考圖，不是遊戲素材：不進圖集、不直接貼進畫面。遊戲素材依 `art/requests/<遊戲>/` 的請求另外產生。
- 介面外框（按鈕、面板、量表）用程式依 `tokens.json` 繪製（`docs/handoff/09` §1）。
- 搶記憶體的銅色與漲價紅在場地底色上對比不足 4.5:1，只能當圖形；當文字一律放在 HUD 底板上，底板不透明。半透明的底板在底下經過亮的物件時會掉到 4.5:1 以下（實測見 `memory-rush/tokens.json` 的 `contrast`）。
- 圖與 `tokens.json` 不一致時，一律以 `tokens.json` 為準。例如搶記憶體主視覺的座位 3 環畫得比 `#AED581` 綠，Boss 下方的紅色虛線只是構圖，規則裡目標物不會攻擊。
- 平台按鈕的 hover 色在核准後由 `#2B7FE0` 改為 `#2575D6`：原值配白字只有 4.03:1，低於 4.5:1。`platform/components.png` 的 hover 按鈕仍是原色，以 `tokens.json` 為準。
- 搶記憶體砲台的造型以 `memory-rush/components.png` 為準（金屬外殼加金色砲管）；`memory-rush/hero.png` 的砲台只畫了裸露的埠，是構圖示意。
- 平台主視覺裡的老虎機磚與牌桌磚只是示意，不代表這兩款的風格；兩款的風格以 `baccarat/`、`slots/` 為準。
- 百家樂的規則書是 `games/baccarat/docs/art-direction.md`，遊戲素材登記在 `art/baccarat/README.md`。主視覺裡的牌面與點數只是構圖，正式的牌面由程式繪製。
- 老虎機兩款共用一份 `slots/tokens.json`：`shared` 是介面，`title` 是兩款各自的背景、框線、主鈕顏色。礦坑主視覺裡的頭盔與礦車偏立體，正式符號依規則書另外生成，一律霓虹管描邊。
