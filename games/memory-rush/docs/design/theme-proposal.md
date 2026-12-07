# 設計符記提案：搶記憶體主題（`game.*`）

狀態：**提案**（UX 線，2026-12-08）。數值取自擁有者 2026-12-08 核准的定稿（`refs/heads/art/styles` 的 `art/styles/memory-rush/tokens.json`，PR #2 尚未合併）與
[art-direction.md](../art-direction.md) §2、§3、§6。PR #2 合併後由 UX 線寫回 `art/styles/memory-rush/tokens.json`。

## 1. 覆寫範圍

照平台提案 [§4](../../../../platform/web/ui-kit/design/tokens-proposal.md#4-主題覆寫的範圍)：主題檔最上層只有 `game` 一個鍵，不改平台任何鍵。
所以連線膠囊與面板、聲明、提示條、對話框、結算畫面的按鈕在這款遊戲裡**長得和大廳一樣**（U10），只有場地、HUD 面板、名牌、押注按鈕、行情表用 `game.*`。

這條規則讓定稿裡的 `font.size`（以 1600×900 邏輯場地計）也要改：HUD 改走 DOM 之後，字級改成兩組 CSS px（手機橫向、其他），見下文 `game.font.hud`。畫布內只剩派彩浮字仍依場地縮放。

## 2. 提案全文

```json
{
  "status": "提案：UX 線 2026-12-08，待 PR #2 合併後寫回 art/styles/memory-rush/tokens.json",
  "source": "art/styles/memory-rush/tokens.json（擁有者 2026-12-08 核准的定稿）＋ games/memory-rush/docs/design/theme-proposal.md 的新增",
  "game": {
    "color": {
      "field": "#0F3B3F",
      "fieldEdge": "#082427",
      "hudPanel": "rgba(8,36,39,0.85)",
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
        "phone": { "countdown": 20, "chips": 16, "score": 14, "price": 12, "label": 12 },
        "wide": { "countdown": 32, "chips": 20, "score": 16, "price": 14, "label": 14 },
        "large": { "countdown": 48, "chips": 26, "score": 20, "price": 18, "label": 18 }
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
      "hitFlash": 120, "reject": 200, "kill": 600, "reveal": 800, "jackpot": 500, "bossKill": 1500,
      "news": 2000, "tickerEase": 150, "inventoryBump": 200, "refurbBlink": 600
    }
  }
}
```

`zone` 放在符記裡，是為了讓版面程式與 L4 檢查讀同一份數字（裁決條件 4）；若 FA 線決定把分區表放在 `web/src/ui/` 的程式裡，這一段改成由那裡引用，符記檔不再重複。

## 3. 和定稿的差異

| 項目 | 定稿 | 本提案 | 理由 |
|---|---|---|---|
| 命名空間 | 最上層 `color`、`font`、`motion` | 全部移到 `game.*` | 平台提案 §4：共用元件只吃平台鍵 |
| 字級 | 以邏輯場地計的一組 | HUD 兩組 CSS px＋畫布派彩一個 | U4；裁決 UX-001 條件 1 |
| 新增色 | — | `hudBorder`、`self`、`newsOutline`、`bet.*`、`reconnectScrim` | 押注按鈕四態、新聞列、重連遮罩 |
| 新增動態 | — | `inventoryBump`、`refurbBlink` | 庫存跳動；翻新貨 0.6 秒閃爍原本只寫在 art-direction |
| 分區尺寸 | — | `zone.*` | 分區表的數字 |

## 4. 對比實測

WCAG 2.x 公式，本機腳本實算；HUD 底 = `fieldEdge` 85% 疊在 `field` 上。

| 前景 | 背景 | 對比 | 用途 |
|---|---|---|---|
| 絲印白 | HUD 底 | 13.24 | HUD 主要文字 |
| 金手指 | HUD 底 | 9.36 | 籌碼數字 |
| 漲價紅 | HUD 底 | 4.78 | 行情上漲（文字） |
| 跌價綠 | HUD 底 | 7.37 | 行情下跌（文字） |
| 銅箔 | HUD 底 | 4.57 | HUD 面板外框（圖形；也勉強夠當文字） |
| 可疑紫 | HUD 底 | 5.42 | 翻新貨標記 |
| 座位色 0／1／2／3 | HUD 底 | 7.84／9.36／6.79／9.45 | 名牌 |
| 座位色 0／1／2／3 | 場地底 | 6.10／7.29／5.28／7.36 | 名牌沒有底板時 |
| 防焊漆暗 | 金手指（選中的押注） | 9.69 | 押注按鈕選中 |
| 停用字 `#7E9C9C` | HUD 底 | 5.33 | 停用的押注按鈕 |

**不採用的做法**：新聞發生時整列換成半透明紅底。實測漲價紅在那個底上只有 4.13:1，低於 4.5；所以改成用 `newsOutline` 的 2 px 外框標示新聞列（圖形門檻 3:1），數字顏色不變。
