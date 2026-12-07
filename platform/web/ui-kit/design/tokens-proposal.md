# 設計符記提案：平台基礎組

狀態：**提案**（UX 線，2026-12-08）。數值取自擁有者 2026-12-08 核准的平台風格定稿
（`refs/heads/art/styles` 的 `art/styles/platform/tokens.json`，PR #2 尚未合併）。
PR #2 合併後，由 UX 線把本檔的「新增」部分寫回 `art/styles/platform/tokens.json`；在那之前本檔是唯一的提案來源，`ui-kit` 不從這裡讀值。

各遊戲的主題檔只覆寫 `game.*`，見 [§4 主題覆寫的範圍](#4-主題覆寫的範圍)。搶記憶體的主題提案在
[games/memory-rush/docs/design/theme-proposal.md](../../../../games/memory-rush/docs/design/theme-proposal.md)。

## 1. 和定稿的差異

| 類別 | 定稿已有（照抄） | 本提案新增 | 為什麼要加 |
|---|---|---|---|
| 色 | 背景三階、邊框、文字三階、主色、主色按鈕三態（hover 用協調線修正後的 `#2575D6`）、輔色、強調、成功、警告、危險 | `border.strong`、`focus`、`scrim`、`surface.*` 三種提示底、`conn.*` 四級連線色 | 輸入框外框要 3:1（WCAG 1.4.11），定稿的 `border` 只有 1.47:1；連線狀態要一組跨遊戲一致的顏色 |
| 字級 | 字族、xs 12 到 2xl 32、字重三階、行高兩階 | `minOnPhone` 指向 `xs`；字重 `heavy` 800、行高 `tight`、`tracking.heading`、`numeric` | U4：手機上文字不小於 12 CSS px，寫成符記讓檢查腳本讀；大標與跳動的數字（籌碼、延遲）要等寬數字才不會左右晃 |
| 間距 | 4、8、12、16、24、32 | `12`（48） | 對話框外距 |
| 圓角 | 6、12、膠囊 | 無 | |
| 陰影 | card | `overlay`、`focus` | 對話框與焦點框 |
| 動態 | 120、200、320 | `spin`、`pulse`、`reduced` 規則 | 重連轉圈與倒數脈動；U7 減少動態 |
| 尺寸 | 無 | `size.hit` 44、`size.icon`、`size.bar`、`size.dialog` | U3 觸控目標；元件外框尺寸不寫死（U9） |
| 疊層 | 無 | `z.*` 六層 | 場地、HUD、提示條、遮罩、對話框、通知的上下順序固定，不靠各畫面自己挑數字 |
| 視窗 | 無 | `viewport.*` 五組 | U1 的截圖尺寸寫成符記，稿、測試、檢查共用同一份 |

## 2. 提案全文

`status` 與 `source` 兩欄照定稿的寫法；實際寫回時這兩欄改成「已核准」與 PR 編號。

```json
{
  "status": "提案：UX 線 2026-12-08，待 PR #2 合併後寫回 art/styles/platform/tokens.json",
  "source": "art/styles/platform/tokens.json（擁有者 2026-12-08 核准的定稿）＋ platform/web/ui-kit/design/tokens-proposal.md 的新增",
  "color": {
    "bg": { "0": "#0A0F14", "1": "#111821", "2": "#1A2430" },
    "border": "#2A3746",
    "borderStrong": "#64748B",
    "text": { "1": "#F1F5F9", "2": "#B6C2CF", "3": "#8695A7" },
    "primary": "#3B9EFF",
    "primaryFill": { "rest": "#1F6FD1", "hover": "#2575D6", "pressed": "#1A64C0" },
    "onPrimaryFill": "#FFFFFF",
    "secondary": "#7A8CA5",
    "accent": "#22D3C5",
    "success": "#34D399",
    "warning": "#FBBF24",
    "danger": "#F87171",
    "focus": "#3B9EFF",
    "scrim": "rgba(10,15,20,0.72)",
    "surface": {
      "info": "rgba(59,158,255,0.14)",
      "warning": "rgba(251,191,36,0.14)",
      "danger": "rgba(248,113,113,0.14)"
    },
    "conn": {
      "ok": "#34D399",
      "degraded": "#FBBF24",
      "reconnecting": "#3B9EFF",
      "offline": "#F87171"
    }
  },
  "font": {
    "family": {
      "ui": ["Inter", "Noto Sans TC", "system-ui", "sans-serif"],
      "mono": ["JetBrains Mono", "ui-monospace", "monospace"]
    },
    "size": { "xs": 12, "sm": 14, "md": 16, "lg": 20, "xl": 24, "2xl": 32 },
    "minOnPhone": "xs",
    "weight": { "regular": 400, "medium": 500, "bold": 700, "heavy": 800 },
    "lineHeight": { "body": 1.6, "heading": 1.2, "tight": 1.25 },
    "tracking": { "heading": "-0.02em" },
    "numeric": "tabular-nums"
  },
  "radius": { "sm": 6, "md": 12, "pill": 999 },
  "space": { "1": 4, "2": 8, "3": 12, "4": 16, "6": 24, "8": 32, "12": 48 },
  "shadow": {
    "card": "0 4px 16px rgba(0,0,0,0.35)",
    "overlay": "0 12px 40px rgba(0,0,0,0.5)",
    "focus": "0 0 0 2px #0A0F14, 0 0 0 4px #3B9EFF"
  },
  "motion": {
    "fast": 120,
    "base": 200,
    "slow": 320,
    "spin": 1000,
    "pulse": 1200,
    "easing": { "standard": "cubic-bezier(0.2, 0, 0, 1)", "exit": "cubic-bezier(0.3, 0, 1, 1)" },
    "reduced": "prefers-reduced-motion 時：位移、縮放、震動、轉圈一律關閉；只保留不超過 fast 的透明度淡入淡出；轉圈改成靜態的「…」文字"
  },
  "size": {
    "hit": 44,
    "icon": 20,
    "bar": 44,
    "pillHeight": 28,
    "dialog": { "maxWidth": 480, "minWidth": 280 },
    "lobbyCard": { "minWidth": 240, "maxWidth": 360, "maxWidthLarge": 480 }
  },
  "z": { "field": 0, "hud": 10, "banner": 20, "scrim": 30, "dialog": 40, "toast": 50 },
  "viewport": {
    "phoneLandscapeS": { "width": 844, "height": 390 },
    "phoneLandscapeL": { "width": 915, "height": 412 },
    "tablet": { "width": 1024, "height": 768 },
    "desktop": { "width": 1280, "height": 720 },
    "desktopL": { "width": 1920, "height": 1080 },
    "phonePortrait": { "width": 390, "height": 844, "note": "只有後台用（U1）" }
  }
}
```

## 3. 對比實測

WCAG 2.x 相對亮度公式，在本機用腳本算（半透明色先疊到底色上再算）。門檻：一般文字 4.5:1、大字與圖形 3:1。

| 前景 | `bg.0` | `bg.1` | `bg.2` | 用途 |
|---|---|---|---|---|
| `text.1` | 17.56 | 16.29 | 14.32 | 主要文字 |
| `text.2` | 10.64 | 9.87 | 8.67 | 次要文字 |
| `text.3` | 6.30 | 5.84 | 5.13 | 註解、說明 |
| `primary` | 6.89 | 6.39 | 5.62 | 連結、選中、`conn.reconnecting` |
| `success`（`conn.ok`） | 10.01 | 9.29 | 8.16 | 連線良好 |
| `warning`（`conn.degraded`） | 11.53 | 10.69 | 9.40 | 網路不穩 |
| `danger`（`conn.offline`） | 6.96 | 6.45 | 5.67 | 斷線、錯誤 |
| `borderStrong`（圖形） | 4.04 | 3.75 | 3.30 | 輸入框、可點的卡片外框 |
| `border`（圖形） | — | 1.47 | — | **只當裝飾分隔線**，不能當可互動元件的唯一外框 |

其他組合：`onPrimaryFill` 在 `primaryFill.rest` 上 4.94、在 `primaryFill.hover` 上 4.57（定稿原值 `#2B7FE0` 只有 4.03，協調線會在風格 PR 改成 `#2575D6`，本提案已用新值）；`text.1` 在遮罩（`scrim` 疊在 `bg.2` 上）16.78；警告色當底配 `bg.0` 深字 11.53。

## 4. 主題覆寫的範圍

**規則：遊戲主題只能覆寫 `game.*`，不能改上面任何一個鍵。**

理由：U10 要求連線面板、聲明、按鈕在各款遊戲外觀一致，而且「共用元件的截圖基準只有一份」。
如果主題可以改 `color.primary`，同一個連線面板在搶記憶體和老虎機就會長得不一樣，基準圖得變成每款一份，U10 也就失去意義。
把可覆寫範圍限制在 `game.*` 命名空間，等於用結構保證共用元件只吃平台符記：`ui-kit` 的元件只讀平台鍵，遊戲 HUD 只讀 `game.*` 與平台鍵。

實作時的強制手段（交給 `ui-kit` 實作者與 F0 的 UI 檢查）：

1. 主題檔的結構驗證：最上層只允許 `game` 一個鍵。
2. `ui-kit` 的元件樣式只引用 `--ra-*`（平台）變數；遊戲畫面的樣式可以引用 `--ra-*` 與 `--game-*`。用 lint 擋住 `ui-kit` 內出現 `--game-`。
3. U9 的「不寫死色碼與尺寸」檢查同時掃兩邊。

## 5. 名稱對應 CSS 變數

`ui-kit` 實作時把 JSON 路徑攤平成 CSS 變數，前綴 `--ra-`，層級用 `-` 接，例如
`color.conn.degraded` → `--ra-color-conn-degraded`、`space.4` → `--ra-space-4`、`motion.fast` → `--ra-motion-fast`（毫秒，產生時加單位）。
遊戲主題的 `game.*` 用 `--game-` 前綴。這份規則與產生方式等 P 線的 ADR-0003 決定 `ui-kit` 的形狀後再定案；本提案先固定命名，讓設計稿與元件規格能先引用。

## 6. 尚未決定

| 項目 | 現況 | 由誰、何時 |
|---|---|---|
| 字型授權 | Inter、Noto Sans TC、JetBrains Mono 的授權在 `docs/references.md` 標為未查證 | 請協調線查證並登記 |
| 寫回定稿的時機 | PR #2 未合併 | UX 線在 PR #2 合併後開一個只改 `art/styles/platform/tokens.json` 的 PR |
| 符記產生 CSS 的工具 | 等 ADR-0003 | P 線 |
