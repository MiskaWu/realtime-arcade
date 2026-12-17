# 設計符記提案：搶記憶體主題（`game.*`）

狀態：**提案**（UX 線，2026-12-08）。數值取自已核准風格的色票初稿（`art/styles/memory-rush/tokens.json`，PR #2 已合併；擁有者 2026-12-08 核准的是風格圖）與
[art-direction.md](../art-direction.md) §2、§3、§6。本檔的新增與改動由 UX 線另開 PR 寫回那份 `tokens.json`。

## 1. 覆寫範圍

照平台提案 [§4](../../../../platform/web/ui-kit/design/tokens-proposal.md#4-主題覆寫的範圍)：主題檔最上層只有 `game` 一個鍵，不改平台任何鍵。
所以連線膠囊與面板、聲明、提示條、對話框、結算畫面的按鈕在這款遊戲裡**長得和大廳一樣**（U10），只有場地、HUD 面板、名牌、押注按鈕、行情表用 `game.*`。

這條規則讓定稿裡的 `font.size`（以 1600×900 邏輯場地計）也要改：HUD 改走 DOM 之後，字級改成三組 CSS px（手機橫向、一般、大螢幕），見下文 `game.font.hud`。畫布內只剩派彩浮字仍依場地縮放。

## 2. 提案全文

```json
{
  "status": "提案：UX 線 2026-12-08，待寫回 art/styles/memory-rush/tokens.json",
  "source": "art/styles/memory-rush/tokens.json（已核准風格的色票初稿）＋ games/memory-rush/docs/design/theme-proposal.md 的新增",
  "game": {
    "color": {
      "field": "#0F3B3F",
      "fieldEdge": "#082427",
      "hudPanel": "#082427",
      "hudBorder": "#C8763A",
      "copper": "#C8763A",
      "gold": "#F2C14E",
      "silkscreen": "#E9EDE4",
      "rise": "#FF4B55",
      "fall": "#2FC98B",
      "suspicious": "#B57BFF",
      "seat": { "0": "#4FC3F7", "1": "#F2C14E", "2": "#FF8A65", "3": "#AED581" },
      "self": "#E9EDE4",
      "newsOutline": { "rise": "#FF4B55", "fall": "#2FC98B" },
      "bet": {
        "restText": "#E9EDE4",
        "restBorder": "#C8763A",
        "selectedFill": "#F2C14E",
        "selectedText": "#082427",
        "disabledText": "#7E9C9C",
        "disabledBorder": "#2C5457"
      },
      "reconnectScrim": "rgba(10,15,20,0.4)"
    },
    "font": {
      "family": {
        "numeric": ["俐方體 11 號（網頁字型，授權待查證）", "JetBrains Mono", "ui-monospace", "monospace"],
        "text": ["Noto Sans TC", "sans-serif"]
      },
      "hud": {
        "phone": { "countdown": 20, "chips": 16, "score": 14, "price": 12, "label": 12, "row": 17, "pad": 6 },
        "wide": { "countdown": 32, "chips": 20, "score": 16, "price": 14, "label": 14, "row": 23, "pad": 12 },
        "large": { "countdown": 48, "chips": 26, "score": 20, "price": 18, "label": 18, "row": 30, "pad": 14 },
        "note": "row 是行情表的列高、pad 是面板內距（CSS px）；zones-check.mjs 用它們驗面板與名牌的內容高度"
      },
      "field": { "payout": 44, "note": "畫布內的派彩浮字，以 1600×900 邏輯場地計；手機上換算後不小於 16 CSS px，不足時放大" }
    },
    "zone": {
      "turretKeepOut": 64,
      "gap": 8,
      "phoneMaxHeight": 480,
      "largeMinViewport": [1600, 1000],
      "phone": { "disclaimer": [120, 44], "conn": [116, 44], "commit": [116, 44], "countdown": [64, 32], "plate": [96, 36], "panel": [144, 160], "panelMinWidth": 136, "bets": [148, 44], "bannerHeight": 36, "bannerMaxWidth": 340 },
      "wide": { "disclaimer": [132, 44], "conn": [132, 44], "commit": [132, 44], "countdown": [96, 44], "plate": [140, 48], "panel": [204, 208], "panelMinWidth": 180, "bets": [172, 52], "bannerHeight": 44, "bannerMaxWidth": 520 },
      "large": { "disclaimer": [176, 52], "conn": [176, 52], "commit": [190, 52], "countdown": [150, 64], "plate": [200, 56], "panel": [272, 264], "panelMinWidth": 240, "bets": [228, 64], "bannerHeight": 56, "bannerMaxWidth": 720 },
      "note": "單位：turretKeepOut 為邏輯 px，其餘為 CSS px。公式見 layout-and-states.md §2"
    },
    "motion": {
      "hitFlash": 120, "reject": 200, "kill": 600, "reveal": 800, "bossKill": 2500, "seatBadge": 1600,
      "news": 2000, "tickerEase": 150, "inventoryBump": 200, "refurbBlink": 600
    }
  }
}
```

`zone` 放在符記裡，是為了讓版面程式與 L4 檢查讀同一份數字（裁決條件 4）；`zones-check.mjs` 與 `contrast-check.mjs` 已經直接讀這段 JSON，本檔是兩支檢查的唯一數字來源。若 FA 線決定把分區表放在 `web/src/ui/` 的程式裡，這一段改成由那裡引用，符記檔不再重複。

## 3. 和定稿的差異

| 項目 | 定稿 | 本提案 | 理由 |
|---|---|---|---|
| 命名空間 | 最上層 `color`、`font`、`motion` | 全部移到 `game.*` | 平台提案 §4：共用元件只吃平台鍵 |
| 字級 | 以邏輯場地計的一組 | HUD 三組 CSS px＋畫布派彩一個 | U4；裁決 UX-01 條件 1 |
| 新增色 | — | `hudBorder`、`self`、`newsOutline`、`bet.*`、`reconnectScrim` | 押注按鈕四態、新聞列、重連遮罩 |
| 新增動態 | — | `inventoryBump`、`refurbBlink` | 庫存跳動；翻新貨 0.6 秒閃爍原本只寫在 art-direction |
| 分區尺寸 | — | `zone.*` | 分區表的數字 |
| HUD 底板 | `hudPanel` 不透明，與 `solderMaskDark` 同色 | 相同；改叫 `game.color.hudPanel`，和 `fieldEdge`（定稿的 `solderMaskDark`）同色 | 數值沒有差異，只有命名空間。定稿的對比說明寫明不用半透明：85% 時底下經過命中閃白，銅箔只剩 2.97、漲價紅 3.11 |
| HUD 字級 | — | 每組多 `row`（行情表列高）與 `pad`（面板內距） | 讓 `zones-check.mjs` 驗內容高度時讀同一份數字 |

## 4. 對比實測

WCAG 2.x 公式，由 [`contrast-check.mjs`](contrast-check.mjs) 讀上面的 JSON 實算（`node games/memory-rush/docs/design/contrast-check.mjs`）。
HUD 底板疊在場地上，底下可能經過任何物件，所以每一列取「底板疊在 11 種場地物件上」的最差值，其中最亮的是命中閃白 `#FFFFFF`；疊色後四捨五入到 8 位元，和定稿的算法相同。底板不透明，最差值就是對 `fieldEdge` 的值。
所有 HUD 元件（左下面板、名牌、倒數、承諾、押注按鈕）都用同一塊底板，名牌不再有「沒有底板」的情況。

| 前景 | 背景 | 最差對比 | 門檻 | 用途 |
|---|---|---|---|---|
| 絲印白 | HUD 底 | 13.70 | 4.5 | HUD 主要文字 |
| 金手指 | HUD 底 | 9.69 | 4.5 | 籌碼數字 |
| 漲價紅 | HUD 底 | 4.95 | 4.5 | 行情上漲（文字） |
| 漲價紅 | HUD 底疊在命中閃白上 | 4.95（底板不透明，底下是什麼都一樣） | 4.5 | 行情上漲（文字），目標物在面板下方被擊中時 |
| 跌價綠 | HUD 底 | 7.62 | 4.5 | 行情下跌（文字） |
| 銅箔 | HUD 底 | 4.73 | 4.5 | 承諾列小字、面板外框 |
| 可疑紫 | HUD 底 | 5.61 | 4.5 | 翻新貨標記 |
| 座位色 0／1／2／3 | HUD 底 | 8.11／9.69／7.02／9.78 | 4.5 | 名牌名稱 |
| 停用字 `#7E9C9C` | HUD 底 | 5.51 | 4.5 | 停用的押注按鈕 |
| 押注外框、新聞外框（漲／跌） | HUD 底 | 4.73、4.95／7.62 | 3 | 圖形 |
| 防焊漆暗 | 金手指（選中的押注） | 9.69 | 4.5 | 押注按鈕選中 |

**不採用的做法**：

- 85% 半透明底板（定稿早期的版本，PR #2 合併前已改成不透明）。底板下方經過命中閃白時，銅箔只有 2.97:1、漲價紅 3.11、停用字 3.47、可疑紫 3.53；其中銅箔與漲價紅和色票初稿對比說明列的數字一致（另外兩個它沒有列）。`contrast-check.mjs` 把它當對照組，每次都要抓得到。
- 新聞發生時整列換成半透明紅底：漲價紅在那個底上只有 4.13:1；所以改用 `newsOutline` 的 2 px 外框標示新聞列（圖形門檻 3:1），數字顏色不變。

代價：底板不透明之後，角落面板下方的場地完全看不到（面積不變，見裁決的「請擁有者回看」）。
